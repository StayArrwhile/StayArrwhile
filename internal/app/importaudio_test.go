package app_test

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/app"
	"github.com/stayarrwhile/stayarrwhile/internal/mediainfo"
	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
)

// audioWorld is a film world whose ffprobe hears Korean in Tidehouse's
// files and English in Ironwake's, with the HD-1080p profile wanting
// language and the autopilot's imports in mode.
func audioWorld(t *testing.T, mode, language string) (*filmWorld, *fakeProber) {
	t.Helper()
	prober := &fakeProber{audio: map[string][]mediainfo.AudioTrack{
		"Tidehouse": {{Index: 1, Codec: "DTS-HD MA", Channels: 6, Lang: "ko", Default: true}, {Index: 2, Codec: "AC3", Channels: 2, Lang: "en", Commentary: true}},
		"Ironwake":  {{Index: 1, Codec: "DTS-HD MA", Channels: 6, Lang: "en", Default: true}},
	}}
	rel := func(title string, tmdb int) testfakes.Release {
		return testfakes.Release{Title: title, Size: 9 << 30, Age: 200 * time.Hour, Seeders: 40, TMDbID: tmdb}
	}
	w := newFilmWorld(t, []testfakes.Release{
		rel("Tidehouse.2019.1080p.BluRay.x264-SPARKS", testfakes.TidehouseID),
		rel("Ironwake.2013.1080p.BluRay.x264-SPARKS", testfakes.IronwakeID),
	}, func(o *app.Options) { o.SubtitleProber = prober })
	var prof map[string]any
	pid := jsonNum(float64(w.profiles["HD-1080p"]))
	expect(t, w.c.do("GET", "/api/v1/profiles/"+pid, nil, &prof), http.StatusOK)
	prof["language"] = language
	expect(t, w.c.do("PUT", "/api/v1/profiles/"+pid, prof, nil), http.StatusOK)
	var ap map[string]any
	expect(t, w.c.do("GET", "/api/v1/autopilot/settings", nil, &ap), http.StatusOK)
	ap["imports"].(map[string]any)["mode"] = mode
	expect(t, w.c.do("PUT", "/api/v1/autopilot/settings", ap, nil), http.StatusOK)
	return w, prober
}

// grabTidehouse adds Tidehouse as a title from the *arr import would be
// before its first refresh (its spoken languages not known), so its
// untagged release is taken for English by scene convention, and searches.
func grabTidehouse(t *testing.T, w *filmWorld) int64 {
	t.Helper()
	id := w.addFilm(t, testfakes.TidehouseID)
	if _, err := w.h.app.DB.SQL.ExecContext(context.Background(), `UPDATE films SET spoken_languages_json = '' WHERE id = ?`, id); err != nil {
		t.Fatal(err)
	}
	expect(t, w.c.do("POST", "/api/v1/films/"+jsonNum(float64(id))+"/search", nil, nil), http.StatusAccepted)
	return id
}

type queueItem struct {
	ID      int64
	Title   string
	Status  string
	Blocked *struct {
		Code, Title, Detail string
		Choices             []struct{ Action, Label string }
	}
}

// TestAnImportWhoseAudioIsntWantedIsHeld is item 174's import check: a
// release that names no language is grabbed on a guess, and the file's own
// audio tags say whether it was right. Tidehouse's file is in Korean (its
// English track is a commentary, which doesn't count), so with the owner's
// English profile the import is held with a plain card, before anything is
// placed. Ironwake's untagged release is in English and imports, and its
// file is read once: what the import's check read is kept as its facts.
func TestAnImportWhoseAudioIsntWantedIsHeld(t *testing.T) {
	t.Parallel()
	w, prober := audioWorld(t, "ask", "english")
	tide := grabTidehouse(t, w)
	var q struct{ Items []queueItem }
	waitFor(t, "Tidehouse's import held", 15*time.Second, func() bool {
		w.c.do("GET", "/api/v1/queue", nil, &q)
		return len(q.Items) == 1 && q.Items[0].Status == "blocked"
	})
	b := q.Items[0].Blocked
	if b == nil || b.Code != "wrong_audio" || b.Title != "Import held: the audio isn't English" ||
		b.Detail != "Its audio is Korean, and Tidehouse's profile wants English. The release named no language, so it was taken on a guess." {
		t.Fatalf("held = %+v", b)
	}
	var actions []string
	for _, c := range b.Choices {
		actions = append(actions, c.Action)
	}
	if strings.Join(actions, ",") != "blocklist_search,import_anyway,remove" {
		t.Fatalf("choices = %v", actions)
	}
	if f, _ := w.h.app.Films.Get(context.Background(), tide); f.FileID != nil {
		t.Fatal("a file in the wrong language was placed")
	}

	before := prober.calls
	iron := w.addFilm(t, testfakes.IronwakeID)
	expect(t, w.c.do("POST", "/api/v1/films/"+jsonNum(float64(iron))+"/search", nil, nil), http.StatusAccepted)
	waitFor(t, "Ironwake imported", 15*time.Second, func() bool {
		f, _ := w.h.app.Films.Get(context.Background(), iron)
		return f.FileID != nil
	})
	var probedAt int64
	waitFor(t, "Ironwake's file details", 10*time.Second, func() bool {
		_ = w.h.app.DB.SQL.QueryRow(`SELECT probed_at FROM media_files WHERE kind = 'film' AND item_id = ?`, iron).Scan(&probedAt)
		return probedAt > 0
	})
	waitFor(t, "the file reads queued after the import", 10*time.Second, func() bool {
		var n int
		_ = w.h.app.DB.SQL.QueryRow(`SELECT count(*) FROM jobs WHERE kind = 'file_facts_files' AND status IN ('queued', 'running')`).Scan(&n)
		return n == 0
	})
	if n := prober.calls - before; n != 1 {
		t.Fatalf("Ironwake's file was read %d times; once per version", n)
	}
}

// TestAWrongAudioImportIsSearchedAgainInAutomatic: in Automatic, the
// autopilot does what "Block and search again" does, and says so in its
// log: the download is removed with its data, the release blocklisted, and
// the film searched again.
func TestAWrongAudioImportIsSearchedAgainInAutomatic(t *testing.T) {
	t.Parallel()
	w, _ := audioWorld(t, "auto", "english")
	grabTidehouse(t, w)
	var log struct {
		Entries []struct{ Action, Reason, Detail string }
	}
	waitFor(t, "the autopilot's search again", 15*time.Second, func() bool {
		expect(t, w.c.do("GET", "/api/v1/autopilot/log?area=imports", nil, &log), http.StatusOK)
		return len(log.Entries) == 1
	})
	e := log.Entries[0]
	if e.Action != "rescued" || e.Reason != "Removed with its data, blocklisted and searched again: Its audio is Korean, and Tidehouse's profile wants English." {
		t.Fatalf("log = %+v", e)
	}
	var bl []map[string]any
	expect(t, w.c.do("GET", "/api/v1/blocklist", nil, &bl), http.StatusOK)
	if len(bl) != 1 || bl[0]["sourceTitle"] != "Tidehouse.2019.1080p.BluRay.x264-SPARKS" {
		t.Fatalf("blocklist = %v", bl)
	}
	var q struct{ Items []queueItem }
	expect(t, w.c.do("GET", "/api/v1/queue", nil, &q), http.StatusOK)
	for _, it := range q.Items {
		if it.Status == "blocked" {
			t.Fatalf("still held: %+v", it)
		}
	}
}

// TestAnOriginalProfileHoldsNothingOnAGuess: a title from before v0.4.4
// has no spoken languages until its next refresh, so for a profile that
// wants the original audio, what that audio is can't be told: Ironwake's
// original language is Korean, but its original audio is mostly English.
// Its English file imports rather than being held as "not the original
// language" (a review of 6112b50: item 174's bug moved to
// the import).
func TestAnOriginalProfileHoldsNothingOnAGuess(t *testing.T) {
	t.Parallel()
	w, _ := audioWorld(t, "ask", "original")
	ctx := context.Background()
	iron := w.addFilm(t, testfakes.IronwakeID)
	if _, err := w.h.app.DB.SQL.ExecContext(ctx, `UPDATE films SET spoken_languages_json = '' WHERE id = ?`, iron); err != nil {
		t.Fatal(err)
	}
	expect(t, w.c.do("POST", "/api/v1/films/"+jsonNum(float64(iron))+"/search", nil, nil), http.StatusAccepted)
	waitFor(t, "Ironwake imported", 15*time.Second, func() bool {
		var q struct{ Items []queueItem }
		w.c.do("GET", "/api/v1/queue", nil, &q)
		for _, it := range q.Items {
			if it.Blocked != nil {
				t.Fatalf("held: %+v", *it.Blocked)
			}
		}
		f, _ := w.h.app.Films.Get(ctx, iron)
		return f.FileID != nil
	})
}
