package app_test

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
)

// scoreFormat adds a format matching release names by re, and gives it
// score in profile name, as a person does on the Formats and Profiles
// screens (or an upgrade does to existing profiles).
func scoreFormat(t *testing.T, w *filmWorld, profile, name, re string, score int) {
	t.Helper()
	var f map[string]any
	expect(t, w.c.do("POST", "/api/v1/custom-formats", map[string]any{
		"id": 0, "name": name, "includeCustomFormatWhenRenaming": false,
		"specifications": []map[string]any{{"name": name, "implementation": "ReleaseTitleSpecification",
			"negate": false, "required": false, "value": re}},
	}, &f), http.StatusCreated)
	var profiles []map[string]any
	expect(t, w.c.do("GET", "/api/v1/profiles", nil, &profiles), http.StatusOK)
	for _, p := range profiles {
		if p["name"] != profile {
			continue
		}
		scores, _ := p["formatScores"].(map[string]any)
		if scores == nil {
			scores = map[string]any{}
		}
		scores[fmt.Sprint(f["id"])] = score
		p["formatScores"] = scores
		expect(t, w.c.do("PUT", fmt.Sprintf("/api/v1/profiles/%v", p["id"]), p, nil), http.StatusOK)
		return
	}
	t.Fatalf("no profile %q", profile)
}

// TestAProfileEditedWhileDownloadingRemovesNothing is upgrade day: v0.4.5
// adds formats scored -10000 to existing profiles, and every download in
// the queue then has a size its client reports for the first time. A
// download the new format turns down is the profile's change, not the
// size's: the size check leaves it (the import judges it), where it was
// removed with its data, "8.6 GB, not the 8.6 GB the indexer showed".
func TestAProfileEditedWhileDownloadingRemovesNothing(t *testing.T) {
	t.Parallel()
	rel := testfakes.Release{Title: "Northlight.2024.1080p.BluRay.x264-GRP", Size: 8 << 30, Age: 48 * time.Hour, Seeders: 90, TMDbID: 812001}
	w := newFilmWorld(t, []testfakes.Release{rel}, nil)
	// Still fetching its metadata, the download has no size yet.
	w.qbit.Stick(rel.Title, testfakes.Stuck{State: "metaDL"})
	addSpaceSaverFilm(t, w)
	waitFor(t, "the grab", 15*time.Second, func() bool { return len(w.qbit.Added()) == 1 })
	scoreFormat(t, w, "HD Space Saver", "No GRP", `-GRP\b`, -10000)
	w.qbit.Unstick(rel.Title)
	st, blocked := downloadOutcome(t, w, rel.Title)
	if st == "failed" || len(removedWithData(w.qbit)) != 0 {
		t.Fatalf("a download in flight when the profile changed was %s (removed %v): %s", st, removedWithData(w.qbit), blocked)
	}
	var log sizeLog
	expect(t, w.c.do("GET", "/api/v1/autopilot/log?area=size", nil, &log), http.StatusOK)
	if len(log.Entries) != 0 {
		t.Fatalf("the size check acted on a profile's change: %+v", log.Entries)
	}
}

// TestAGrabByHandOverTheSizeFormatCoversThatSize: the owner grabs by hand a
// release HD Space Saver turns down for its size format at the 12 GB its
// page shows ("Size: over 10 GB", -10000). Its torrent holds 44.4 GB, 3.7
// times what they took: it went into the library, neither stopped while it
// downloaded nor held at the import.
func TestAGrabByHandOverTheSizeFormatCoversThatSize(t *testing.T) {
	t.Parallel()
	title := "Northlight.2024.1080p.BluRay.x264-HUGE"
	w := newFilmWorld(t, []testfakes.Release{{Title: title, Size: 12_000_000_000, Age: 72 * time.Hour, Seeders: 90, TMDbID: 812001,
		Files: []testfakes.TorrentFile{{Path: title + ".mkv", Size: 44_400_000_000}}}}, nil)
	var film map[string]any
	expect(t, w.c.do("POST", "/api/v1/films", map[string]any{"tmdbId": 812001, "profileId": w.profiles["HD Space Saver"], "monitored": true, "search": false}, &film), http.StatusCreated)
	id := jsonNum(film["id"].(float64))
	var res struct {
		Decisions []struct {
			Rejections []struct{ Code, Message string }
		}
	}
	expect(t, w.c.do("GET", "/api/v1/films/"+id+"/releases", nil, &res), http.StatusOK)
	if len(res.Decisions) != 1 || len(res.Decisions[0].Rejections) != 1 || res.Decisions[0].Rejections[0].Code != "cf_score_below_min" {
		t.Fatalf("decisions = %+v, want the release refused for its score at 12 GB", res.Decisions)
	}
	expect(t, w.c.do("POST", "/api/v1/films/"+id+"/releases/grab", map[string]any{"guid": w.torznab.URL + "/details/0"}, nil), http.StatusCreated)
	st, blocked := downloadOutcome(t, w, title)
	var size int64
	_ = w.h.app.DB.SQL.QueryRow(`SELECT size FROM downloads WHERE title = ?`, title).Scan(&size)
	if st == "imported" {
		t.Errorf("taken by hand at 12 GB, really %d bytes: the download was %s, want it stopped (failed) or held (blocked) %s", size, st, blocked)
	}
}

// TestAutomaticAsksAfterRemovingThreeOfATitle: when a site misreads every
// size (#184's case), each release of the title was grabbed, removed with
// its data, blocklisted and searched again in turn, eight in six seconds,
// with nobody asked. After three of one title in 30 days, Automatic pauses
// the next and asks, saying why.
func TestAutomaticAsksAfterRemovingThreeOfATitle(t *testing.T) {
	t.Parallel()
	var liars []testfakes.Release
	for i := 0; i < 8; i++ {
		title := fmt.Sprintf("Northlight.2024.1080p.BluRay.x264-LIE%02d", i)
		liars = append(liars, testfakes.Release{Title: title, Size: 8 << 30, Age: 48 * time.Hour, Seeders: 900 - i, TMDbID: 812001,
			Files: []testfakes.TorrentFile{{Path: title + ".mkv", Size: 44_400_000_000}}})
	}
	w := newFilmWorld(t, liars, nil)
	addSpaceSaverFilm(t, w)
	card := waitSizeCard(t, w)
	if n := len(removedWithData(w.qbit)); n != 3 {
		t.Fatalf("removed %d before asking, want 3", n)
	}
	if !slices.Equal(w.qbit.Paused(), []string{liars[3].Title}) || !strings.Contains(card.Detail, "3 releases of it were removed for their real size in 30 days") {
		t.Fatalf("paused %v, card %+v", w.qbit.Paused(), card)
	}
	if added := w.qbit.Added(); len(added) != 4 {
		t.Fatalf("grabbed %v, want 4 and no more", added)
	}
}

// TestAPrivateTorrentIsAskedAbout: with Stuck downloads' "Never for private
// trackers" on (the default), Automatic asks about a private torrent rather
// than removing it: a torrent removed there can cost the owner's ratio.
func TestAPrivateTorrentIsAskedAbout(t *testing.T) {
	t.Parallel()
	rel := sizeLiar
	rel.Private = true
	w := newFilmWorld(t, []testfakes.Release{rel}, nil)
	addSpaceSaverFilm(t, w)
	card := waitSizeCard(t, w)
	if len(removedWithData(w.qbit)) != 0 || !slices.Equal(w.qbit.Paused(), []string{rel.Title}) ||
		!strings.Contains(card.Detail, "a private tracker's torrent") {
		t.Fatalf("removed %v, paused %v, card %+v", removedWithData(w.qbit), w.qbit.Paused(), card)
	}
}

// vpnOn turns the VPN guard on, watching qBittorrent's interface wg0.
func vpnOn(t *testing.T, w *filmWorld) {
	t.Helper()
	w.qbit.SetInterfaces("wg0", map[string][]string{"wg0": {"10.64.0.2"}, "eth0": {"192.0.2.10"}})
	var ap map[string]any
	expect(t, w.c.do("GET", "/api/v1/autopilot/settings", nil, &ap), http.StatusOK)
	vpn := ap["vpn"].(map[string]any)
	vpn["mode"], vpn["clientInterface"] = "auto", true
	expect(t, w.c.do("PUT", "/api/v1/autopilot/settings", ap, nil), http.StatusOK)
}

// vpnUp says whether the VPN is up (true) or down, and has the guard look.
func vpnUp(t *testing.T, w *filmWorld, up bool) {
	t.Helper()
	ifaces := map[string][]string{"eth0": {"192.0.2.10"}}
	if up {
		ifaces["wg0"] = []string{"10.64.0.2"}
	}
	w.qbit.SetInterfaces("wg0", ifaces)
	var v struct{ Down bool }
	expect(t, w.c.do("POST", "/api/v1/autopilot/vpn", nil, &v), http.StatusOK)
	if v.Down == up {
		t.Fatalf("the guard sees the VPN down %v, want %v", v.Down, !up)
	}
}

// TestTheVPNGuardLeavesADownloadTheSizeCheckAsksAbout: a grab paused by the
// VPN guard, then asked about by the size check, was started again when
// the VPN came back, though its card said it was paused until the owner
// chose. And Keep downloading, chosen while the VPN is down, started it at
// once; it now waits for the VPN.
func TestTheVPNGuardLeavesADownloadTheSizeCheckAsksAbout(t *testing.T) {
	t.Parallel()
	w := newFilmWorld(t, []testfakes.Release{sizeLiar}, nil)
	setSizeMode(t, w, "ask")
	vpnOn(t, w)
	vpnUp(t, w, false)
	addSpaceSaverFilm(t, w) // grabbed while the VPN is down: paused by the guard at once
	card := waitSizeCard(t, w)
	vpnUp(t, w, true)
	if !slices.Equal(w.qbit.Paused(), []string{sizeLiar.Title}) {
		t.Fatalf("the VPN is back and the card waits: paused %v, want the download still paused", w.qbit.Paused())
	}
	vpnUp(t, w, false)
	expect(t, w.c.do("POST", fmt.Sprintf("/api/v1/autopilot/cards/%d/resolve", card.ID), map[string]string{"action": "keep"}, nil), http.StatusAccepted)
	if !slices.Equal(w.qbit.Paused(), []string{sizeLiar.Title}) {
		t.Fatalf("kept while the VPN is down: paused %v, want it still paused", w.qbit.Paused())
	}
	vpnUp(t, w, true)
	if len(w.qbit.Paused()) != 0 {
		t.Fatalf("kept, and the VPN is back: still paused %v", w.qbit.Paused())
	}
}
