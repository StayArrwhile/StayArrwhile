package app_test

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/downloads"
	dlclient "github.com/stayarrwhile/stayarrwhile/internal/downloads/client"
	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
)

// TestAKeepBetweenAPollsReadAndItsJudgmentStands: a poll reads its rows
// first, asks every client, then hands those rows to the size check. A
// "Keep downloading" that lands between the two was overwritten by the
// judgment of a new size, written from the row as the poll read it: the
// marker and the refusals kept with it were gone, and with Automatic on the
// download was removed with its data. The judgment is now written only over
// the release it judged. Modelled by handing AfterPoll the row as read
// before Keep, the client now reporting 60 GB.
func TestAKeepBetweenAPollsReadAndItsJudgmentStands(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w := newFilmWorld(t, []testfakes.Release{sizeLiar}, nil)
	setSizeMode(t, w, "ask")
	addSpaceSaverFilm(t, w)
	card := waitSizeCard(t, w)
	// The owner turns Automatic on while the card waits (as in the author's
	// TestNothingIsRemovedWhileItsCardWaits).
	var st map[string]any
	expect(t, w.c.do("GET", "/api/v1/autopilot/settings", nil, &st), http.StatusOK)
	st["size"] = map[string]any{"mode": "auto"}
	expect(t, w.c.do("PUT", "/api/v1/autopilot/settings", st, nil), http.StatusOK)

	// A poll reads its rows...
	stale, err := w.h.app.DB.Q.GetDownload(ctx, card.DownloadID)
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := w.h.app.DB.Q.GetDownloadClient(ctx, stale.ClientID)
	if err != nil {
		t.Fatal(err)
	}
	// ...the owner clicks Keep downloading...
	expect(t, w.c.do("POST", fmt.Sprintf("/api/v1/autopilot/cards/%d/resolve", card.ID), map[string]string{"action": "keep"}, nil), http.StatusAccepted)
	var rel string
	_ = w.h.app.DB.SQL.QueryRow(`SELECT release_json FROM downloads WHERE id = ?`, stale.ID).Scan(&rel)
	if !strings.Contains(rel, `"ownerChose":true`) {
		t.Fatalf("Keep didn't mark the release: %s", rel)
	}
	// ...and the same poll reaches the size check, the client now at 60 GB.
	w.h.app.Autopilot.AfterPoll(ctx, []downloads.Seen{{Client: cfg, Download: stale, Found: true,
		Item: dlclient.Item{ID: stale.DownloadID, Title: stale.Title, Size: 60_000_000_000, Left: 59_000_000_000, Progress: 0.01,
			SpeedBps: 1 << 20, Seeders: 12, State: dlclient.Downloading}}})

	_ = w.h.app.DB.SQL.QueryRow(`SELECT release_json FROM downloads WHERE id = ?`, stale.ID).Scan(&rel)
	var log sizeLog
	expect(t, w.c.do("GET", "/api/v1/autopilot/log?area=size", nil, &log), http.StatusOK)
	if !strings.Contains(rel, `"ownerChose":true`) {
		t.Errorf("kept by the owner, then judged from the row a poll read before: the marker is gone from the stored release (kept refusals too: %v)",
			strings.Contains(rel, "Kept by you"))
	}
	if removed := removedWithData(w.qbit); len(removed) != 0 {
		t.Errorf("kept by the owner, REMOVED WITH ITS DATA by Automatic: %v\n  size log: %+v", removed, log.Entries)
	}
}

// TestAHandGrabOfAQueuedReleaseMarksIt: the owner grabs by hand a release
// already in the queue (grabbed by itself a moment before). The grab is
// turned down as already downloading, and the download already queued is
// marked as the owner's choice, so the size check asks rather than removes.
func TestAHandGrabOfAQueuedReleaseMarksIt(t *testing.T) {
	t.Parallel()
	rel := testfakes.Release{Title: "Northlight.2024.1080p.BluRay.x264-GRP", Size: 8 << 30, Age: 48 * time.Hour, Seeders: 90, TMDbID: 812001}
	w := newFilmWorld(t, []testfakes.Release{rel}, nil)
	w.qbit.Stick(rel.Title, testfakes.Stuck{State: "metaDL"})
	var film map[string]any
	expect(t, w.c.do("POST", "/api/v1/films", map[string]any{"tmdbId": 812001, "profileId": w.profiles["HD Space Saver"], "monitored": true, "search": true}, &film), http.StatusCreated)
	id := jsonNum(film["id"].(float64))
	waitFor(t, "the grab", 15*time.Second, func() bool { return len(w.qbit.Added()) == 1 })
	var res map[string]any
	expect(t, w.c.do("GET", "/api/v1/films/"+id+"/releases", nil, &res), http.StatusOK)
	expect(t, w.c.do("POST", "/api/v1/films/"+id+"/releases/grab", map[string]any{"guid": w.torznab.URL + "/details/0"}, nil), http.StatusConflict)
	var stored string
	_ = w.h.app.DB.SQL.QueryRow("SELECT release_json FROM downloads WHERE title = ?", rel.Title).Scan(&stored)
	if !strings.Contains(stored, "\"ownerChose\":true") {
		t.Fatalf("the queued download isn't marked as chosen: %s", stored)
	}
}

// TestRemoveWorksWhenThePollChangedItsStatus: the size check pauses a
// download it asks about, and the next poll writes it from downloading to
// paused. A removal that read the row before that write failed its status
// check, and "Remove and search again" answered and did nothing. The row
// is read afresh now. The interleaving is made exact: the removal is handed
// the row as read before the poll's write.
func TestRemoveWorksWhenThePollChangedItsStatus(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w := newFilmWorld(t, []testfakes.Release{sizeLiar}, nil)
	setSizeMode(t, w, "ask")
	addSpaceSaverFilm(t, w)
	card := waitSizeCard(t, w)
	stale, err := w.h.app.DB.Q.GetDownload(ctx, card.DownloadID)
	if err != nil {
		t.Fatal(err)
	}
	other := map[string]string{"downloading": "paused", "paused": "downloading", "queued": "paused"}[stale.Status]
	if other == "" {
		t.Fatalf("status %q", stale.Status)
	}
	if _, err := w.h.app.DB.SQL.ExecContext(ctx, "UPDATE downloads SET status = ? WHERE id = ?", other, stale.ID); err != nil {
		t.Fatal(err)
	}
	done, err := w.h.app.Downloads.Refuse(ctx, stale, "Refused at its real size by you", true)
	if !done || err != nil || len(removedWithData(w.qbit)) != 1 {
		t.Fatalf("read as %s, now %s: refused %v, err %v, removed %v", stale.Status, other, done, err, removedWithData(w.qbit))
	}
}
