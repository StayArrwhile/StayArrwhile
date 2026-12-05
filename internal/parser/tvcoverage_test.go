package parser

import (
	"strings"
	"testing"
)

// tvCategory sorts a TV corpus case into the phase 4 categories by what it
// expects (a case may count in several).
func tvCategories(c Case) []string {
	e := c.Expected
	var out []string
	if e.Episodes != nil && len(*e.Episodes) > 1 {
		out = append(out, "multi-episode")
	}
	if e.AirDate != nil {
		out = append(out, "daily")
	}
	if e.AbsoluteEpisodes != nil && len(*e.AbsoluteEpisodes) > 0 {
		out = append(out, "anime absolute")
	}
	multi := e.MultiSeason != nil && *e.MultiSeason
	if e.FullSeason != nil && *e.FullSeason && !multi {
		out = append(out, "season pack")
	}
	if multi {
		out = append(out, "multi-season pack")
	}
	if (e.Season != nil && *e.Season == 0 && e.Episodes != nil && len(*e.Episodes) > 0) || (e.Special != nil && *e.Special) {
		out = append(out, "special")
	}
	if (e.Version != nil && *e.Version > 1) || (e.Repack != nil && *e.Repack) || (e.Real != nil && *e.Real > 0) {
		out = append(out, "proper/repack")
	}
	return out
}

// TestTVCorpusCoverage is the phase 4 checklist's corpus item: every TV
// category has cases (upstream Sonarr ones plus StayArrwhile's own in
// tv.jsonl), and TestCorpus requires every one of them to pass.
func TestTVCorpusCoverage(t *testing.T) {
	min := map[string]int{
		"multi-episode": 50, "daily": 30, "anime absolute": 50, "season pack": 30,
		"multi-season pack": 10, "special": 4, "proper/repack": 30,
	}
	total := map[string]int{}
	own := map[string]int{}
	for file, cases := range loadCorpus(t) {
		for _, c := range cases {
			if c.Kind != "tv" || c.Fn != "" {
				continue
			}
			for _, cat := range tvCategories(c) {
				total[cat]++
				if file == "tv.jsonl" && strings.HasPrefix(c.Src, "stayarr-tv") {
					own[cat]++
				}
			}
		}
	}
	for cat, want := range min {
		t.Logf("%-18s %4d cases (%d hand-written for phase 4)", cat, total[cat], own[cat])
		if total[cat] < want {
			t.Errorf("%s: %d cases, want at least %d", cat, total[cat], want)
		}
		if own[cat] < 3 {
			t.Errorf("%s: only %d hand-written cases in tv.jsonl, want at least 3", cat, own[cat])
		}
	}
}
