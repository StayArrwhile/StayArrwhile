package decision

import (
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strconv"

	"github.com/stayarrwhile/stayarrwhile/internal/parser"
)

var trailingYear = regexp.MustCompile(`^(.*?)[\s(]*((?:19|20)\d{2})\)?$`)

// SeriesTitleMatches reports whether a parsed series title names the
// series: its title or an alternative title, with or without the year
// ("Undertow 2025", "Undertow (2025)").
func SeriesTitleMatches(parsed, title string, year int, alts []string) bool {
	got := parser.CleanTitle(parsed)
	if got == "" {
		return false
	}
	names := append([]string{title}, alts...)
	for _, n := range names {
		want := parser.CleanTitle(n)
		if got == want {
			return true
		}
		if year > 0 && got == want+strconv.Itoa(year) {
			return true
		}
	}
	// "Title 2025" where the year isn't the series' year still names it
	// when the bare title matches and the year is close (a remake shares
	// the title; the library holds one).
	if m := trailingYear.FindStringSubmatch(parsed); m != nil {
		bare := parser.CleanTitle(m[1])
		y, _ := strconv.Atoi(m[2])
		for _, n := range names {
			if bare == parser.CleanTitle(n) && (year == 0 || y == year) {
				return true
			}
		}
	}
	return false
}

// EpisodeLabel names episodes the way the UI does: "S02E05", "S01E06–E08",
// "Season 2", "Seasons 1–3".
func EpisodeLabel(season int, seasons []int, episodes []int, pack bool) string {
	if pack {
		if len(seasons) > 1 {
			ss := slices.Clone(seasons)
			sort.Ints(ss)
			return fmt.Sprintf("Seasons %d–%d", ss[0], ss[len(ss)-1])
		}
		return fmt.Sprintf("Season %d", season)
	}
	if len(episodes) == 0 {
		return fmt.Sprintf("S%02d", season)
	}
	es := slices.Clone(episodes)
	sort.Ints(es)
	if len(es) == 1 {
		return fmt.Sprintf("S%02dE%02d", season, es[0])
	}
	return fmt.Sprintf("S%02dE%02d–E%02d", season, es[0], es[len(es)-1])
}

func checkEpisodeIdentity(s *evalState) string {
	it := s.item
	// An indexer that names the series by id is trusted over the name.
	idMatch := false
	switch {
	case s.cand.TVDbID != 0 && it.TVDbID != 0:
		if s.cand.TVDbID != it.TVDbID {
			return fmt.Sprintf("The indexer says this is TVDB %d, not %s (TVDB %d)", s.cand.TVDbID, it.Title, it.TVDbID)
		}
		idMatch = true
	case s.cand.TMDbID != 0 && it.TMDbID != 0:
		if s.cand.TMDbID != it.TMDbID {
			return fmt.Sprintf("The indexer says this is TMDB %d, not %s (TMDB %d)", s.cand.TMDbID, it.Title, it.TMDbID)
		}
		idMatch = true
	}
	if !idMatch && !SeriesTitleMatches(s.parsed.Title, it.Title, it.Year, it.AltTitles) {
		return fmt.Sprintf("Couldn't match %q to %s", s.parsed.Title, it.Title)
	}
	if it.Unmapped != "" {
		return fmt.Sprintf("%s has no %s", it.Title, it.Unmapped)
	}
	if len(it.EpisodeIDs) == 0 {
		return "Couldn't tell which episodes this release is"
	}
	if it.NotRequested != "" {
		return fmt.Sprintf("Not the episode being searched for: this is %s", it.NotRequested)
	}
	return ""
}

func isPack(p parser.Release) bool { return p.IsSeasonPack || p.IsMultiSeason }

func checkEpisodePack(s *evalState) string {
	pack := isPack(s.parsed)
	switch {
	case pack && !s.item.AllowSeasonPack:
		return fmt.Sprintf("%s pack, but only single episodes are wanted", packName(s))
	case pack && s.item.Unaired > 0:
		n := s.item.Unaired
		return fmt.Sprintf("%s pack, but %d of its episodes %s aired yet", packName(s), n, map[bool]string{true: "hasn't", false: "haven't"}[n == 1])
	case !pack && s.item.PackOnly:
		return fmt.Sprintf("%s on its own, but this series waits for season packs", s.item.Label)
	}
	return ""
}

func packName(s *evalState) string {
	if s.parsed.IsMultiSeason && len(s.parsed.Seasons) > 1 {
		return EpisodeLabel(0, s.parsed.Seasons, nil, true)
	}
	return fmt.Sprintf("Season %d", s.parsed.Season)
}

// sizeSubject names what a size limit is for: "a 112-minute film", "1
// episode (45 min)", "8 episodes (360 min)".
func sizeSubject(it Item) string {
	if it.IsAlbum() {
		return fmt.Sprintf("a %d-minute album", it.RuntimeMin)
	}
	if !it.IsEpisode() {
		return fmt.Sprintf("a %d-minute film", it.RuntimeMin)
	}
	n := max(len(it.EpisodeIDs), 1)
	return fmt.Sprintf("%d %s (%d min)", n, map[bool]string{true: "episode", false: "episodes"}[n == 1], it.RuntimeMin)
}

// Pair is one candidate with the item (episodes) it covers.
type Pair struct {
	Item      Item
	Candidate Candidate
}

// EvaluatePairs is Evaluate for releases that each cover their own
// episodes (series): every pair is evaluated against its own item, then
// all are ranked together. The delay profile applies to each accepted
// release with its own episodes, as in Sonarr: applied to the best alone,
// every other episode in an RSS sync or a missing search was grabbed at
// once, delay or not (audit R1-3).
func EvaluatePairs(ctx *Context, pairs []Pair) []Decision {
	if len(pairs) == 0 {
		return []Decision{}
	}
	if dp := DelayProfileFor(ctx.DelayProfiles, pairs[0].Item.Tags); dp != nil {
		ctx.preferred = dp.PreferredProtocol
	}
	out := make([]Decision, 0, len(pairs))
	items := map[string]Item{}
	for _, p := range pairs {
		d := evaluateOne(ctx, p.Item, p.Candidate)
		d.EpisodeIDs, d.Label = p.Item.EpisodeIDs, p.Item.Label
		items[p.Candidate.GUID+"|"+strconv.Itoa(p.Candidate.IndexerID)] = p.Item
		out = append(out, d)
	}
	Rank(ctx, out)
	if ctx.Search != "manual" {
		for i := range out {
			if !out[i].Accepted() {
				continue
			}
			until, pending := PendingUntil(ctx, items[out[i].Candidate.GUID+"|"+strconv.Itoa(out[i].Candidate.IndexerID)], out[i])
			if pending {
				holdUntil(&out[i], until)
			}
		}
	}
	return out
}

// BestSet picks what to grab from ranked series decisions: the best
// accepted release, then the next best that covers none of the episodes
// already taken, and so on (a season pack, or the episodes one by one).
// A release the delay profile holds back keeps its episodes (they wait for
// it, not for a lesser release) and is returned in held.
func BestSet(ds []Decision) (grab, held []Decision) {
	taken := map[int64]bool{}
	for _, d := range ds {
		delayed := !d.PendingUntil.IsZero() && d.TemporarilyRejected() && len(d.Rejections) == 1 && d.Has(CodeDelayPending)
		if (!delayed && !d.Accepted()) || len(d.EpisodeIDs) == 0 {
			continue
		}
		overlap := false
		for _, id := range d.EpisodeIDs {
			if taken[id] {
				overlap = true
			}
		}
		if overlap {
			continue
		}
		for _, id := range d.EpisodeIDs {
			taken[id] = true
		}
		if delayed {
			held = append(held, d)
			continue
		}
		grab = append(grab, d)
	}
	return grab, held
}

// episodeCount is how many episodes a decision covers (0 for films).
func episodeCount(d Decision) int { return len(d.EpisodeIDs) }

// Missing fraction helpers for the season-pack rule (DECISION-ENGINE §8).

// PreferSeasonSearch applies the ≥50% rule: search the whole season when at
// least half of its aired, monitored episodes are missing.
func PreferSeasonSearch(missing, aired int) bool {
	return aired > 0 && missing*2 >= aired
}
