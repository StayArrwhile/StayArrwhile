package api

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/stayarrwhile/stayarrwhile/internal/decision"
	"github.com/stayarrwhile/stayarrwhile/internal/library"
	"github.com/stayarrwhile/stayarrwhile/internal/quality"
)

// lowerWords says, for a replace that may take a lower quality, how many
// files may go lower and from what to what: from the file's resolution to
// the best one under it the file's profile takes (" Up to 28 may go lower:
// 25 from 2160p to 1080p, 3 from 1080p to 720p."). A file whose profile
// takes nothing lower can't go lower, and isn't counted.
func (s *Server) lowerWords(ctx context.Context, ms []library.Misfit) string {
	profiles := map[int64]*decision.Profile{}
	moves := map[[2]int]int{}
	n := 0
	for _, m := range ms {
		pr, ok := profiles[m.ProfileID]
		if !ok {
			if p, err := s.Profiles.Get(ctx, m.ProfileID); err == nil {
				pr = &p
			}
			profiles[m.ProfileID] = pr
		}
		q, _ := quality.ByID(m.QualityID)
		if pr == nil || q.Resolution <= 0 {
			continue
		}
		if to := bestBelow(*pr, q.Resolution); to > 0 {
			moves[[2]int{q.Resolution, to}]++
			n++
		}
	}
	if n == 0 {
		return ""
	}
	keys := make([][2]int, 0, len(moves))
	for k := range moves {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		return moves[keys[i]] > moves[keys[j]] || moves[keys[i]] == moves[keys[j]] && keys[i][0] > keys[j][0]
	})
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, fmt.Sprintf("%d from %dp to %dp", moves[k], k[0], k[1]))
	}
	return fmt.Sprintf(" With a lower quality allowed, up to %d may go lower: %s.", n, strings.Join(parts, ", "))
}

// bestBelow is the highest resolution under res the profile takes (0: none).
func bestBelow(p decision.Profile, res int) int {
	best := 0
	for _, it := range p.Items {
		if !it.Allowed {
			continue
		}
		for _, id := range it.Members() {
			if q, ok := quality.ByID(id); ok && q.Resolution < res && q.Resolution > best {
				best = q.Resolution
			}
		}
	}
	return best
}
