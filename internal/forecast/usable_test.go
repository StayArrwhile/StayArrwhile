package forecast

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/stayarrwhile/stayarrwhile/internal/indexers"
)

// Item 165's neighbour (rule 8): the storm forecast's coverage check said
// an indexer with one or two failures couldn't search, though searches
// still ask it (it rests only after three), so a coverage-gap warning
// there was a false alarm. usable() follows indexers.Answering for every
// state and reason the server can produce (testdata/indexers/answering.json,
// which indexers' and the web's tests read too); it only adds the clock: a
// rest or an hourly limit still running at that hour keeps it out.
func TestUsableFollowsAnswering(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "testdata", "indexers", "answering.json"))
	if err != nil {
		t.Fatal(err)
	}
	var table struct {
		Rows []struct {
			State, Reason string
			Answering     bool
		}
	}
	if err := json.Unmarshal(b, &table); err != nil {
		t.Fatal(err)
	}
	const now, hour = int64(1_000_000_000), int64(3_600_000)
	hhmm := func(int64) string { return "14:20" }
	for _, r := range table.Rows {
		resting := r.State == indexers.StateBackoff || r.State == indexers.StateLimited
		ix := indexers.Indexer{Enabled: r.State != indexers.StateDisabled, EnableSearch: true,
			Status: indexers.Status{State: r.State, Reason: r.Reason, DisabledUntil: now + hour, LimitResetAt: now + hour}}
		// While a rest runs: what answers and isn't resting.
		if got, why := usable(ix, now+hour/2, hhmm); got != (r.Answering && !resting) {
			t.Errorf("%s/%s during its rest: usable %v (%q), want %v", r.State, r.Reason, got, why, r.Answering && !resting)
		}
		// After it: what answers, and what was only resting.
		if got, why := usable(ix, now+2*hour, hhmm); got != (r.Answering || resting) {
			t.Errorf("%s/%s after its rest: usable %v (%q), want %v", r.State, r.Reason, got, why, r.Answering || resting)
		}
	}
	if ok, why := usable(indexers.Indexer{Enabled: true, EnableSearch: true, Status: indexers.Status{State: indexers.StateFailing, Failures: 2}}, now, hhmm); !ok {
		t.Errorf("an indexer with 2 failures, still searched, counts as unusable: %q", why)
	}
}
