package app_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
)

// The music inbox's modes, as every automation: Off reads nothing, Ask me
// identifies and plans and files on the owner's word, Automatic files the
// sure albums by itself and leaves the rest in Needs you. Every mode keeps
// the manual path: file, pick a match, ignore, undo. In temp folders,
// against the fake MusicBrainz.

func waitInboxJob(t *testing.T, c *client, job map[string]any) map[string]any {
	t.Helper()
	id := jsonNum(job["id"].(float64))
	waitFor(t, "job "+id, 120*time.Second, func() bool {
		c.do("GET", "/api/v1/system/jobs/"+id, nil, &job)
		return job["status"] == "done" || job["status"] == "failed"
	})
	return job
}

func needsLines(t *testing.T, c *client) string {
	t.Helper()
	var o map[string]any
	expect(t, c.do("GET", "/api/v1/overview", nil, &o), http.StatusOK)
	return jsonText(o["needs"])
}

func TestMusicInboxModes(t *testing.T) {
	w := newInboxWorld(t)
	w.mb.Catalog = saltmarshTwice()
	setInboxMode(t, w.c, "off")
	w.drop(t, "Glass Weather", glassWeather())
	w.drop(t, "Brightwater", testfakes.AlbumSpec{Artist: "Brightwater", Album: "Brightwater", Year: 2026, Tracks: testfakes.BrightwaterTracks[:10]})
	w.drop(t, "Saltmarsh - Salt Songs", testfakes.AlbumSpec{Artist: "Saltmarsh", Album: "Salt Songs", Year: 2019, Tracks: testfakes.NightswimmerTracks[:4]})
	before := contents(t, w.inbox)

	// Off: a look reads nothing.
	job := lookInInbox(t, w.c)
	if job["message"] != "The music inbox is off (Files and naming)" || len(inboxItems(t, w.c)) != 0 {
		t.Fatalf("off: %v", job["message"])
	}

	// Ask me: identified and planned; nothing filed; the sure ones and the
	// unsure one need the owner.
	setInboxMode(t, w.c, "ask")
	lookInInbox(t, w.c)
	if now := contents(t, w.inbox); len(now) != len(before) {
		t.Fatal("Ask me filed something by itself")
	}
	if needs := needsLines(t, w.c); !strings.Contains(needs, "3 albums in the music inbox need you") {
		t.Errorf("Needs you: %s", needs)
	}
	// The owner files one, through the API.
	items := inboxItems(t, w.c)
	var job2 map[string]any
	expect(t, w.c.do("POST", fmt.Sprintf("/api/v1/music/inbox/%d/file", items["Glass Weather"].ID), map[string]any{}, &job2), http.StatusAccepted)
	if j := waitInboxJob(t, w.c, job2); j["status"] != "done" || !strings.HasPrefix(fmt.Sprint(j["message"]), "Filed The Northern Arc · Glass Weather") {
		t.Fatalf("filing through the API: %v", j)
	}
	// The owner picks a match for the unsure one.
	picked := storedGuesses(t, w, items["Saltmarsh - Salt Songs"].ID)[1]
	expect(t, w.c.do("POST", fmt.Sprintf("/api/v1/music/inbox/%d/file", items["Saltmarsh - Salt Songs"].ID),
		map[string]any{"groupMbid": picked.GroupMBID, "artistMbid": picked.ArtistMBID}, &job2), http.StatusAccepted)
	if j := waitInboxJob(t, w.c, job2); j["status"] != "done" {
		t.Fatalf("filing a picked match: %v", j)
	}
	if it := inboxItems(t, w.c)["Saltmarsh - Salt Songs"]; it.State != "filed" {
		t.Errorf("the picked one: %+v", it)
	}

	// Automatic: a new sure album is filed by the look itself; a partial
	// one too, unmonitored, so nothing downloads.
	setInboxMode(t, w.c, "automatic")
	w.drop(t, "Moth & Lantern", testfakes.AlbumSpec{Artist: "Moth & Lantern", Album: "Moth & Lantern", Year: 2026,
		Tracks: mothTracks(t, w)})
	job = lookInInbox(t, w.c)
	if msg := fmt.Sprint(job["message"]); !strings.Contains(msg, "2 filed") {
		t.Errorf("an automatic look says %q", msg)
	}
	items = inboxItems(t, w.c)
	for _, name := range []string{"Brightwater", "Moth & Lantern"} {
		if items[name].State != "filed" {
			t.Errorf("%s in Automatic: %+v", name, items[name])
		}
	}
	bw := inboxArtists(t, w.c)["Brightwater"]
	w.waitArtistReady(t, bw, 30*time.Second)
	if al := albumsByTitle(w.artist(t, bw))["Brightwater"]; al["monitored"] != false {
		t.Errorf("Automatic monitored a partial album: %v", al)
	}
	if needs := needsLines(t, w.c); strings.Contains(needs, "music inbox") {
		t.Errorf("nothing waits now, yet Needs you says: %s", needs)
	}

	// Undo, through the API; then ignore it, and bring it back.
	var undone map[string]any
	expect(t, w.c.do("POST", fmt.Sprintf("/api/v1/music/inbox/%d/undo", items["Moth & Lantern"].ID), nil, &undone), http.StatusOK)
	if s, _ := undone["summary"].(string); !strings.Contains(s, "back in the inbox") {
		t.Errorf("undo: %v", undone)
	}
	var ign inboxItem
	expect(t, w.c.do("POST", fmt.Sprintf("/api/v1/music/inbox/%d/ignore", items["Moth & Lantern"].ID), map[string]any{"ignore": true}, &ign), http.StatusOK)
	job = lookInInbox(t, w.c)
	if it := inboxItems(t, w.c)["Moth & Lantern"]; it.State != "ignored" {
		t.Errorf("an ignored album was filed or looked at: %+v (%v)", it, job["message"])
	}
	expect(t, w.c.do("POST", fmt.Sprintf("/api/v1/music/inbox/%d/undo", items["Glass Weather"].ID+999), nil, nil), http.StatusNotFound)
}

// mothTracks are Moth & Lantern's ten tracks, as the fake MusicBrainz has them.
func mothTracks(t *testing.T, w *inboxWorld) []testfakes.MBTrack {
	t.Helper()
	for _, a := range testfakes.MusicCatalog {
		if a.Name == "Moth & Lantern" {
			return a.Groups[0].Releases[0].Media[0].Tracks
		}
	}
	t.Fatal("no Moth & Lantern in the fake catalogue")
	return nil
}
