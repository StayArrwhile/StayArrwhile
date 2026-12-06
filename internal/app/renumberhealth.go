package app

import (
	"cmp"
	"context"
	"fmt"
	"slices"

	"github.com/stayarrwhile/stayarrwhile/internal/health"
	"github.com/stayarrwhile/stayarrwhile/internal/importer"
)

// renumberedChecks says, on the System screen, what keeps a series from
// following TMDB's renumbering, in plain words with what to do: an episode
// that can't move to its new number (a row TMDB no longer lists still has
// a file there, say), and an episode file that keeps its old name (its new
// one is taken, a sidecar can't follow). Both are tried again at each
// refresh, and the check goes once nothing is left; until then it would
// only have been a line in the log at every refresh.
func (a *App) renumberedChecks(ctx context.Context) []health.Check {
	var out []health.Check
	type series struct {
		id        int64
		title     string
		held      []string
		keepNames []string
	}
	var order []int64
	by := map[int64]*series{}
	get := func(id int64, title string) *series {
		if s, ok := by[id]; ok {
			return s
		}
		by[id] = &series{id: id, title: title}
		order = append(order, id)
		return by[id]
	}
	if rows, err := a.DB.Q.ListRenumberHeld(ctx); err == nil {
		for _, r := range rows {
			s := get(r.SeriesID, r.SeriesTitle)
			s.held = append(s.held, r.Problem)
		}
	}
	if rows, err := a.DB.Q.ListRenumberedProblems(ctx); err == nil {
		for _, r := range rows {
			s := get(r.SeriesID, r.SeriesTitle)
			s.keepNames = append(s.keepNames, r.Problem)
		}
	}
	for _, id := range order {
		keep := by[id].keepNames // the file in the way first, then those waiting on it
		slices.SortStableFunc(keep, func(a, b string) int {
			return cmp.Compare(b2n(importer.RenumberWaiting(a)), b2n(importer.RenumberWaiting(b)))
		})
		s := by[id]
		c := health.Check{ID: fmt.Sprintf("renumbered-%d", s.id), Kind: "library", Tone: health.Warn, Fix: "Open the series",
			Href: fmt.Sprintf("/series/%d", s.id)}
		if len(s.held) > 0 {
			c.Title = s.title + ": TMDB's new episode numbers can't be followed yet"
			c.State = "▲ " + plural(len(s.held), "episode held", "episodes held")
			c.Detail = s.held[0] + andMore(len(s.held)) + " Until then the season keeps the numbers it had, and each file serves the episode it is. " +
				"Delete what's in the way (the old episode's file, or its download in Activity) if you don't want it, then refresh the series."
		} else {
			c.Title = s.title + ": renumbered episode files keep their old names"
			c.State = "▲ " + plural(len(s.keepNames), "file waits", "files wait")
			c.Detail = s.keepNames[0] + andMore(len(s.keepNames)) + " Each refresh tries again."
		}
		out = append(out, c)
	}
	return out
}

func andMore(n int) string {
	if n < 2 {
		return ""
	}
	return fmt.Sprintf(" %d more like it.", n-1)
}

func b2n(b bool) int {
	if b {
		return 1
	}
	return 0
}
