package autopilot

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/library"
)

// Lower the bar (F16): a title that has waited its profile's fallback days
// with nothing the profile takes settles for the fallback (720p for a
// 1080p profile, fewer seeders), and upgrades once a release the profile
// itself wants turns up.

// fallbackEvery is how often Lower the bar looks, and fallbackFirst how long
// after a start it first looks.
const (
	fallbackEvery = time.Hour
	fallbackFirst = 5 * time.Minute
)

// fallbackBatch is the most titles a round searches, the longest waiting
// first, the same batch as the missing search: an install with hundreds of
// long-wanted titles doesn't send its indexers hundreds of searches at once.
// Automatic lowers the bar for the rest in the next rounds; a card's "Lower
// the bar for N" turns it on for all N, and the missing search finds the
// ones past the batch.
const fallbackBatch = 20

func (s *Service) fallbackTick(ctx context.Context) {
	if s.Profiles == nil {
		return
	}
	now := s.Clock.Now()
	s.mu.Lock()
	if s.fallbackNext.IsZero() {
		s.fallbackNext = now.Add(fallbackFirst)
	}
	due := !now.Before(s.fallbackNext)
	if due {
		s.fallbackNext = now.Add(fallbackEvery)
	}
	s.mu.Unlock()
	if due {
		s.LowerTheBar(ctx)
	}
}

// LowerTheBar does one round of Lower the bar: it ends the fallback of
// titles that have their file now, then, for the titles that have waited
// long enough, turns the fallback on (Automatic) or asks once per profile
// (Ask me).
func (s *Service) LowerTheBar(ctx context.Context) {
	if n, err := s.Profiles.EndFallbacks(ctx); err != nil {
		s.Log.Warn("end the fallback of titles that have their file", "err", err)
	} else if n > 0 {
		s.Log.Info("fallback ended for titles that have their file now", "titles", n)
	}
	mode := s.Load(ctx).Fallback.Mode
	due, err := s.Profiles.DueFallbacks(ctx)
	if err != nil {
		s.Log.Warn("list the titles waiting on their profile", "err", err)
		return
	}
	byProfile := map[int64][]library.FallbackDue{}
	for _, d := range due {
		byProfile[d.ProfileID] = append(byProfile[d.ProfileID], d)
	}
	// Cards whose profile has nothing waiting now, or a mode that doesn't
	// ask, go.
	if cards, err := s.Cards(ctx); err == nil {
		for _, c := range cards {
			if c.Area == AreaFallback && (mode != Ask || len(byProfile[c.ItemID]) == 0) {
				s.drop(ctx, c.Key)
			}
		}
	}
	switch mode {
	case Auto:
		for _, d := range longestWaiting(due, fallbackBatch) {
			s.lower(ctx, d, library.ByAutopilot, true)
		}
	case Ask:
		for pid, ds := range byProfile {
			s.raise(ctx, fallbackCard(pid, ds))
		}
	}
}

func fallbackCard(pid int64, ds []library.FallbackDue) Card {
	d := ds[0]
	n := len(ds)
	what := fmt.Sprintf("%d titles have", n)
	if n == 1 {
		what = d.Title + " has"
	}
	return Card{
		Key: fmt.Sprintf("fallback:%d", pid), Area: AreaFallback, ItemKind: "profile", ItemID: pid,
		Title:  fmt.Sprintf("%s waited %d days for %s", what, d.AfterDays, d.Profile),
		Detail: fmt.Sprintf("Nothing profile %s takes turned up for %s.", d.Profile, titleList(ds, 5)),
		NextStep: fmt.Sprintf("Lower the bar: take %s for %s until a release %s wants turns up, then upgrade.",
			d.Lower, map[bool]string{true: "it", false: "them"}[n == 1], d.Profile),
		Href: "/settings/profiles",
		Choices: []Choice{
			{Action: "lower", Label: map[bool]string{true: "Lower the bar", false: fmt.Sprintf("Lower the bar for %d", n)}[n == 1], Primary: true},
			{Action: "wait", Label: "Keep waiting"},
		},
	}
}

// titleList names up to n titles: "A, B and 3 more".
func titleList(ds []library.FallbackDue, n int) string {
	names := []string{}
	for i, d := range ds {
		if i == n {
			break
		}
		names = append(names, d.Title)
	}
	if more := len(ds) - len(names); more > 0 {
		return strings.Join(names, ", ") + fmt.Sprintf(" and %d more", more)
	}
	if len(names) == 1 {
		return names[0]
	}
	return strings.Join(names[:len(names)-1], ", ") + " and " + names[len(names)-1]
}

// longestWaiting is the n titles that have waited longest, longest first.
func longestWaiting(due []library.FallbackDue, n int) []library.FallbackDue {
	ds := slices.Clone(due)
	slices.SortStableFunc(ds, func(a, b library.FallbackDue) int { return cmp.Compare(a.WaitingSince, b.WaitingSince) })
	if len(ds) > n {
		ds = ds[:n]
	}
	return ds
}

// lower turns a title's fallback on and writes it to the log; search also
// queues a search for it.
func (s *Service) lower(ctx context.Context, d library.FallbackDue, by string, search bool) {
	if err := s.Profiles.SetTitleFallback(ctx, d.Kind, d.ID, true, by); err != nil {
		s.Log.Warn("turn a title's fallback on", "item_kind", d.Kind, "item_id", d.ID, "err", err)
		return
	}
	reason := fmt.Sprintf("Nothing %s takes turned up in %d days", d.Profile, d.AfterDays)
	if by == library.ByCard {
		reason = "You chose Lower the bar"
	}
	s.note(ctx, Entry{Area: AreaFallback, ItemKind: d.Kind, ItemID: d.ID, Title: d.Title, Action: ActLowered, Reason: reason,
		Detail: fmt.Sprintf("Takes %s now, and upgrades when a release %s wants turns up.", d.Lower, d.Profile)})
	if search {
		s.search(ctx, d.Kind, d.ID)
	}
}

func (s *Service) search(ctx context.Context, kind string, id int64) {
	if s.Search == nil {
		return
	}
	if err := s.Search(ctx, kind, id); err != nil {
		s.Log.Warn("queue a search", "item_kind", kind, "item_id", id, "err", err)
	}
}

// resolveFallback acts on a Lower the bar card: lower the bar for the
// profile's waiting titles, or keep waiting (asked again after another
// wait).
func (s *Service) resolveFallback(ctx context.Context, c Card, action string) error {
	if s.Profiles == nil {
		return ErrUnknownChoice
	}
	due, err := s.Profiles.DueFallbacks(ctx)
	if err != nil {
		return err
	}
	var ds []library.FallbackDue
	for _, d := range due {
		if d.ProfileID == c.ItemID {
			ds = append(ds, d)
		}
	}
	defer s.drop(ctx, c.Key)
	switch action {
	case "lower":
		for i, d := range longestWaiting(ds, len(ds)) {
			s.lower(ctx, d, library.ByCard, i < fallbackBatch)
		}
	case "wait":
		for _, d := range ds {
			if err := s.Profiles.SetTitleFallback(ctx, d.Kind, d.ID, false, library.ByCard); err != nil {
				return err
			}
		}
		if len(ds) > 0 {
			s.note(ctx, Entry{Area: AreaFallback, ItemKind: "profile", ItemID: c.ItemID, Title: ds[0].Profile, Action: ActKept,
				Reason: "You chose Keep waiting",
				Detail: fmt.Sprintf("%s wait%s another %d days for %s.", titleList(ds, 5), map[bool]string{true: "s", false: ""}[len(ds) == 1], ds[0].AfterDays, ds[0].Profile)})
		}
	default:
		return ErrUnknownChoice
	}
	return nil
}

// SetTitleFallback is the title page's Lower the bar and Back to the
// profile's own: the owner's choice, whatever the mode. On, it searches; off,
// the autopilot never turns it on again for the title.
func (s *Service) SetTitleFallback(ctx context.Context, kind string, id int64, on bool) error {
	if s.Profiles == nil {
		return fmt.Errorf("the fallback isn't available")
	}
	if err := s.Profiles.SetTitleFallback(ctx, kind, id, on, library.ByOwner); err != nil {
		return err
	}
	title := ""
	if s.ItemTitle != nil {
		title = s.ItemTitle(ctx, kind, id)
	}
	if on {
		s.note(ctx, Entry{Area: AreaFallback, ItemKind: kind, ItemID: id, Title: title, Action: ActLowered,
			Reason: "You lowered the bar on the title page", Detail: "Takes the profile's fallback until a release the profile wants turns up, then upgrades."})
		s.search(ctx, kind, id)
	} else {
		s.note(ctx, Entry{Area: AreaFallback, ItemKind: kind, ItemID: id, Title: title, Action: ActRaised,
			Reason: "You chose the profile's own qualities on the title page", Detail: "Only what the profile itself takes; the autopilot won't lower the bar for it again."})
	}
	return nil
}
