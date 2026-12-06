package autopilot

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/decision"
	"github.com/stayarrwhile/stayarrwhile/internal/library"
)

// Files that don't fit their profile: Ask me raises one Needs you card
// naming them, and its Replace asks the replace job for a copy that fits
// each, at the file's own resolution, a few downloading at a time. Off
// raises nothing. The Films and Series filters, the title page's Replace
// and Select mode work whatever the mode. Automatic replacing is planned
// for a later release, once the check has run on real libraries; the
// pieces it needs are here (the job replaces what it is asked to).

// AreaFit is the files that don't fit their profile.
const AreaFit = "fit"

// ActReplacing: a person asked for copies that fit.
const ActReplacing = "replacing"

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

// LookAtFits does one round: it has the replace job run while files wait
// for a copy, and brings the Ask me card up to date.
func (s *Service) LookAtFits(ctx context.Context) {
	ms, err := s.Profiles.Misfits(ctx)
	if err != nil {
		s.Log.Warn("list the files that don't fit", "err", err)
		return
	}
	for _, m := range ms {
		if m.ReplaceWanted > 0 && s.ReplaceFits != nil {
			s.ReplaceFits(ctx)
			break
		}
	}
	ask, above := s.fitAsk(ms)
	if s.Load(ctx).Fit.Mode != Ask || len(ask) == 0 {
		s.drop(ctx, fitCardKey)
		return
	}
	s.raise(ctx, s.fitCard(ctx, ask, above))
}

// fitAsk are the files the card offers: not kept, not themselves a
// replacement, not of a quality above their profile (counted apart), not
// waiting for a copy or turned down lately, and not put off with Not now.
func (s *Service) fitAsk(ms []library.Misfit) (ask []library.Misfit, above int) {
	now := s.Clock.Now()
	for _, m := range ms {
		switch m.Skip(now, false) {
		case "":
			if m.AskedAt == 0 {
				ask = append(ask, m)
			}
		case library.SkipAbove:
			above++
		}
	}
	return ask, above
}

func (s *Service) fitCard(ctx context.Context, ms []library.Misfit, above int) Card {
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
	if above > 0 {
		detail += fmt.Sprintf(" %d more have a quality above their profile: replace those from their page or Select mode, which say it's a lower quality.", above)
	}
	bin := "the recycle bin"
	if mm, err := s.Settings.MediaManagement(ctx); err == nil && mm.RecycleBin != "" {
		bin = fmt.Sprintf("the recycle bin (%s) for %d days", mm.RecycleBin, mm.RecycleDays)
	}
	title := fmt.Sprintf("%d files don't fit their profile", n)
	if n == 1 {
		title = ms[0].Title + "'s file doesn't fit its profile"
	}
	return Card{
		Key: fitCardKey, Area: AreaFit, ItemKind: "library", Title: title, Detail: detail,
		NextStep: fmt.Sprintf("Replace %s with the best copy that fits, at the file's own resolution, %d downloading at a time. "+
			"What each copy weighs is known once it's found. The files they replace go to %s.",
			map[bool]string{true: "it", false: "them"}[n == 1], maxReplacing, bin),
		Href: "/films?fit=misfit",
		Choices: []Choice{
			{Action: "replace", Label: map[bool]string{true: "Replace it", false: fmt.Sprintf("Replace %d", n)}[n == 1], Primary: true},
			{Action: "later", Label: "Not now"},
		},
	}
}

// maxReplacing is what the card promises; the replace job holds to it
// (acquire.MaxReplacesInFlight).
const maxReplacing = 5

// resolveFit acts on the card: Replace asks for a copy of each file it
// names (each checked again first), Not now keeps them off the card.
func (s *Service) resolveFit(ctx context.Context, c Card, action string) error {
	ms, err := s.Profiles.Misfits(ctx)
	if err != nil {
		return err
	}
	ask, _ := s.fitAsk(ms)
	ids := make([]int64, 0, len(ask))
	for _, m := range ask {
		// A file that fits by now (the profile changed) isn't asked for.
		if _, err := s.Profiles.CheckFiles(ctx, m.FileID, nil); err != nil {
			return err
		}
		if f, err := s.Profiles.FileFit(ctx, m.FileID); err == nil && f != nil {
			ids = append(ids, m.FileID)
		}
	}
	defer s.drop(ctx, c.Key)
	switch action {
	case "replace":
		n, err := s.Profiles.WantReplace(ctx, ids, false)
		if err != nil {
			return err
		}
		s.note(ctx, Entry{Area: AreaFit, ItemKind: "library", Title: fmt.Sprintf("%d files", n), Action: ActReplacing, Reason: "You chose Replace",
			Detail: fmt.Sprintf("Looking for a copy that fits for %d files, %d downloading at a time.", n, maxReplacing)})
		if s.ReplaceFits != nil {
			s.ReplaceFits(ctx)
		}
	case "later":
		if err := s.Profiles.MarkAsked(ctx, ids); err != nil {
			return err
		}
		s.note(ctx, Entry{Area: AreaFit, ItemKind: "library", Title: fmt.Sprintf("%d files", len(ids)), Action: ActKept, Reason: "You chose Not now",
			Detail: "They stay as they are, and the card asks again only about files that start not fitting."})
	default:
		return ErrUnknownChoice
	}
	return nil
}
