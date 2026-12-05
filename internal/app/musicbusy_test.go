package app_test

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/app"
	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
)

// TestBusyMusicBrainzIsTriedAgainTheSameDay is item 114: MusicBrainz
// answered "busy" to the 04:00 refresh every night, so the music library
// went a week without a refresh, and nothing said so. An artist it is too
// busy for is tried again an hour later, not the next night, and System
// health says when music metadata has fallen behind.
func TestBusyMusicBrainzIsTriedAgainTheSameDay(t *testing.T) {
	// One 503 is "busy" here; the real client tries five times.
	w := newMusicWorldWith(t, nil, func(o *app.Options) { o.MusicBrainzTries = 1 })
	ar := w.addArtist(t, testfakes.ArtistMBID(3), map[string]any{"search": false})
	id := ar["id"].(float64)
	w.waitArtistReady(t, id, 15*time.Second)
	db := w.h.app.DB.SQL
	refreshed := func() int64 {
		var at int64
		if err := db.QueryRow(`SELECT refreshed_at FROM artists WHERE id = ?`, int64(id)).Scan(&at); err != nil {
			t.Fatal(err)
		}
		return at
	}
	before := refreshed()

	// The nightly refresh meets a busy MusicBrainz.
	w.clock.Advance(7 * time.Hour) // past the metadata cache
	w.mb.FailNext(1)
	w.runJob(t, "refresh_metadata")
	if refreshed() != before {
		t.Fatal("the artist was refreshed although MusicBrainz was busy")
	}
	var args string
	var runAfter int64
	if err := db.QueryRow(`SELECT args_json, run_after FROM jobs WHERE kind = 'refresh_artist' AND status = 'queued'`).Scan(&args, &runAfter); err != nil {
		t.Fatalf("no refresh queued for later: %v", err)
	}
	if wait := time.UnixMilli(runAfter).Sub(w.clock.Now()); !strings.Contains(args, `"busyTry":1`) || wait < 59*time.Minute || wait > time.Hour {
		t.Fatalf("queued %s for %s later", args, wait)
	}

	// An hour later it goes through.
	w.clock.Advance(61 * time.Minute)
	waitFor(t, "the artist refreshed later the same day", 20*time.Second, func() bool { return refreshed() > before })

	// A week without a refresh is on System's health.
	if _, err := db.Exec(`UPDATE artists SET refreshed_at = ?, added_at = 1 WHERE id = ?`, w.clock.Now().Add(-8*24*time.Hour).UnixMilli(), int64(id)); err != nil {
		t.Fatal(err)
	}
	var checks []struct{ ID, Title, Detail, Tone, State string }
	expect(t, w.c.do("GET", "/api/v1/system/health", nil, &checks), http.StatusOK)
	found := false
	for _, c := range checks {
		if c.ID == "music-refresh" {
			found = c.Title == "Music metadata last refreshed 8 days ago" && c.Tone == "warn" && strings.HasPrefix(c.Detail, "1 of 1 artists")
			if !found {
				t.Fatalf("health = %+v", c)
			}
		}
	}
	if !found {
		t.Fatalf("no line for music metadata a week behind: %+v", checks)
	}
}
