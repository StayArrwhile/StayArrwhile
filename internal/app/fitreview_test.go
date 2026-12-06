package app_test

// The import guard through the API, against what a sign-off review found it
// got wrong: each test failed before its fix.

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/app"
	"github.com/stayarrwhile/stayarrwhile/internal/mediainfo"
	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
)

// "Import anyway" is one switch for every card. Pressed on a card about
// something else (here: "can't tell which film this is"), it skipped the fit
// hold too, and the 12 GiB file under an 8 GiB release went in kept, though
// the person was never shown that it doesn't fit. Now the doesn't-fit card
// comes next.
func TestImportAnywayOnAnotherCardStillShowsThatTheFileDoesntFit(t *testing.T) {
	title := "Northlight.1080p.WEB-DL.DDP5.1.H.264-GRP" // no year in the name
	w := newFilmWorld(t, []testfakes.Release{{Title: title, Size: 8 << 30, Age: 48 * time.Hour, Seeders: 40,
		Files: []testfakes.TorrentFile{{Path: title + ".mkv", Size: 12 << 30}}}}, nil)
	// The size check would stop it while it downloads (realsize_test.go);
	// here the import guard is what is tested.
	setSizeMode(t, w, "off")
	var film map[string]any
	expect(t, w.c.do("POST", "/api/v1/films", map[string]any{"tmdbId": 812001, "profileId": w.profiles["HD Space Saver"], "monitored": true, "search": false}, &film), http.StatusCreated)
	id := int64(film["id"].(float64))
	northlight := fmt.Sprint(id)

	// Grabbed while TMDB knew one Northlight, as in yearless_test.go.
	w.qbit.Stick(title, testfakes.Stuck{State: "downloading", Seeds: 12, Speed: 1 << 20})
	var found struct {
		Decisions []struct {
			Candidate  struct{ Title, GUID string }
			Rejections []struct{ Code, Message string }
		}
	}
	expect(t, w.c.do("GET", "/api/v1/films/"+northlight+"/releases", nil, &found), http.StatusOK)
	if len(found.Decisions) != 1 || len(found.Decisions[0].Rejections) != 0 {
		t.Skipf("setup: wanted the release accepted at the grab: %+v", found.Decisions)
	}
	expect(t, w.c.do("POST", "/api/v1/films/"+northlight+"/releases/grab", map[string]any{"guid": found.Decisions[0].Candidate.GUID}, nil), http.StatusCreated)
	w.tmdb.AddFilm(testfakes.Film{ID: 401987, IMDb: "tt4019870", Title: "Northlight", Year: 1987, Runtime: 95, Language: "en",
		Overview: "A trawler's crew and a lighthouse that shouldn't be lit.", Digital: "1988-02-01", Status: "Released"})
	if _, err := w.h.app.DB.SQL.Exec(`DELETE FROM metadata_cache WHERE key LIKE 'tmdb:/search/movie%'`); err != nil {
		t.Fatal(err)
	}
	w.qbit.Unstick(title)

	var dl int64
	var status, blocked string
	waitFor(t, "the import to wait in Needs you", 30*time.Second, func() bool {
		_ = w.h.app.DB.SQL.QueryRow(`SELECT id, status, blocked_json FROM downloads WHERE title = ?`, title).Scan(&dl, &status, &blocked)
		return status == "blocked" || status == "imported"
	})
	if status != "blocked" || !strings.Contains(blocked, `"name_mismatch"`) {
		t.Skipf("setup: wanted the can't-tell-which-film card first, got %s: %s", status, blocked)
	}
	if strings.Contains(blocked, "doesn't fit") || strings.Contains(blocked, "Size: over 10 GB") {
		t.Skipf("setup: the first card already says it doesn't fit: %s", blocked)
	}

	expect(t, w.c.do("POST", fmt.Sprintf("/api/v1/queue/%d/resolve", dl), map[string]string{"action": "import_anyway"}, nil), http.StatusAccepted)
	waitFor(t, "the forced import to be decided", 30*time.Second, func() bool {
		_ = w.h.app.DB.SQL.QueryRow(`SELECT status, blocked_json FROM downloads WHERE id = ?`, dl).Scan(&status, &blocked)
		return status == "imported" || (status == "blocked" && !strings.Contains(blocked, `"code":"name_mismatch"`))
	})
	if status == "imported" {
		_, fit := fileFitOf(t, w, id)
		t.Fatalf("Import anyway on the which-film card put the file in without showing that it doesn't fit; its fit now: %v", fit)
	}
	if !strings.Contains(blocked, `"code":"doesnt_fit"`) {
		t.Fatalf("after Import anyway: %s %s", status, blocked)
	}
	// Import anyway on the doesn't-fit card itself lets it in, kept as it is
	// (and the which-film question stays answered).
	expect(t, w.c.do("POST", fmt.Sprintf("/api/v1/queue/%d/resolve", dl), map[string]string{"action": "import_anyway"}, nil), http.StatusAccepted)
	waitFor(t, "the second Import anyway to be decided", 30*time.Second, func() bool {
		_ = w.h.app.DB.SQL.QueryRow(`SELECT status, blocked_json FROM downloads WHERE id = ?`, dl).Scan(&status, &blocked)
		return status == "imported" || (status == "blocked" && !strings.Contains(blocked, `"code":"doesnt_fit"`))
	})
	if status != "imported" {
		t.Fatalf("Import anyway on the doesn't-fit card: %s %s", status, blocked)
	}
	if _, fit := fileFitOf(t, w, id); fit == nil || fit["kept"] != true {
		t.Fatalf("the file let in from its card isn't kept: %v", fit)
	}
}

// The import guard read the file's languages from the FILE's name only,
// over the release name's. A German release whose file doesn't repeat
// "GERMAN" was accepted by the grab and then held at import by the owner's
// "Not German" format, as English.
func TestTheImportGuardJudgesTheReleasesLanguage(t *testing.T) {
	title := "Northlight.2024.GERMAN.1080p.BluRay.x264-GRP"
	w := newFilmWorld(t, []testfakes.Release{{Title: title, Size: 8 << 30, Age: 72 * time.Hour, Seeders: 90, TMDbID: 812001,
		Files: []testfakes.TorrentFile{{Path: "Northlight.2024.1080p.BluRay.x264-GRP.mkv", Size: 8 << 30}}}}, nil)
	var made map[string]any
	expect(t, w.c.do("POST", "/api/v1/custom-formats", map[string]any{
		"id": 0, "name": "Language: Not German", "includeCustomFormatWhenRenaming": false,
		"specifications": []map[string]any{{"name": "Not German", "implementation": "LanguageSpecification",
			"negate": true, "required": true, "value": "4"}},
	}, &made), http.StatusCreated)
	var p map[string]any
	expect(t, w.c.do("GET", fmt.Sprintf("/api/v1/profiles/%d", w.profiles["HD-1080p"]), nil, &p), http.StatusOK)
	p["formatScores"] = map[string]any{fmt.Sprint(made["id"]): -10000}
	p["language"] = "any"
	expect(t, w.c.do("PUT", fmt.Sprintf("/api/v1/profiles/%d", w.profiles["HD-1080p"]), p, nil), http.StatusOK)

	var film map[string]any
	expect(t, w.c.do("POST", "/api/v1/films", map[string]any{"tmdbId": 812001, "profileId": w.profiles["HD-1080p"], "monitored": true, "search": true}, &film), http.StatusCreated)
	var status, blocked string
	var score int64
	waitFor(t, "the German release grabbed and its import decided", 30*time.Second, func() bool {
		_ = w.h.app.DB.SQL.QueryRow(`SELECT status, blocked_json, cf_score FROM downloads WHERE title = ?`, title).Scan(&status, &blocked, &score)
		return status == "blocked" || status == "imported"
	})
	if status != "imported" {
		t.Fatalf("the grab took the German release (score %d), and its import is held: %s", score, blocked)
	}
	var langs string
	if err := w.h.app.DB.SQL.QueryRow(`SELECT languages_json FROM media_files WHERE kind = 'film'`).Scan(&langs); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(langs, "german") {
		t.Errorf("the file is kept with languages %s, not the release's", langs)
	}
}

// "Import anyway" on the doesn't-fit card skipped the audio check after it,
// though that card says nothing of the audio: a Korean file went in under
// an English profile. The audio card comes next, and its own answer lets
// the file in, kept, without the doesn't-fit card coming back.
func TestImportAnywayOnTheDoesntFitCardStillChecksTheAudio(t *testing.T) {
	title := "Tidehouse.2019.1080p.BluRay.x264-SPARKS"
	prober := &fakeProber{audio: map[string][]mediainfo.AudioTrack{
		"Tidehouse": {{Index: 1, Codec: "DTS-HD MA", Channels: 6, Lang: "ko", Default: true}},
	}}
	w := newFilmWorld(t, []testfakes.Release{{Title: title, Size: 9 << 30, Age: 200 * time.Hour, Seeders: 40, TMDbID: testfakes.TidehouseID,
		Files: []testfakes.TorrentFile{{Path: title + ".mkv", Size: 12 << 30}}}}, func(o *app.Options) { o.SubtitleProber = prober })
	// The size check would stop it while it downloads (realsize_test.go);
	// here the import guard is what is tested.
	setSizeMode(t, w, "off")
	var prof map[string]any
	pid := jsonNum(float64(w.profiles["HD-1080p"]))
	expect(t, w.c.do("GET", "/api/v1/profiles/"+pid, nil, &prof), http.StatusOK)
	prof["language"] = "english"
	expect(t, w.c.do("PUT", "/api/v1/profiles/"+pid, prof, nil), http.StatusOK)
	var ap map[string]any
	expect(t, w.c.do("GET", "/api/v1/autopilot/settings", nil, &ap), http.StatusOK)
	ap["imports"].(map[string]any)["mode"] = "ask" // the cards wait for a person
	expect(t, w.c.do("PUT", "/api/v1/autopilot/settings", ap, nil), http.StatusOK)
	sizeFormatScore(t, w, "HD-1080p", -10000)
	id := grabTidehouse(t, w)

	var dl int64
	var status, blocked string
	card := func(what string, done func() bool) {
		t.Helper()
		waitFor(t, what, 30*time.Second, func() bool {
			_ = w.h.app.DB.SQL.QueryRow(`SELECT id, status, blocked_json FROM downloads WHERE title = ?`, title).Scan(&dl, &status, &blocked)
			return done()
		})
	}
	card("the doesn't-fit card", func() bool { return status == "blocked" || status == "imported" })
	if !strings.Contains(blocked, `"code":"doesnt_fit"`) {
		t.Fatalf("setup: wanted the doesn't-fit card first: %s %s", status, blocked)
	}
	expect(t, w.c.do("POST", fmt.Sprintf("/api/v1/queue/%d/resolve", dl), map[string]string{"action": "import_anyway"}, nil), http.StatusAccepted)
	card("the next card", func() bool {
		return status == "imported" || (status == "blocked" && !strings.Contains(blocked, `"code":"doesnt_fit"`))
	})
	if status == "imported" || !strings.Contains(blocked, `"code":"wrong_audio"`) {
		t.Fatalf("after Import anyway on the doesn't-fit card, the audio isn't checked: %s %s", status, blocked)
	}
	expect(t, w.c.do("POST", fmt.Sprintf("/api/v1/queue/%d/resolve", dl), map[string]string{"action": "import_anyway"}, nil), http.StatusAccepted)
	card("the import", func() bool {
		return status == "imported" || (status == "blocked" && !strings.Contains(blocked, `"code":"wrong_audio"`))
	})
	if status != "imported" {
		t.Fatalf("Import anyway on the audio card, after the doesn't-fit one: %s %s", status, blocked)
	}
	if _, fit := fileFitOf(t, w, id); fit == nil || fit["kept"] != true {
		t.Fatalf("the file let in from both cards isn't kept: %v", fit)
	}
}

// With the autopilot's imports in Automatic (the default), a wrong-audio
// hold isn't a card: the autopilot removes the download with its data,
// blocklists the release and searches again. After a person's "Import
// anyway" on the doesn't-fit card ("keeps it as it is") that deleted their
// download; the audio hold waits for them as a card now.
func TestImportAnywayInAutomaticLeavesTheAudioCardForAPerson(t *testing.T) {
	title := "Tidehouse.2019.1080p.BluRay.x264-SPARKS"
	prober := &fakeProber{audio: map[string][]mediainfo.AudioTrack{
		"Tidehouse": {{Index: 1, Codec: "DTS-HD MA", Channels: 6, Lang: "ko", Default: true}},
	}}
	w := newFilmWorld(t, []testfakes.Release{{Title: title, Size: 9 << 30, Age: 200 * time.Hour, Seeders: 40, TMDbID: testfakes.TidehouseID,
		Files: []testfakes.TorrentFile{{Path: title + ".mkv", Size: 12 << 30}}}}, func(o *app.Options) { o.SubtitleProber = prober })
	// The size check would stop it while it downloads (realsize_test.go);
	// here the import guard is what is tested.
	setSizeMode(t, w, "off")
	var prof map[string]any
	pid := jsonNum(float64(w.profiles["HD-1080p"]))
	expect(t, w.c.do("GET", "/api/v1/profiles/"+pid, nil, &prof), http.StatusOK)
	prof["language"] = "english"
	expect(t, w.c.do("PUT", "/api/v1/profiles/"+pid, prof, nil), http.StatusOK)
	var ap map[string]any
	expect(t, w.c.do("GET", "/api/v1/autopilot/settings", nil, &ap), http.StatusOK)
	if mode := ap["imports"].(map[string]any)["mode"]; mode != "auto" {
		t.Fatalf("setup: the imports' mode as shipped is %v", mode)
	}
	sizeFormatScore(t, w, "HD-1080p", -10000)
	grabTidehouse(t, w)

	var dl int64
	var status, blocked string
	waitFor(t, "the doesn't-fit card", 30*time.Second, func() bool {
		_ = w.h.app.DB.SQL.QueryRow(`SELECT id, status, blocked_json FROM downloads WHERE title = ?`, title).Scan(&dl, &status, &blocked)
		return status == "blocked" || status == "imported"
	})
	if !strings.Contains(blocked, `"code":"doesnt_fit"`) {
		t.Fatalf("setup: wanted the doesn't-fit card first: %s %s", status, blocked)
	}
	expect(t, w.c.do("POST", fmt.Sprintf("/api/v1/queue/%d/resolve", dl), map[string]string{"action": "import_anyway"}, nil), http.StatusAccepted)
	var n int
	waitFor(t, "what became of the download", 30*time.Second, func() bool {
		n, status, blocked = 0, "", ""
		_ = w.h.app.DB.SQL.QueryRow(`SELECT count(*) FROM downloads WHERE id = ?`, dl).Scan(&n)
		_ = w.h.app.DB.SQL.QueryRow(`SELECT status, blocked_json FROM downloads WHERE id = ?`, dl).Scan(&status, &blocked)
		return n == 0 || status == "imported" || status == "removed" || (status == "blocked" && !strings.Contains(blocked, `"code":"doesnt_fit"`))
	})
	var bl []map[string]any
	expect(t, w.c.do("GET", "/api/v1/blocklist", nil, &bl), http.StatusOK)
	if n == 0 || status != "blocked" || !strings.Contains(blocked, `"code":"wrong_audio"`) || len(bl) > 0 {
		t.Fatalf("after Import anyway on the doesn't-fit card: rows %d, status %q, %d blocklisted: %s", n, status, len(bl), blocked)
	}
}
