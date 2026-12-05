package forecast

import (
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/clock"
	"github.com/stayarrwhile/stayarrwhile/internal/db/dbtest"
	"github.com/stayarrwhile/stayarrwhile/internal/events"
	"github.com/stayarrwhile/stayarrwhile/internal/jobs"
)

// v0.2.4: the storm-warning evaluation has a worker of its own. In the
// metadata pool it waited behind the *arr import's artist refreshes (one
// MusicBrainz request a second, four workers busy for minutes), so a 4K
// film added just then showed its warning seconds late, and the e2e
// Forecast test that looks for it failed now and then.
func TestStormWarningsHaveTheirOwnPool(t *testing.T) {
	q := jobs.New(dbtest.Open(t), events.New(time.Now), clock.Real{}, slog.New(slog.NewTextHandler(io.Discard, nil)), jobs.DefaultPools)
	(&Service{}).Register(q)
	var pool string
	for _, k := range q.Kinds() {
		if k.Name == "storm_warnings" {
			pool = k.Pool
		}
	}
	if pool == "" || pool == "metadata" {
		t.Fatalf("storm_warnings runs in pool %q; it must not share the metadata pool", pool)
	}
	if jobs.DefaultPools[pool] < 1 {
		t.Fatalf("pool %q has no workers", pool)
	}
}
