package indexers

import (
	"testing"
	"time"
)

// The note a search leaves when indexers were missed (v0.2.5): one entry
// per indexer however many queries ran (a series' episodes), indexers that
// aren't for this search left out, and the earliest time one is back.
func TestCoverage(t *testing.T) {
	at := func(m int) int64 { return time.Date(2026, 11, 25, 17, m, 0, 0, time.UTC).UnixMilli() }
	query := []Result{
		{IndexerID: 1, Indexer: "LimeTorrents", Skipped: "Indexer LimeTorrents is resting after errors until 17:33",
			Gap: "LimeTorrents resting until 17:33", RetryAt: at(33)},
		{IndexerID: 2, Indexer: "The Pirate Bay", Count: 4},
		{IndexerID: 3, Indexer: "YTS", Skipped: "YTS nothing to ask it"},
	}
	second := []Result{
		{IndexerID: 1, Indexer: "LimeTorrents", Skipped: "…", Gap: "LimeTorrents resting until 17:33", RetryAt: at(33)},
		{IndexerID: 2, Indexer: "The Pirate Bay", Error: "…", Gap: "The Pirate Bay didn't answer", RetryAt: at(41)},
		{IndexerID: 3, Indexer: "YTS", Skipped: "YTS nothing to ask it"},
	}
	searched, total, gaps, retry := Coverage(append(query, second...))
	if searched != 0 || total != 2 || len(gaps) != 2 || !retry.Equal(time.UnixMilli(at(33))) {
		t.Errorf("Coverage = %d of %d, %q, %s", searched, total, gaps, retry)
	}
	if got, want := CoverageNote(query), "searched 1 of 2 indexers · LimeTorrents resting until 17:33"; got != want {
		t.Errorf("note %q, want %q", got, want)
	}
	if got := CoverageNote([]Result{{IndexerID: 2, Indexer: "The Pirate Bay", Count: 4}}); got != "" {
		t.Errorf("every indexer answered, yet note %q", got)
	}
}
