package migrate_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stayarrwhile/stayarrwhile/internal/migrate"
	"github.com/stayarrwhile/stayarrwhile/internal/migrate/migratetest"
	"github.com/stayarrwhile/stayarrwhile/internal/pathmatch"
)

// TestRootFoldersTranslateTheShare is field notes item 1: on Windows,
// Radarr and Sonarr name their root folders by the share
// (//nas/share/Media/Movies) or a drive letter
// (M:\Media\TV), while StayArrwhile sees the share at /media. With
// the share's names known (STAYARR_MEDIA_SOURCE, set by the installer),
// the import fills in /media/… itself instead of "▲ NOT FOUND HERE".
func TestRootFoldersTranslateTheShare(t *testing.T) {
	snap, _, _ := scan(t, migratetest.Primary)
	rewrite := map[migrate.Kind]string{
		migrate.Radarr: "//nas/share/Media/",
		migrate.Sonarr: `M:\\Media\\`, // JSON-escaped backslashes
	}
	for _, a := range snap.Apps {
		to, ok := rewrite[a.Kind]
		if !ok || !a.Has() {
			continue
		}
		for k, raw := range a.Data {
			if k == "rootfolder" || k == "movie" || k == "series" {
				a.Data[k] = json.RawMessage(strings.ReplaceAll(string(raw), `"/media/`, `"`+to))
			}
		}
	}
	fsys := diskFS(t, migratetest.Primary)

	before := migrate.BuildPlan(snap, freshLocal(), migrate.Decisions{}, fsys)
	for _, r := range before.Roots {
		if (r.App == "Radarr" || r.App == "Sonarr") && r.Status != "not-found" {
			t.Fatalf("without the share's names, %s %s should be not found (as in v0.1.2): %+v", r.App, r.Source, r)
		}
	}

	local := freshLocal()
	local.HostPaths = pathmatch.Aliases("//nas/share/Media|M:/Media", "/media")
	p := migrate.BuildPlan(snap, local, migrate.Decisions{}, fsys)
	seen := map[string]string{}
	for _, r := range p.Roots {
		if r.App != "Radarr" && r.App != "Sonarr" {
			continue
		}
		if r.Status != "mapped" {
			t.Fatalf("%s %s: %s (%s), want mapped", r.App, r.Source, r.Status, r.Problem)
		}
		seen[r.App] = r.Local
	}
	if seen["Radarr"] != "/media/films" || seen["Sonarr"] != "/media/tv" {
		t.Fatalf("local paths = %v", seen)
	}
}
