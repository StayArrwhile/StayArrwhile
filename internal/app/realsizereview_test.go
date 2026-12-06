package app_test

import (
	"context"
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
// downloaded nor held at the import. Now it is stopped and asked about (a
// release taken over a refusal is never removed by itself).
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
	card := waitSizeCard(t, w)
	if len(removedWithData(w.qbit)) != 0 || !slices.Equal(w.qbit.Paused(), []string{title}) || !strings.Contains(card.Title, "44.4 GB, not the 12.0 GB") {
		t.Errorf("taken by hand at 12 GB, really 44.4 GB: removed %v, paused %v, card %+v", removedWithData(w.qbit), w.qbit.Paused(), card)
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

// TestUpgradeDayWithASizeSevenPercentOverRemovesNothing: upgrade day, as
// TestAProfileEditedWhileDownloadingRemovesNothing has it, with the client's
// size 7.5% over the page's (8.0 GiB shown, 8.6 GiB real). The profile's
// edit refuses the release at either size alike; Automatic removed the
// download with its data and blocklisted it, naming the size.
func TestUpgradeDayWithASizeSevenPercentOverRemovesNothing(t *testing.T) {
	t.Parallel()
	const title = "Northlight.2024.1080p.BluRay.x264-GRP"
	rel := testfakes.Release{Title: title, Size: 8 << 30, Age: 48 * time.Hour, Seeders: 90, TMDbID: 812001,
		Files: []testfakes.TorrentFile{{Path: title + ".mkv", Size: 9_234_000_000}}}
	w := newFilmWorld(t, []testfakes.Release{rel}, nil)
	w.qbit.Stick(rel.Title, testfakes.Stuck{State: "metaDL"})
	addSpaceSaverFilm(t, w)
	waitFor(t, "the grab", 15*time.Second, func() bool { return len(w.qbit.Added()) == 1 })
	scoreFormat(t, w, "HD Space Saver", "No GRP", `-GRP\b`, -10000)
	w.qbit.Unstick(rel.Title)
	st, blocked := downloadOutcome(t, w, rel.Title)
	var log sizeLog
	expect(t, w.c.do("GET", "/api/v1/autopilot/log?area=size", nil, &log), http.StatusOK)
	var bl []map[string]any
	expect(t, w.c.do("GET", "/api/v1/blocklist", nil, &bl), http.StatusOK)
	if st == "failed" || len(removedWithData(w.qbit)) != 0 || len(log.Entries) != 0 {
		t.Errorf("a download in flight when the profile changed, its size 7.5%% over the page's: %s, removed with data %v, blocklist %v, size log %+v (%s)",
			st, removedWithData(w.qbit), bl, log.Entries, blocked)
	}
}

// TestACardStaysForASizeThatStillDoesntFit: Ask me, the 44.4 GB download
// is paused and asked about. The owner deselects an extra in qBittorrent:
// it now reports 43 GB, which HD Space Saver refuses just the same. The card
// says it is paused until the owner chooses: it stays, and the download
// stays paused (it was closed and the download started).
func TestACardStaysForASizeThatStillDoesntFit(t *testing.T) {
	t.Parallel()
	w := newFilmWorld(t, []testfakes.Release{sizeLiar}, nil)
	setSizeMode(t, w, "ask")
	addSpaceSaverFilm(t, w)
	waitSizeCard(t, w)
	if !slices.Equal(w.qbit.Paused(), []string{sizeLiar.Title}) {
		t.Fatalf("paused %v", w.qbit.Paused())
	}
	w.qbit.SetSize(sizeLiar.Title, 43_000_000_000)
	calls := w.qbit.InfoCalls()
	waitFor(t, "three more polls", 15*time.Second, func() bool { return w.qbit.InfoCalls() >= calls+3 })
	var cs sizeCards
	expect(t, w.c.do("GET", "/api/v1/autopilot/cards", nil, &cs), http.StatusOK)
	var log sizeLog
	expect(t, w.c.do("GET", "/api/v1/autopilot/log?area=size", nil, &log), http.StatusOK)
	if len(cs.Cards) != 1 || !slices.Equal(w.qbit.Paused(), []string{sizeLiar.Title}) {
		t.Errorf("43 GB, still refused by the profile, nobody chose: cards %+v, paused %v, size log %+v", cs.Cards, w.qbit.Paused(), log.Entries)
	}
}

// TestACardIsClosedForASizeThatFits: a card whose download fits at a later
// size is closed, and the download started again.
func TestACardIsClosedForASizeThatFits(t *testing.T) {
	t.Parallel()
	w := newFilmWorld(t, []testfakes.Release{sizeLiar}, nil)
	setSizeMode(t, w, "ask")
	addSpaceSaverFilm(t, w)
	waitSizeCard(t, w)
	w.qbit.SetSize(sizeLiar.Title, 9_000_000_000)
	// The log line is written last (after the card closes and the download
	// starts): wait for it.
	var log sizeLog
	waitFor(t, "the card closed, the download started and the log line", 15*time.Second, func() bool {
		w.c.do("GET", "/api/v1/autopilot/log?area=size", nil, &log)
		return len(log.Entries) == 2
	})
	var cs sizeCards
	expect(t, w.c.do("GET", "/api/v1/autopilot/cards", nil, &cs), http.StatusOK)
	if log.Entries[0].Action != "recovered" || len(cs.Cards) != 0 || len(w.qbit.Paused()) != 0 {
		t.Errorf("size log %+v, cards %+v, paused %v", log.Entries, cs.Cards, w.qbit.Paused())
	}
}

// TestADownloadGrabbedBeforeTheCheckIsAskedAbout: a download grabbed before
// the size check first ran (the queue on upgrade day) is asked about, never
// removed by Automatic: its grab knew nothing of the check.
func TestADownloadGrabbedBeforeTheCheckIsAskedAbout(t *testing.T) {
	t.Parallel()
	w := newFilmWorld(t, []testfakes.Release{sizeLiar}, nil)
	// As if the check started after this grab.
	type since struct {
		At int64 `json:"at"`
	}
	if err := w.h.app.Settings.SaveJSON(context.Background(), "autopilot.size_since", since{At: time.Now().Add(time.Hour).UnixMilli()}); err != nil {
		t.Fatal(err)
	}
	addSpaceSaverFilm(t, w)
	card := waitSizeCard(t, w)
	if len(removedWithData(w.qbit)) != 0 || !slices.Equal(w.qbit.Paused(), []string{sizeLiar.Title}) ||
		!strings.Contains(card.Detail, "grabbed before sizes were checked") {
		t.Fatalf("removed %v, paused %v, card %+v", removedWithData(w.qbit), w.qbit.Paused(), card)
	}
}

// TestAKeptPackWithUnevenEpisodesIsImported: Keep downloading on a season
// pack whose episodes aren't one size (a double-length opener) imports
// every episode: the pack is what the owner kept, and its files are judged
// by the pack's size all told. Held each to an even share, the opener was
// held, and the owner asked again.
func TestAKeptPackWithUnevenEpisodesIsImported(t *testing.T) {
	t.Parallel()
	files := episodeFiles(1, 6, 10<<30)
	files[0].Size = 15 << 30
	w := newSeriesWorld(t, []testfakes.Release{{Title: "Undertow.S01.1080p.BluRay.x264-BIGLIE", Size: 12 << 30, Age: 200 * time.Hour,
		Seeders: 50, TVDbID: 401001, Files: files}})
	setSizeMode(t, w.filmWorld, "ask")
	sr := w.addSeries(t, map[string]any{"tmdbId": 91001, "monitor": "all", "profileId": w.profiles["Any"]})
	w.runJob(t, "missing_search")
	card := waitSizeCard(t, w.filmWorld)
	expect(t, w.c.do("POST", fmt.Sprintf("/api/v1/autopilot/cards/%d/resolve", card.ID), map[string]string{"action": "keep"}, nil), http.StatusAccepted)
	waitFor(t, "every episode imported", 30*time.Second, func() bool {
		eps := w.episodes(t, sr["id"].(float64))
		for n := 1; n <= 6; n++ {
			if eps[fmt.Sprintf("S01E%02d", n)]["state"] != "ondisk" {
				return false
			}
		}
		return true
	})
}

// qualityByHand: Automatic (the default). The owner grabs by hand a 2160p
// release HD Space Saver refuses for its quality alone. Its page shows
// 8.0 GiB; the torrent holds real bytes. The refusal has nothing to do with
// size, and the import guard takes such a file as chosen.
func qualityByHand(t *testing.T, real int64) (status, blocked string, removed []string, log sizeLog) {
	t.Helper()
	const title = "Northlight.2024.2160p.WEB-DL.x265-GRP"
	w := newFilmWorld(t, []testfakes.Release{{Title: title, Size: 8 << 30, Age: 72 * time.Hour, Seeders: 90, TMDbID: 812001,
		Files: []testfakes.TorrentFile{{Path: title + ".mkv", Size: real}}}}, nil)
	var film map[string]any
	expect(t, w.c.do("POST", "/api/v1/films", map[string]any{"tmdbId": 812001, "profileId": w.profiles["HD Space Saver"], "monitored": true, "search": false}, &film), http.StatusCreated)
	id := jsonNum(film["id"].(float64))
	var res struct {
		Decisions []struct {
			Rejections []struct{ Code, Message string }
		}
	}
	expect(t, w.c.do("GET", "/api/v1/films/"+id+"/releases", nil, &res), http.StatusOK)
	if len(res.Decisions) != 1 || len(res.Decisions[0].Rejections) != 1 || res.Decisions[0].Rejections[0].Code != "quality_not_allowed" {
		t.Fatalf("decisions = %+v, want the release refused for its quality alone", res.Decisions)
	}
	expect(t, w.c.do("POST", "/api/v1/films/"+id+"/releases/grab", map[string]any{"guid": w.torznab.URL + "/details/0"}, nil), http.StatusCreated)
	status, blocked = downloadOutcome(t, w, title)
	expect(t, w.c.do("GET", "/api/v1/autopilot/log?area=size", nil, &log), http.StatusOK)
	return status, blocked, removedWithData(w.qbit), log
}

// TestAQualityTakenByHandAtThePagesSize goes in as chosen.
func TestAQualityTakenByHandAtThePagesSize(t *testing.T) {
	t.Parallel()
	st, blocked, removed, log := qualityByHand(t, 8<<30+3<<20)
	if st != "imported" || len(removed) != 0 {
		t.Errorf("control (a size 0.04%% over the page's): %s, removed %v, log %+v (%s)", st, removed, log.Entries, blocked)
	}
}

// TestAQualityTakenByHandSevenPercentOver: 7.5% over the page's size, it
// was removed with its data, as a refusal taken at a smaller size; no size
// makes a quality refusal more or less.
func TestAQualityTakenByHandSevenPercentOver(t *testing.T) {
	t.Parallel()
	st, blocked, removed, log := qualityByHand(t, 9_234_000_000)
	if st != "imported" || len(removed) != 0 {
		t.Errorf("taken by hand over its quality, the size 7.5%% over the page's: %s, removed with data %v, size log %+v (%s)", st, removed, log.Entries, blocked)
	}
}

// TestAFormatRefusalTakenByHandIsAskedAbout: the owner grabs by hand a
// release refused for a "-100 for x264" format; it is 7.5% over the page's
// size, more than they took. A release the owner took over a refusal is
// never removed by itself: Automatic asks.
func TestAFormatRefusalTakenByHandIsAskedAbout(t *testing.T) {
	t.Parallel()
	const title = "Northlight.2024.1080p.BluRay.x264-GRP"
	w := newFilmWorld(t, []testfakes.Release{{Title: title, Size: 8 << 30, Age: 72 * time.Hour, Seeders: 90, TMDbID: 812001,
		Files: []testfakes.TorrentFile{{Path: title + ".mkv", Size: 9_234_000_000}}}}, nil)
	scoreFormat(t, w, "HD Space Saver", "No x264", `\bx264\b`, -100)
	var film map[string]any
	expect(t, w.c.do("POST", "/api/v1/films", map[string]any{"tmdbId": 812001, "profileId": w.profiles["HD Space Saver"], "monitored": true, "search": false}, &film), http.StatusCreated)
	grab(t, w, jsonNum(film["id"].(float64)), 0)
	card := waitSizeCard(t, w)
	if len(removedWithData(w.qbit)) != 0 || !strings.Contains(card.Detail, "You chose it yourself") {
		t.Fatalf("removed %v, card %+v", removedWithData(w.qbit), card)
	}
}

// TestASizeTakenByHandDeselectedThenSelectedAgainIsAskedAbout: taken by hand
// at 50 GiB over the size limit (the page honest), a file deselected in the
// client (45 GiB) and selected again (50 GiB, what was taken): the size
// taken had ratcheted down to 45 GiB, and the download was removed. A
// release taken by hand is asked about instead.
func TestASizeTakenByHandDeselectedThenSelectedAgainIsAskedAbout(t *testing.T) {
	t.Parallel()
	const title = "Northlight.2024.1080p.BluRay.x264-GRP"
	w := newFilmWorld(t, []testfakes.Release{{Title: title, Size: 50 << 30, Age: 72 * time.Hour, Seeders: 90, TMDbID: 812001,
		Files: []testfakes.TorrentFile{{Path: title + ".mkv", Size: 50 << 30}}}}, nil)
	w.qbit.Stick(title, testfakes.Stuck{State: "downloading", Seeds: 12, Speed: 1 << 20})
	var film map[string]any
	expect(t, w.c.do("POST", "/api/v1/films", map[string]any{"tmdbId": 812001, "profileId": w.profiles["HD Space Saver"], "monitored": true, "search": false}, &film), http.StatusCreated)
	grab(t, w, jsonNum(film["id"].(float64)), 0)
	waitFor(t, "the grab", 15*time.Second, func() bool { return len(w.qbit.Added()) == 1 })
	w.qbit.SetSize(title, 45<<30)
	calls := w.qbit.InfoCalls()
	waitFor(t, "three more polls", 15*time.Second, func() bool { return w.qbit.InfoCalls() >= calls+3 })
	w.qbit.SetSize(title, 50<<30)
	card := waitSizeCard(t, w)
	if len(removedWithData(w.qbit)) != 0 || !strings.Contains(card.Detail, "You chose it yourself") {
		t.Fatalf("removed %v, card %+v", removedWithData(w.qbit), card)
	}
}

// TestADownloadAtOrUnderTheWatermarkIsAskedAbout: a download whose id is at
// or under the newest when the size check first ran was grabbed before it,
// whatever the clock says.
func TestADownloadAtOrUnderTheWatermarkIsAskedAbout(t *testing.T) {
	t.Parallel()
	w := newFilmWorld(t, []testfakes.Release{sizeLiar}, nil)
	type since struct {
		At    int64 `json:"at"`
		MaxID int64 `json:"maxId"`
	}
	if err := w.h.app.Settings.SaveJSON(context.Background(), "autopilot.size_since", since{At: 1, MaxID: 1000}); err != nil {
		t.Fatal(err)
	}
	addSpaceSaverFilm(t, w)
	card := waitSizeCard(t, w)
	if len(removedWithData(w.qbit)) != 0 || !strings.Contains(card.Detail, "grabbed before sizes were checked") {
		t.Fatalf("removed %v, card %+v", removedWithData(w.qbit), card)
	}
}

const chosenTitle = "Northlight.2024.1080p.BluRay.x264-GRP"

// chosenWorld: the owner grabs by hand a 50 GiB release HD Space Saver
// refuses for its size (the page honest). It stays downloading; step sets
// the size its client reports and waits for it to be judged.
func chosenWorld(t *testing.T) (*filmWorld, func(size int64)) {
	t.Helper()
	w := newFilmWorld(t, []testfakes.Release{{Title: chosenTitle, Size: 50 << 30, Age: 72 * time.Hour, Seeders: 90, TMDbID: 812001,
		Files: []testfakes.TorrentFile{{Path: chosenTitle + ".mkv", Size: 50 << 30}}}}, nil)
	w.qbit.Stick(chosenTitle, testfakes.Stuck{State: "downloading", Seeds: 12, Speed: 1 << 20})
	var film map[string]any
	expect(t, w.c.do("POST", "/api/v1/films", map[string]any{"tmdbId": 812001, "profileId": w.profiles["HD Space Saver"], "monitored": true, "search": false}, &film), http.StatusCreated)
	grab(t, w, jsonNum(film["id"].(float64)), 0)
	waitFor(t, "the grab", 15*time.Second, func() bool { return len(w.qbit.Added()) == 1 })
	step := func(size int64) {
		t.Helper()
		w.qbit.SetSize(chosenTitle, size)
		calls := w.qbit.InfoCalls()
		// Judged: three more polls, or removed (then nothing is left to poll).
		waitFor(t, "three more polls, or the removal", 15*time.Second, func() bool {
			return w.qbit.InfoCalls() >= calls+3 || len(removedWithData(w.qbit)) != 0
		})
	}
	return w, step
}

// notRemoved checks a download the owner chose is still there, still marked
// as chosen, and asked about.
func notRemoved(t *testing.T, w *filmWorld, what string) {
	t.Helper()
	var log sizeLog
	expect(t, w.c.do("GET", "/api/v1/autopilot/log?area=size", nil, &log), http.StatusOK)
	var rel string
	_ = w.h.app.DB.SQL.QueryRow(`SELECT release_json FROM downloads WHERE title = ?`, chosenTitle).Scan(&rel)
	if removed := removedWithData(w.qbit); len(removed) != 0 {
		t.Fatalf("%s: taken by hand over a refusal, removed with its data by Automatic: %v\n  size log: %+v", what, removed, log.Entries)
	}
	if !strings.Contains(rel, `"ownerChose":true`) {
		t.Fatalf("%s: the stored release lost the owner's choice: %s", what, rel)
	}
	var cs sizeCards
	expect(t, w.c.do("GET", "/api/v1/autopilot/cards", nil, &cs), http.StatusOK)
	if len(cs.Cards) != 1 {
		t.Fatalf("%s: cards %+v, want the one asking", what, cs.Cards)
	}
}

// TestTakenByHandDeselectedAndSelectedAgainTwice: 50 -> 45 -> 50 (asked),
// then the same once more while the card waits. The refusals the owner
// took were dropped at the first judgement, and the release then counted as
// grabbed by StayArrwhile: removed with its data.
func TestTakenByHandDeselectedAndSelectedAgainTwice(t *testing.T) {
	t.Parallel()
	w, step := chosenWorld(t)
	step(45 << 30)
	w.qbit.SetSize(chosenTitle, 50<<30)
	card := waitSizeCard(t, w)
	if len(removedWithData(w.qbit)) != 0 || !strings.Contains(card.Detail, "You chose it yourself") {
		t.Fatalf("first time round: removed %v, card %+v", removedWithData(w.qbit), card)
	}
	step(45 << 30)
	step(50 << 30)
	notRemoved(t, w, "50 -> 45 -> 50 (asked) -> 45 -> 50")
}

// TestTakenByHandGrowsTwice: two sizes each more than 5% over the one
// before, 50 (taken) -> 55 (asked) -> 60: removed with its data.
func TestTakenByHandGrowsTwice(t *testing.T) {
	t.Parallel()
	w, step := chosenWorld(t)
	w.qbit.SetSize(chosenTitle, 55<<30)
	card := waitSizeCard(t, w)
	if len(removedWithData(w.qbit)) != 0 || !strings.Contains(card.Detail, "You chose it yourself") {
		t.Fatalf("first size: removed %v, card %+v", removedWithData(w.qbit), card)
	}
	step(60 << 30)
	notRemoved(t, w, "50 -> 55 (asked) -> 60")
}

// TestKeptThenGrowsThenDeselectedAndSelectedAgain: "Keep downloading" at
// 55, then 60 (asked again), then a file deselected and selected again:
// removed with its data.
func TestKeptThenGrowsThenDeselectedAndSelectedAgain(t *testing.T) {
	t.Parallel()
	w, step := chosenWorld(t)
	w.qbit.SetSize(chosenTitle, 55<<30)
	card := waitSizeCard(t, w)
	expect(t, w.c.do("POST", fmt.Sprintf("/api/v1/autopilot/cards/%d/resolve", card.ID), map[string]string{"action": "keep"}, nil), http.StatusAccepted)
	w.qbit.SetSize(chosenTitle, 60<<30)
	card = waitSizeCard(t, w)
	if len(removedWithData(w.qbit)) != 0 || !strings.Contains(card.Detail, "You chose it yourself") {
		t.Fatalf("kept at 55, now 60: removed %v, card %+v", removedWithData(w.qbit), card)
	}
	step(55 << 30)
	step(60 << 30)
	notRemoved(t, w, "kept at 55 -> 60 (asked) -> 55 -> 60")
}

// TestAPlainGrabByHandIsAskedAbout: a release the owner grabbed by hand
// with no refusal at all, whose real size its profile refuses (7.5% over the
// page's, across "over 10 GB"), is asked about, not removed: Automatic
// removes only what StayArrwhile grabbed by itself.
func TestAPlainGrabByHandIsAskedAbout(t *testing.T) {
	t.Parallel()
	const title = "Northlight.2024.1080p.BluRay.x264-GRP"
	w := newFilmWorld(t, []testfakes.Release{{Title: title, Size: 9_600_000_000, Age: 72 * time.Hour, Seeders: 90, TMDbID: 812001,
		Files: []testfakes.TorrentFile{{Path: title + ".mkv", Size: 11_600_000_000}}}}, nil)
	var film map[string]any
	expect(t, w.c.do("POST", "/api/v1/films", map[string]any{"tmdbId": 812001, "profileId": w.profiles["HD Space Saver"], "monitored": true, "search": false}, &film), http.StatusCreated)
	id := jsonNum(film["id"].(float64))
	var res struct {
		Decisions []struct{ Rejections []struct{ Code string } }
	}
	expect(t, w.c.do("GET", "/api/v1/films/"+id+"/releases", nil, &res), http.StatusOK)
	if len(res.Decisions) != 1 || len(res.Decisions[0].Rejections) != 0 {
		t.Fatalf("decisions = %+v, want the release taken as it is", res.Decisions)
	}
	expect(t, w.c.do("POST", "/api/v1/films/"+id+"/releases/grab", map[string]any{"guid": w.torznab.URL + "/details/0"}, nil), http.StatusCreated)
	card := waitSizeCard(t, w)
	if len(removedWithData(w.qbit)) != 0 || !strings.Contains(card.Detail, "You chose it yourself") {
		t.Fatalf("removed %v, card %+v", removedWithData(w.qbit), card)
	}
}

// TestNothingIsRemovedWhileItsCardWaits: a card asks about a download (Ask
// me); the owner then switches to Automatic, and the download reports a
// bigger size still. It isn't removed while the card waits for them.
func TestNothingIsRemovedWhileItsCardWaits(t *testing.T) {
	t.Parallel()
	w := newFilmWorld(t, []testfakes.Release{sizeLiar}, nil)
	setSizeMode(t, w, "ask")
	addSpaceSaverFilm(t, w)
	waitSizeCard(t, w)
	var st map[string]any
	expect(t, w.c.do("GET", "/api/v1/autopilot/settings", nil, &st), http.StatusOK)
	st["size"] = map[string]any{"mode": "auto"}
	expect(t, w.c.do("PUT", "/api/v1/autopilot/settings", st, nil), http.StatusOK)
	w.qbit.SetSize(sizeLiar.Title, 60_000_000_000)
	calls := w.qbit.InfoCalls()
	waitFor(t, "three more polls", 15*time.Second, func() bool { return w.qbit.InfoCalls() >= calls+3 })
	var cs sizeCards
	expect(t, w.c.do("GET", "/api/v1/autopilot/cards", nil, &cs), http.StatusOK)
	if len(removedWithData(w.qbit)) != 0 || len(cs.Cards) != 1 || !strings.Contains(cs.Cards[0].Title, "60.0 GB") {
		t.Fatalf("removed %v, cards %+v", removedWithData(w.qbit), cs.Cards)
	}
}
