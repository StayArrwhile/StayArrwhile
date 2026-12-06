package app

import (
	"context"

	"github.com/stayarrwhile/stayarrwhile/internal/acquire"
	"github.com/stayarrwhile/stayarrwhile/internal/events"
	"github.com/stayarrwhile/stayarrwhile/internal/jobs"
	"github.com/stayarrwhile/stayarrwhile/internal/library"
)

// EventFitChanged tells the pages that whether some titles' files fit
// their profile changed: the Films and Series filters, counts and title
// pages read it again. Its data names the titles (films, series), or says
// all when more than fitEventMost changed together (a profile edit).
const EventFitChanged = "fit.changed"

// fitEventMost is the most titles one event names.
const fitEventMost = 50

// FitChanged is EventFitChanged's data.
type FitChanged struct {
	Films  []int64 `json:"films"`
	Series []int64 `json:"series"`
	All    bool    `json:"all"`
}

// fitChanged publishes the titles a check changed, if any.
func (a *App) fitChanged(titles []library.FitTitle) {
	if len(titles) == 0 {
		return
	}
	ev := FitChanged{Films: []int64{}, Series: []int64{}, All: len(titles) > fitEventMost}
	if !ev.All {
		for _, t := range titles {
			if t.Kind == "series" {
				ev.Series = append(ev.Series, t.ID)
			} else {
				ev.Films = append(ev.Films, t.ID)
			}
		}
	}
	a.Bus.Publish(EventFitChanged, events.Admins, ev)
}

// fitOnChange checks a title's files again when the title changes (its
// profile, its override, a file found for it). Only item.updated about one
// title starts it, which the check itself never publishes; titles changed
// together (a bulk change) are followed by the bulk change itself, and only
// when it moved them to another profile.
func (a *App) fitOnChange(ctx context.Context) {
	sub := a.Bus.Subscribe(256, func(e events.Event) bool { return e.Type == library.EventItemUpdated })
	defer sub.Close()
	for {
		select {
		case <-ctx.Done():
			return
		case e := <-sub.C:
			it, ok := e.Data.(library.ItemEvent)
			if ok && it.ID != 0 {
				a.checkTitle(ctx, it.Kind, it.ID)
			}
		}
	}
}

// checkTitle checks a film's or a series' files again, and tells the pages
// what changed.
func (a *App) checkTitle(ctx context.Context, kind string, id int64) {
	if kind != "film" && kind != "series" {
		return
	}
	res, err := a.Profiles.CheckTitle(ctx, kind, id)
	if err != nil {
		if ctx.Err() == nil {
			a.Log.Debug("check a title's files", "item_kind", kind, "item_id", id, "err", err)
		}
		return
	}
	a.fitChanged(res.Titles)
}

// refreshed follows a refresh of films' and series' metadata: the files
// are held to the runtimes it may have changed (one title's, or every
// title's in a pass).
func (a *App) refreshed(ctx context.Context, kind string, id int64) {
	if id == 0 {
		a.queueRescore(ctx)
		return
	}
	a.checkTitle(ctx, kind, id)
}

// replaceFits has the replace job look for copies that fit over the files
// a person asked to be replaced (the queue joins a request to one queued).
func (a *App) replaceFits(ctx context.Context) {
	if _, _, err := a.Jobs.Enqueue(ctx, acquire.JobFitReplace, nil, jobs.EnqueueOptions{Trigger: jobs.TriggerSystem}); err != nil && ctx.Err() == nil {
		a.Log.Warn("queue the search for copies that fit", "err", err)
	}
}

// keepTitle keeps the files a person added from Found on disk as they are,
// should they not fit their profile.
func (a *App) keepTitle(ctx context.Context, kind string, id int64) {
	if err := a.Profiles.KeepTitle(ctx, kind, id); err != nil && ctx.Err() == nil {
		a.Log.Warn("keep the files added from Found on disk as they are", "item_kind", kind, "item_id", id, "err", err)
	}
}
