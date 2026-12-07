package autopilot

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/decision"
	"github.com/stayarrwhile/stayarrwhile/internal/library"
)

// Files that don't fit their profile: Ask me tells you in Needs you, with
// one card naming them and a link to the "Doesn't fit" filter that lists
// them (Films', or Series' for episode files); Off says nothing. Nothing
// here searches or replaces: each title page has Replace and Keep this
// file. Replacing many at once, and by itself, is planned for a later
// release, once the check has run on real libraries.

// AreaFit is the files that don't fit their profile.
const AreaFit = "fit"

// FitSettings is "Files that don't fit".
type FitSettings struct {
	Mode string `json:"mode"` // off | ask
}

// fitEvery is how often it looks; fitFirst how long after a start.
const (
	fitEvery = 10 * time.Minute
	fitFirst = 2 * time.Minute
)

// fitCardKey is the one card's key.
const fitCardKey = "fit"

func (s *Service) fitTick(ctx context.Context) {
	if s.Profiles == nil {
		return
	}
	now := s.Clock.Now()
	s.mu.Lock()
	if s.fitNext.IsZero() {
		s.fitNext = now.Add(fitFirst)
	}
	due := !now.Before(s.fitNext)
	if due {
		s.fitNext = now.Add(fitEvery)
	}
	s.mu.Unlock()
	if due {
		s.LookAtFits(ctx)
	}
}

// LookAtFits does one round: it brings the Ask me card up to date. It
// reads the files' verdicts only, and searches for nothing.
func (s *Service) LookAtFits(ctx context.Context) {
	ms, err := s.Profiles.Misfits(ctx)
	if err != nil {
		s.Log.Warn("list the files that don't fit", "err", err)
		return
	}
	ask := fitAsk(ms)
	if s.Load(ctx).Fit.Mode != Ask || len(ask) == 0 {
		s.drop(ctx, fitCardKey)
		return
	}
	s.raise(ctx, fitCard(ask))
}

// fitAsk are the files the card names: not kept, and not put off with Not
// now.
func fitAsk(ms []library.Misfit) []library.Misfit {
	var ask []library.Misfit
	for _, m := range ms {
		if !m.Fit.Kept && m.AskedAt == 0 {
			ask = append(ask, m)
		}
	}
	return ask
}

func fitCard(ms []library.Misfit) Card {
	n := len(ms)
	var size int64
	names := make([]string, 0, 3)
	for i, m := range ms {
		size += m.Size
		if i < 3 {
			why := ""
			if len(m.Fit.Reasons) > 0 {
				why = ": " + m.Fit.Reasons[0].Text
			}
			names = append(names, m.Title+why)
		}
	}
	detail := strings.Join(names, "; ")
	if n > len(names) {
		detail += fmt.Sprintf("; and %d more", n-len(names))
	}
	detail += fmt.Sprintf(". %s together now.", decision.ShownBytes(size))
	title := fmt.Sprintf("%d files don't fit their profile", n)
	if n == 1 {
		title = ms[0].Title + "'s file doesn't fit its profile"
	}
	href, where, open := fitFilter(ms)
	return Card{
		Key: fitCardKey, Area: AreaFit, ItemKind: "library", Title: title, Detail: detail,
		NextStep: where + " to see why each one doesn't fit. Each title page has Replace, which looks for a copy that fits, and Keep this file.",
		Href:     href,
		Choices:  []Choice{{Action: "open", Label: open, Primary: true}, {Action: "later", Label: "Not now"}},
	}
}

// fitFilter is where the files a card names are listed: Films' Doesn't fit
// filter, Series' (episode files), or both, named in the words. The link
// (an open choice, which the page draws as one) goes to Films' when both.
func fitFilter(ms []library.Misfit) (href, where, open string) {
	var films, episodes bool
	for _, m := range ms {
		films = films || m.Kind != "episode"
		episodes = episodes || m.Kind == "episode"
	}
	switch {
	case films && episodes:
		return "/films?fit=misfit", "Open the Doesn't fit filter on Films, and on Series for the episodes,", "Open Films' Doesn't fit"
	case episodes:
		return "/series?fit=misfit", "Open Series' Doesn't fit filter", "Open Series' Doesn't fit"
	}
	return "/films?fit=misfit", "Open Films' Doesn't fit filter", "Open Films' Doesn't fit"
}

// resolveFit acts on the card: Not now keeps the files it names off it
// while their reasons stand. Open is a link the page follows.
func (s *Service) resolveFit(ctx context.Context, c Card, action string) error {
	if action == "open" {
		return nil
	}
	if action != "later" {
		return ErrUnknownChoice
	}
	ms, err := s.Profiles.Misfits(ctx)
	if err != nil {
		return err
	}
	ask := fitAsk(ms)
	ids := make([]int64, 0, len(ask))
	for _, m := range ask {
		ids = append(ids, m.FileID)
	}
	defer s.drop(ctx, c.Key)
	if err := s.Profiles.MarkAsked(ctx, ids); err != nil {
		return err
	}
	s.note(ctx, Entry{Area: AreaFit, ItemKind: "library", Title: fmt.Sprintf("%d files", len(ids)), Action: ActKept, Reason: "You chose Not now",
		Detail: "They stay as they are, and the card asks again only about files that start not fitting."})
	return nil
}
