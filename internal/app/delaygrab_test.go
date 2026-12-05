package app_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
)

// TestADelayHeldBestIsntPassedOverForAWorseOne is item 182.1 (v0.4.4's
// release review, finding 1): the delay profile holds back only the best
// release, and D-1's grab-the-next (4e7a383) grabbed the first accepted
// one, so while the best was held a worse one was grabbed at once, no hold
// was written, and the upgrade cost a second download. Class: every place
// that picks a release from Evaluate's list (grabBest, for films, albums
// and RSS). With a 6-hour torrent delay, a WEB-DL from 10 minutes ago and
// an HDTV from 10 hours ago, both accepted (the Any profile): nothing is
// grabbed, and the WEB-DL is held.
func TestADelayHeldBestIsntPassedOverForAWorseOne(t *testing.T) {
	webdl := "Northlight.2024.1080p.WEB-DL.DDP5.1.H.264-NTb"
	w := newFilmWorld(t, []testfakes.Release{
		{Title: webdl, Size: 6 << 30, Age: 10 * time.Minute, Seeders: 80, TMDbID: 812001},
		{Title: "Northlight.2024.1080p.HDTV.x264-GRP", Size: 4 << 30, Age: 10 * time.Hour, Seeders: 40, TMDbID: 812001},
	}, nil)
	t.Parallel()
	var delays []map[string]any
	expect(t, w.c.do("GET", "/api/v1/delay-profiles", nil, &delays), http.StatusOK)
	d := delays[0]
	d["torrentDelayMin"], d["bypassIfHighestQuality"], d["bypassIfScoreAbove"] = 360, false, 0
	expect(t, w.c.do("PUT", "/api/v1/delay-profiles/"+jsonNum(d["id"].(float64)), d, nil), http.StatusOK)

	var film map[string]any
	expect(t, w.c.do("POST", "/api/v1/films", map[string]any{"tmdbId": 812001, "profileId": w.profiles["Any"], "monitored": true, "search": false}, &film), http.StatusCreated)
	id := jsonNum(film["id"].(float64))
	var job map[string]any
	expect(t, w.c.do("POST", "/api/v1/films/"+id+"/search", nil, &job), http.StatusAccepted)
	waitSearchDone(t, w, job["id"].(float64))

	var grabbed int
	_ = w.h.app.DB.SQL.QueryRow(`SELECT count(*) FROM downloads`).Scan(&grabbed)
	var held string
	_ = w.h.app.DB.SQL.QueryRow(`SELECT title FROM pending_releases WHERE item_kind = 'film' AND item_id = ?`, film["id"]).Scan(&held)
	if grabbed != 0 || held != webdl {
		t.Fatalf("with the best release held by the delay profile: %d grabbed, %q held; want nothing grabbed and %s held", grabbed, held, webdl)
	}
}
