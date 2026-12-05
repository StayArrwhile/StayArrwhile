package app_test

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
)

// Field notes item 133, R9-4: Sonarr API DELETE /queue/{id} took a record
// id (download id × 1000 + n) for a download id whenever a download had
// that id, so once ids reached the thousands it removed another download,
// with its files. The id is now resolved against the queue as it is.
func TestCompatQueueDeleteRemovesTheRecordsOwnDownload(t *testing.T) {
	w := newSeriesWorld(t, []testfakes.Release{
		{Title: "Undertow.S02E04.Harbour.Lights.1080p.WEB-DL.DDP5.1.H.264-NTb", Size: 2300 << 20, Age: 2 * time.Hour, Seeders: 140},
	})
	w.qbit.Step = 0.0001
	sr := w.addSeries(t, map[string]any{"tmdbId": 91001, "monitor": "all", "airTime": "21:00"})
	sid := sr["id"].(float64)
	eps := w.episodes(t, sid)
	expect(t, w.c.do("POST", "/api/v1/series/"+jsonNum(sid)+"/search", map[string]any{"episodeIds": []float64{eps["S02E04"]["id"].(float64)}}, nil), http.StatusAccepted)
	waitFor(t, "S2E4 to be downloading", 15*time.Second, func() bool {
		var q struct{ Items []struct{ Status string } }
		w.c.do("GET", "/api/v1/queue", nil, &q)
		return len(w.qbit.Added()) == 1 && len(q.Items) == 1 && q.Items[0].Status == "downloading"
	})
	// An old, imported download whose id is the queued one's × 1000.
	ctx := context.Background()
	conn, err := w.h.app.DB.SQL.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var firstID int64
	if err := conn.QueryRowContext(ctx, `SELECT id FROM downloads`).Scan(&firstID); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`CREATE TEMP TABLE r9 AS SELECT * FROM downloads WHERE id = ` + jsonNum(float64(firstID)),
		`UPDATE r9 SET id = ` + jsonNum(float64(firstID*1000)) + `, download_id = 'deadbeefdeadbeefdeadbeefdeadbeefdeadbeef', status = 'imported', grabbed_at = grabbed_at - 1`,
		`INSERT INTO downloads SELECT * FROM r9`,
	} {
		if _, err := conn.ExecContext(ctx, q); err != nil {
			t.Fatal(q, err)
		}
	}
	conn.Close()
	tool := w.h.client()
	tool.key = apiKey(t, w.c)
	var page struct {
		Records []struct {
			ID              int64 `json:"id"`
			DownloadQueueID int64 `json:"downloadQueueId"`
		} `json:"records"`
	}
	expect(t, tool.do("GET", "/sonarr/api/v3/queue", nil, &page), http.StatusOK)
	rec := page.Records[0]
	if rec.ID != firstID*1000 {
		t.Fatalf("the test wants the record id to collide: record %d, download %d", rec.ID, firstID)
	}
	// An id that's neither a record nor a queued download is refused.
	expect(t, tool.do("DELETE", "/sonarr/api/v3/queue/"+jsonNum(float64(firstID*1000+999))+"?removeFromClient=true", nil, nil), http.StatusNotFound)
	expect(t, tool.do("DELETE", "/radarr/api/v3/queue/"+jsonNum(float64(firstID*1000))+"?removeFromClient=true", nil, nil), http.StatusNotFound)
	expect(t, tool.do("DELETE", "/sonarr/api/v3/queue/"+jsonNum(float64(rec.ID))+"?removeFromClient=true&blocklist=false", nil, nil), http.StatusOK)
	var s1, s2 string
	w.h.app.DB.SQL.QueryRow(`SELECT status FROM downloads WHERE id = ?`, firstID).Scan(&s1)
	w.h.app.DB.SQL.QueryRow(`SELECT status FROM downloads WHERE id = ?`, firstID*1000).Scan(&s2)
	if s1 != "removed" || s2 != "imported" {
		t.Fatalf("the queued download %d is %s (want removed); the old one %d is %s (want imported)", firstID, s1, firstID*1000, s2)
	}
}

// Field notes item 133, R9-1: Overseerr and Jellyseerr add a series through
// the Sonarr API with the seasons asked for monitored and the rest not, and
// no addOptions.monitor. The seasons were ignored: the whole series was
// monitored and searched.
func TestASonarrAPIAddMonitorsOnlyTheSeasonsAskedFor(t *testing.T) {
	w := newSeriesWorld(t, nil)
	tool := w.h.client()
	tool.key = apiKey(t, w.c)
	body := map[string]any{
		"tvdbId": 401001, "title": "Undertow", "qualityProfileId": w.profiles["HD-1080p"],
		"seasons":      []map[string]any{{"seasonNumber": 1, "monitored": false}, {"seasonNumber": 2, "monitored": true}},
		"seasonFolder": true, "monitored": true, "seriesType": "standard",
		"addOptions": map[string]any{"ignoreEpisodesWithFiles": true, "searchForMissingEpisodes": false},
	}
	var sr map[string]any
	expect(t, tool.do("POST", "/sonarr/api/v3/series", body, &sr), http.StatusCreated)
	eps := w.episodes(t, sr["id"].(float64))
	if eps["S01E01"]["monitored"] != false || eps["S02E01"]["monitored"] != true {
		t.Fatalf("asked for season 2 only: S01E01 monitored=%v, S02E01 monitored=%v", eps["S01E01"]["monitored"], eps["S02E01"]["monitored"])
	}
	for _, s := range sr["seasons"].([]any) {
		m := s.(map[string]any)
		if want := m["seasonNumber"].(float64) == 2; m["monitored"] != want {
			t.Errorf("season %v monitored=%v, want %v", m["seasonNumber"], m["monitored"], want)
		}
	}
}
