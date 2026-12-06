package app

import (
	"context"

	"github.com/stayarrwhile/stayarrwhile/internal/events"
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
// profile, its override, a file found for it), and every file when titles
// change together (a bulk move to another profile). Only item.updated
// starts it, which the check itself never publishes.
func (a *App) fitOnChange(ctx context.Context) {
	sub := a.Bus.Subscribe(256, func(e events.Event) bool { return e.Type == library.EventItemUpdated })
	defer sub.Close()
	for {
		select {
		case <-ctx.Done():
			return
		case e := <-sub.C:
			it, ok := e.Data.(library.ItemEvent)
			if !ok || (it.Kind != "film" && it.Kind != "series") {
				continue
			}
			if it.ID == 0 {
				a.queueRescore(ctx)
				continue
			}
			res, err := a.Profiles.CheckTitle(ctx, it.Kind, it.ID)
			if err != nil {
				if ctx.Err() == nil {
					a.Log.Debug("check a title's files", "item_kind", it.Kind, "item_id", it.ID, "err", err)
				}
				continue
			}
			a.fitChanged(res.Titles)
		}
	}
}

// afterRefresh follows a metadata refresh: the storm warnings, and the
// files held to the runtimes it may have changed.
func (a *App) afterRefresh(ctx context.Context) {
	a.evaluateStorms(ctx)
	a.queueRescore(ctx)
}
