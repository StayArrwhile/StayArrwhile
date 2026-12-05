package app_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
)

// carrySeries writes a carried Sonarr series as the import's plan does.
func carrySeries(t *testing.T, w *seriesWorld, sourceID string, series map[string]any, eps, files []map[string]any, local string) {
	t.Helper()
	ctx := context.Background()
	sj, _ := json.Marshal(series)
	ej, _ := json.Marshal(eps)
	fj, _ := json.Marshal(files)
	payload, _ := json.Marshal(map[string]any{"series": json.RawMessage(sj), "episodes": json.RawMessage(ej), "episodeFiles": json.RawMessage(fj),
		"localPath": local, "profile": "HD-1080p", "tags": []string{}, "filesFound": 0, "rootReachable": false})
	if _, err := w.h.app.DB.SQL.ExecContext(ctx, `INSERT OR IGNORE INTO migrate_runs (id, started_at, status) VALUES (1, 1, 'done')`); err != nil {
		t.Fatal(err)
	}
	if err := w.h.app.DB.Q.PutMigrateItem(ctx, dbgen.PutMigrateItemParams{Source: "sonarr@test", Kind: "series", SourceID: sourceID, RunID: 1,
		App: "sonarr", Title: series["title"].(string), Outcome: "carried", PayloadJson: string(payload), At: 1}); err != nil {
		t.Fatal(err)
	}
}

// Field notes item 133, R9-2: a carried series whose root StayArrwhile
// can't see came in with every file "missing", so the missing search
// downloaded the whole TV library again. It now waits, carried, until the
// folder can be seen.
func TestACarriedSeriesWaitsForAFolderItCantSee(t *testing.T) {
	w := newSeriesWorld(t, []testfakes.Release{
		{Title: "Undertow.S01E01.Pilot.1080p.WEB-DL.DDP5.1.H.264-NTb", Size: 2300 << 20, Age: 200 * 24 * time.Hour, Seeders: 140, TVDbID: 401001},
	})
	carrySeries(t, w, "1", map[string]any{"id": 1, "title": "Undertow", "year": 2025, "tvdbId": 401001, "tmdbId": 91001, "path": "/tv/Undertow (2025)",
		"rootFolderPath": "/tv", "qualityProfileId": 1, "monitored": true, "seriesType": "standard", "airTime": "21:00",
		"seasons": []map[string]any{{"seasonNumber": 1, "monitored": true}}},
		[]map[string]any{{"id": 11, "seasonNumber": 1, "episodeNumber": 1, "title": "Pilot", "airDate": "2025-01-07", "airDateUtc": "2025-01-07T21:00:00Z", "monitored": true, "episodeFileId": 101}},
		[]map[string]any{{"id": 101, "seriesId": 1, "seasonNumber": 1, "path": "/tv/Undertow (2025)/Season 01/Undertow - S01E01 - Pilot [WEBDL-1080p].mkv",
			"relativePath": "Season 01/Undertow - S01E01 - Pilot [WEBDL-1080p].mkv", "size": 2400000000,
			"quality": map[string]any{"quality": map[string]any{"id": 3, "name": "WEBDL-1080p"}, "revision": map[string]any{"version": 1}}}},
		"/tv-not-mounted-here/Undertow (2025)")
	ctx := context.Background()
	res, err := w.h.app.Migrate.ConsumeSeries(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if res.Series != 0 || res.FilesMissing != 0 || len(res.Notes) == 0 || !strings.Contains(strings.Join(res.Notes, " "), "can't see") {
		t.Fatalf("ConsumeSeries: %+v", res)
	}
	if n := w.h.app.Migrate.PendingSeries(ctx); n == 0 {
		t.Fatal("the series should stay carried, to come in once the folder can be seen")
	}
	w.runJob(t, "missing_search")
	if got := w.qbit.Added(); len(got) > 0 {
		t.Fatalf("the series whose files StayArrwhile can't see was searched and grabbed: %v", got)
	}
}

// Field notes item 133, R9-3: Seerr keeps old requests "approved" for ever;
// carried over, one re-searched a film the owner had stopped following in
// Radarr (deleted after watching, say). An approved request now moves on
// only while its title is followed.
func TestACarriedApprovedRequestLeavesAnUnfollowedFilmAlone(t *testing.T) {
	w := newFilmWorld(t, northlightReleases, nil)
	var film map[string]any
	expect(t, w.c.do("POST", "/api/v1/films", map[string]any{"tmdbId": 812001, "profileId": w.profiles["HD-1080p"], "monitored": false, "search": false}, &film), http.StatusCreated)
	id := int64(film["id"].(float64))
	ctx := context.Background()
	owner, err := w.h.app.DB.Q.GetOwner(ctx)
	if err != nil {
		t.Fatal(err)
	}
	row, err := w.h.app.DB.Q.CreateRequest(ctx, dbgen.CreateRequestParams{UserID: owner.ID, Kind: "film", TmdbID: 812001,
		Title: "Northlight", Year: 2024, SeasonsJson: "[]", ItemID: &id, Status: "approved", Source: "seerr", SeerrID: 41,
		Now: time.Now().Add(-400 * 24 * time.Hour).UnixMilli()})
	if err != nil {
		t.Fatal(err)
	}
	w.h.app.Requests.ReconcileAll(ctx)
	got, _ := w.h.app.DB.Q.GetRequest(ctx, row.ID)
	var searches int
	if err := w.h.app.DB.SQL.QueryRow(`SELECT count(*) FROM jobs WHERE kind = 'film_search'`).Scan(&searches); err != nil {
		t.Fatal(err)
	}
	if got.Status != "approved" || searches != 0 {
		t.Fatalf("an unfollowed film's carried request: status %s, %d film searches queued", got.Status, searches)
	}
	// Followed again, it moves on and is searched.
	expect(t, w.c.do("PUT", fmt.Sprintf("/api/v1/films/%d", id), map[string]any{"monitored": true, "profileId": w.profiles["HD-1080p"], "minimumAvailability": "released"}, nil), http.StatusOK)
	w.h.app.Requests.ReconcileAll(ctx)
	if got, _ := w.h.app.DB.Q.GetRequest(ctx, row.ID); got.Status != "searching" {
		t.Fatalf("followed again, the request is %s, want searching", got.Status)
	}
}

// Field notes item 133, R9-6: one carried series that couldn't be created
// (here its folder belongs to a series already in the library, matched to
// another TMDB entry) stopped every later one, the same way at every
// start-up. It's now set aside with the reason, and the rest come in.
func TestOneSeriesThatCantComeInDoesntStopTheRest(t *testing.T) {
	w := newSeriesWorld(t, nil)
	sr := w.addSeries(t, map[string]any{"tmdbId": 91001, "monitor": "all"})
	taken := sr["path"].(string)
	carrySeries(t, w, "1", map[string]any{"id": 1, "title": "Undertow (other match)", "year": 2025, "tvdbId": 999001, "tmdbId": 999002, "path": taken,
		"monitored": true, "seriesType": "standard", "seasons": []map[string]any{}}, []map[string]any{}, []map[string]any{}, taken)
	carrySeries(t, w, "2", map[string]any{"id": 2, "title": "Second Show", "year": 2020, "tvdbId": 999003, "tmdbId": 999004, "path": "/tv/Second Show (2020)",
		"monitored": true, "seriesType": "standard", "seasons": []map[string]any{}}, []map[string]any{}, []map[string]any{}, "/tv/Second Show (2020)")
	ctx := context.Background()
	res, err := w.h.app.Migrate.ConsumeSeries(ctx)
	if err != nil {
		t.Fatalf("ConsumeSeries: %v", err)
	}
	var second int
	if err := w.h.app.DB.SQL.QueryRow(`SELECT count(*) FROM series WHERE title = 'Second Show'`).Scan(&second); err != nil {
		t.Fatal(err)
	}
	if second != 1 {
		t.Fatalf("the second series didn't come in: %+v", res)
	}
	if !strings.Contains(strings.Join(res.Notes, " "), "already has its folder") {
		t.Errorf("the notes should say why the first didn't: %v", res.Notes)
	}
	if n := w.h.app.Migrate.PendingSeries(ctx); n != 0 {
		t.Errorf("%d still pending, so the job would run again at every start", n)
	}
}
