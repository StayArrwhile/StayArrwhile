package app_test

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
)

// Item 154 through the API: Remove all imported answered "Freed 0 B" and
// nothing else when every imported leftover waited, and Look again gave no
// sign it looked. Now the answer says what it kept, why and until when,
// and a look answers with its own time. In temp folders.
func TestRemoveAllImportedAnswersWhatWaitsAndALookItsTime(t *testing.T) {
	t.Parallel()
	rel := northlightReleases[0]
	rel.Files = []testfakes.TorrentFile{{Path: "Northlight.2024.1080p.BluRay.x264-SPARKS.mkv", Size: 2 << 20}}
	w := newFilmWorld(t, []testfakes.Release{rel}, nil)
	var film map[string]any
	expect(t, w.c.do("POST", "/api/v1/films", map[string]any{"tmdbId": 812001, "profileId": w.profiles["Any"], "monitored": true, "search": true}, &film), http.StatusCreated)
	id := jsonNum(film["id"].(float64))
	waitFor(t, "the film on disk", 15*time.Second, func() bool {
		w.c.do("GET", "/api/v1/films/"+id, nil, &film)
		return film["state"] == "ondisk"
	})
	var out string
	if err := w.h.app.DB.SQL.QueryRow(`SELECT output_path FROM downloads WHERE title = ?`, rel.Title).Scan(&out); err != nil {
		t.Fatal(err)
	}
	local := filepath.FromSlash(out)
	files := map[string][]byte{}
	if err := filepath.WalkDir(local, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(p)
		files[p] = b
		return err
	}); err != nil || len(files) == 0 {
		t.Fatalf("the download's files: %v %v", files, err)
	}
	// The client removes the torrent by itself and leaves its files (a
	// share limit's "Remove torrent"), which changed four minutes ago.
	w.qbit.Drop(rel.Title)
	changed := time.Now().Add(-4 * time.Minute)
	for p, b := range files {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, b, 0o644); err != nil {
			t.Fatal(err)
		}
		// The folder of its own the file is in too: that folder is the
		// leftover, and making it again dated it now.
		for _, q := range []string{p, filepath.Dir(p)} {
			if err := os.Chtimes(q, changed, changed); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := os.Chtimes(local, changed, changed); err != nil {
		t.Fatal(err)
	}

	var look struct {
		CheckedAt int64 `json:"checkedAt"`
		Items     []struct {
			Path, Kind, Wait string
		} `json:"items"`
	}
	before := time.Now().UnixMilli()
	expect(t, w.c.do("GET", "/api/v1/downloads/leftovers?fresh=true", nil, &look), http.StatusOK)
	if look.CheckedAt < before || look.CheckedAt > time.Now().UnixMilli() {
		t.Errorf("the look says it was made at %d, not while it was asked (from %d)", look.CheckedAt, before)
	}
	first := look.CheckedAt
	if len(look.Items) != 1 || look.Items[0].Kind != "imported" || !strings.Contains(look.Items[0].Wait, "changed 4 minutes ago") {
		t.Fatalf("the leftover: %+v", look.Items)
	}

	var said struct {
		Removed []any `json:"removed"`
		Kept    []struct {
			Name, Wait string
			WaitUntil  int64 `json:"waitUntil"`
		} `json:"kept"`
		Freed int64 `json:"freed"`
	}
	expect(t, w.c.do("POST", "/api/v1/downloads/leftovers/remove", map[string]any{"imported": true}, &said), http.StatusOK)
	if len(said.Removed) != 0 || said.Freed != 0 || len(said.Kept) != 1 ||
		said.Kept[0].Wait != "changed 4 minutes ago; it goes once it has been quiet for 30 minutes" ||
		said.Kept[0].WaitUntil != changed.Add(30*time.Minute).UnixMilli() {
		t.Fatalf("Remove all imported answered %+v", said)
	}
	if _, err := os.Stat(local); err != nil {
		t.Fatalf("the waiting leftover went: %v", err)
	}

	// Look again looks again: its answer carries its own, later time.
	waitFor(t, "a later look", 5*time.Second, func() bool {
		expect(t, w.c.do("GET", "/api/v1/downloads/leftovers?fresh=true", nil, &look), http.StatusOK)
		return look.CheckedAt > first
	})
}
