package app_test

import (
	"context"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/stayarrwhile/stayarrwhile/internal/migrate"
	"github.com/stayarrwhile/stayarrwhile/internal/migrate/migratetest"
	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
)

// Field notes item 133, R9-5: the import overwrote a StayArrwhile profile
// of the same name that series (or artists, requests or people) held,
// because "unused" counted films only. A held profile keeps the owner's
// settings and says "◐ USES YOURS"; an untouched one still takes Radarr's.
func TestTheImportKeepsAProfileThatHoldsSeries(t *testing.T) {
	w := newSeriesWorld(t, nil)
	w.addSeries(t, map[string]any{"tmdbId": 91001, "monitor": "all"})
	ctx := context.Background()
	local, err := w.h.app.Migrate.LocalState(ctx)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(migratetest.Handler("radarr", filepath.Join(migratetest.Dir(), "radarr/v5"), migratetest.Key("radarr"), migratetest.NewRecorder()))
	defer srv.Close()
	var eps []migrate.Endpoint
	urls := map[string]string{}
	for _, k := range migrate.Kinds {
		if k == migrate.Radarr {
			eps = append(eps, migrate.Endpoint{Kind: k, URL: srv.URL, APIKey: migratetest.Key("radarr")})
		} else {
			eps = append(eps, migrate.Endpoint{Kind: k, URL: testfakes.RefusedURL(t)})
		}
		urls[string(k)] = eps[len(eps)-1].URL
	}
	oneAddressEach(t, urls)
	c := migrate.NewClient(10e9, false)
	c.SetRate(1e6, 1000)
	snap, err := c.Fetch(ctx, eps, "migrate.run.1", func(context.Context, string, string) error { return nil }, nil)
	if err != nil {
		t.Fatal(err)
	}
	fsys, err := migratetest.NewDiskFS(map[string]string{"radarr": "radarr/v5"})
	if err != nil {
		t.Fatal(err)
	}
	p := migrate.BuildPlan(snap, local, migrate.Decisions{}, fsys)
	held, untouched := false, false
	for _, a := range p.Actions().Profiles {
		switch {
		case a.ExistingID == w.profiles["HD-1080p"]:
			held = true
			if a.Replace {
				t.Errorf("HD-1080p holds a series, but the import plans to overwrite it")
			}
		case a.ExistingID != 0 && a.Replace:
			untouched = true
		}
	}
	if !held {
		t.Fatal("the plan has no HD-1080p to test with")
	}
	if !untouched {
		t.Error("an untouched profile of the same name should still take the imported settings")
	}
	for _, r := range p.Profiles {
		if r.Becomes == "HD-1080p" && r.Status != "◐ USES YOURS" {
			t.Errorf("the plan row should say it uses yours: %+v", r)
		}
	}
}
