package migrate_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stayarrwhile/stayarrwhile/internal/migrate"
	"github.com/stayarrwhile/stayarrwhile/internal/migrate/migratetest"
)

// Field notes item 133, R9-2: a Sonarr root StayArrwhile can't see was
// only a warning (films alone blocked), so the series came in with every
// file "missing" and were downloaded again. A root that holds series (or
// music) now blocks the import too, saying which app keeps what there.
func TestAnUnseenSeriesRootBlocksTheImport(t *testing.T) {
	snap, _, _ := scan(t, migratetest.Primary)
	for _, a := range snap.Apps {
		if a.Kind != migrate.Sonarr || !a.Has() {
			continue
		}
		for k, raw := range a.Data {
			if k == "rootfolder" || k == "series" {
				a.Data[k] = json.RawMessage(strings.ReplaceAll(string(raw), `"/media/tv`, `"/elsewhere/tv`))
			}
		}
	}
	p := migrate.BuildPlan(snap, freshLocal(), migrate.Decisions{}, diskFS(t, migratetest.Primary))
	blocked := false
	for _, r := range p.Roots {
		if r.App == "Sonarr" && r.Status == "not-found" && !r.Blocking {
			t.Errorf("Sonarr's %s holds %s but doesn't block: %+v", r.Source, r.Holds, r)
		}
	}
	for _, b := range p.Blockers {
		blocked = blocked || (strings.Contains(b.Title, "/elsewhere/tv") && strings.HasPrefix(b.Detail, "Sonarr keeps"))
	}
	if !blocked {
		t.Fatalf("no blocker names Sonarr's unseen root: %+v", p.Blockers)
	}
}
