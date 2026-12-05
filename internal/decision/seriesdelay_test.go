package decision

import (
	"strconv"
	"testing"
	"time"
)

// TestSeriesDelayHoldsEveryRelease is audit R1-3 (field notes item 125): a
// series' releases are decided together (an RSS sync with several
// episodes, a missing search, the pack fallback), and the delay profile was
// applied to the top-ranked one only, so every other episode was grabbed at
// once as a torrent, delay or not. Each release is now held by its own
// delay, as in Sonarr, and keeps its episodes while it waits.
func TestSeriesDelayHoldsEveryRelease(t *testing.T) {
	p := profile("HD-1080p")
	p.FormatScores = map[int]int{}
	dp := DelayProfile{Order: 1, PreferredProtocol: Usenet, TorrentDelay: 6 * time.Hour, BypassIfHighestQuality: true}
	ctx := &Context{Now: now, Profile: p, Definitions: defs(), DelayProfiles: []DelayProfile{dp},
		Settings: DefaultSettings(), Search: "rss", FreeSpace: -1}
	mk := func(ep int, id int64) Item {
		return Item{Kind: "episode", Title: "Show", Season: 1, Episodes: []int{ep}, EpisodeIDs: []int64{id},
			Label: "S01E0" + strconv.Itoa(ep), OriginalLanguage: "english"}
	}
	recent := func(c *Candidate) { c.PublishDate = now.Add(-10 * time.Minute) }
	old := func(c *Candidate) { c.PublishDate = now.Add(-10 * time.Hour) }
	pairs := []Pair{
		{Item: mk(5, 105), Candidate: cand("Show.S01E05.1080p.WEB.h264-GRP", torrent(50), size(2), recent)},
		{Item: mk(6, 106), Candidate: cand("Show.S01E06.1080p.WEB.h264-GRP", torrent(50), size(2), recent)},
		// Old enough that its delay is over: grabbed.
		{Item: mk(7, 107), Candidate: cand("Show.S01E07.1080p.WEB.h264-GRP", torrent(50), size(2), old)},
		// A lower release for E05 that the delay doesn't hold (720p, but
		// posted long ago): E05 waits for the better one instead.
		{Item: mk(5, 105), Candidate: cand("Show.S01E05.720p.WEB.h264-GRP", torrent(50), size(1), old)},
	}
	for i := range pairs {
		pairs[i].Candidate.GUID = "g" + strconv.Itoa(i)
	}
	ds := EvaluatePairs(ctx, pairs)
	grab, held := BestSet(ds)
	names := func(ds []Decision) []string {
		out := []string{}
		for _, d := range ds {
			out = append(out, d.Candidate.Title)
		}
		return out
	}
	if len(grab) != 1 || grab[0].Candidate.Title != "Show.S01E07.1080p.WEB.h264-GRP" {
		t.Errorf("grabbed %v, want only E07 (its delay is over)", names(grab))
	}
	if len(held) != 2 {
		t.Errorf("held %v, want E05 and E06 (1080p, 10 minutes old, 6 h torrent delay)", names(held))
	}
	for _, d := range held {
		if d.PendingUntil.IsZero() || !d.Has(CodeDelayPending) {
			t.Errorf("%s held without its own delay: %v %v", d.Candidate.Title, d.PendingUntil, codes(d))
		}
	}

	// A manual search shows everything as it is: no delay.
	ctx.Search = "manual"
	ds = EvaluatePairs(ctx, pairs)
	for _, d := range ds {
		if d.Has(CodeDelayPending) {
			t.Errorf("a manual search held %s", d.Candidate.Title)
		}
	}
}
