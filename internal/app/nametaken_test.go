package app_test

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
)

// TestAnImportNeverLandsOnAnotherTitlesFile is item 150's neighbour (rule 8,
// its class). A renumbered episode keeps its file under its old name
// ("Undertow - S01E02.mkv" now serves S01E03), and the episode TMDB put on
// that number can be named the same: a pattern without the title, or
// renaming off. The import put the new file there: the other episode's file
// went to the recycle bin, its record was deleted, and the episode was
// wanted again. Class: every import that places a file where another
// title's file is, films, episodes and tracks alike. It now waits in Needs
// you, says whose file it is and how to make the names differ, and the
// other title keeps its file.
func TestAnImportNeverLandsOnAnotherTitlesFile(t *testing.T) {
	t.Parallel()
	t.Run("episode", func(t *testing.T) {
		t.Parallel()
		rel := testfakes.Release{Title: "Undertow.S01E02.1080p.BluRay.x264-GRP", Size: 2 << 30, Age: 200 * time.Hour, Seeders: 50, TVDbID: 401001,
			Files: []testfakes.TorrentFile{{Path: "Undertow.S01E02.1080p.BluRay.x264-GRP.mkv", Size: 2 << 20}}}
		w := newSeriesWorld(t, []testfakes.Release{rel})
		mediaSettings(t, w.filmWorld, map[string]any{"seriesPattern": "{Series Title} ({Year})/Season {season:00}/{Series Title} - S{season:00}E{episode:00}"})
		sr := w.addSeries(t, map[string]any{"tmdbId": 91001, "monitor": "all", "profileId": w.profiles["Any"]})
		sid := int64(sr["id"].(float64))
		db := w.h.app.DB.SQL
		old := filepath.Join(filepath.FromSlash(sr["path"].(string)), "Season 01", "Undertow - S01E02.mkv")
		fileID := placeHeld(t, w.filmWorld, old, "the lamp room", "episode", sid, `UPDATE episodes SET file_id = ? WHERE series_id = ? AND season_number = 1 AND episode_number = 2`, sid)

		// TMDB splits the pilot in two, keeping each later episode's id.
		eps := testfakes.Shows[0].Seasons[0].Episodes // Undertow's season 1
		derived := func(n int) int { return 91001*10000 + 100 + n }
		split := []testfakes.Ep{
			{Number: 1, Title: "Slipway (Part One)", AirDate: eps[0].AirDate, Type: "standard", ID: derived(1)},
			{Number: 2, Title: "Slipway (Part Two)", AirDate: eps[0].AirDate, Type: "standard", ID: 919999002},
		}
		for _, e := range eps[1:] {
			e.ID = derived(e.Number)
			e.Number++
			split = append(split, e)
		}
		w.tmdb.SetSeason(91001, 1, split)
		w.clock.Advance(7 * time.Hour) // past the metadata cache
		// The refresh renames S01E03's file to match, unless the series is
		// busy then: the file keeps its old name until a later refresh, and
		// the import must still not land on it meanwhile.
		unlock := w.h.app.Items.Lock("series", sid)
		_, err := w.h.app.Series.Refresh(t.Context(), sid)
		unlock()
		if err != nil {
			t.Fatal(err)
		}
		holder := func() int64 {
			var id int64
			_ = db.QueryRow(`SELECT coalesce(file_id, 0) FROM episodes WHERE series_id = ? AND season_number = 1 AND episode_number = 3`, sid).Scan(&id)
			return id
		}
		if got := holder(); got != fileID {
			t.Fatalf("after the renumbering S01E03 holds file %d, want %d (item 150)", got, fileID)
		}

		w.runJob(t, "missing_search") // grabs S01E02, now "Slipway (Part Two)"
		b := waitBlockedOrImported(t, w.filmWorld, "series")
		if b["code"] != "name_taken" || !strings.Contains(b["detail"].(string), "S01E03 ("+eps[1].Title+")") ||
			!strings.Contains(b["detail"].(string), "{Episode Title}") {
			t.Fatalf("the import landed on S01E03's file, or said so badly: %v", b)
		}
		stillHeld(t, w.filmWorld, old, "the lamp room", fileID)
		if got := holder(); got != fileID {
			t.Fatalf("S01E03 holds file %d after the import, want its own %d", got, fileID)
		}
	})
	t.Run("film", func(t *testing.T) {
		t.Parallel()
		rel := northlightReleases[0] // Northlight.2024.1080p.BluRay.x264-SPARKS
		rel.Files = []testfakes.TorrentFile{{Path: rel.Title + ".mkv", Size: 2 << 20}}
		w := newFilmWorld(t, []testfakes.Release{rel}, nil)
		mediaSettings(t, w, map[string]any{"renameFilms": false}) // the file keeps its own name
		var film, other map[string]any
		expect(t, w.c.do("POST", "/api/v1/films", map[string]any{"tmdbId": 812001, "profileId": w.profiles["Any"], "monitored": true, "search": false}, &film), http.StatusCreated)
		expect(t, w.c.do("POST", "/api/v1/films", map[string]any{"tmdbId": 812002, "profileId": w.profiles["Any"], "monitored": true, "search": false}, &other), http.StatusCreated)
		taken := filepath.Join(filepath.FromSlash(film["path"].(string)), rel.Title+".mkv")
		fileID := placeHeld(t, w, taken, "glass harbour", "film", int64(other["id"].(float64)), `UPDATE films SET file_id = ? WHERE id = ?`, int64(other["id"].(float64)))

		expect(t, w.c.do("POST", "/api/v1/films/"+jsonNum(film["id"].(float64))+"/search", nil, nil), http.StatusAccepted)
		if b := waitBlockedOrImported(t, w, "film"); b["code"] != "name_taken" || !strings.Contains(b["detail"].(string), "film pattern") {
			t.Fatalf("the import landed on another film's file, or said so badly: %v", b)
		}
		stillHeld(t, w, taken, "glass harbour", fileID)
	})
	t.Run("track", func(t *testing.T) {
		t.Parallel()
		w := newMusicWorld(t, testfakes.AlbumReleases())
		ar := w.addArtist(t, testfakes.ArtistMBID(2), map[string]any{"search": false})
		ar = w.waitArtistReady(t, ar["id"].(float64), 20*time.Second)
		db := w.h.app.DB.SQL
		// Brightwater I's first track holds the file the new album's first
		// track would be named.
		var track, album int64
		if err := db.QueryRow(`SELECT t.id, a.id FROM tracks t JOIN albums a ON a.id = t.album_id WHERE a.title = 'Brightwater I' ORDER BY t.position LIMIT 1`).Scan(&track, &album); err != nil {
			t.Fatal(err)
		}
		taken := filepath.Join(filepath.FromSlash(ar["path"].(string)), "Brightwater (2026)", "01 - Brightwater.flac")
		fileID := placeHeld(t, w.filmWorld, taken, "brightwater i", "track", album, `UPDATE tracks SET file_id = ? WHERE id = ?`, track)

		bright := albumsByTitle(ar)["Brightwater"]
		expect(t, w.c.do("POST", "/api/v1/music/albums/"+jsonNum(bright["id"].(float64))+"/search", nil, nil), http.StatusAccepted)
		if b := waitBlockedOrImported(t, w.filmWorld, "album"); b["code"] != "name_taken" || !strings.Contains(b["detail"].(string), "music pattern") {
			t.Fatalf("the import landed on another album's track, or said so badly: %v", b)
		}
		stillHeld(t, w.filmWorld, taken, "brightwater i", fileID)
	})
}

// mediaSettings changes Files and naming settings.
func mediaSettings(t *testing.T, w *filmWorld, change map[string]any) {
	t.Helper()
	var mm map[string]any
	expect(t, w.c.do("GET", "/api/v1/settings/media-management", nil, &mm), http.StatusOK)
	s := mm["settings"].(map[string]any)
	for k, v := range change {
		s[k] = v
	}
	expect(t, w.c.do("PUT", "/api/v1/settings/media-management", s, nil), http.StatusOK)
}

// placeHeld writes a library file at p, records it, and links it to its
// holder with link (the file's id first, then args).
func placeHeld(t *testing.T, w *filmWorld, p, body, kind string, itemID int64, link string, args ...any) int64 {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	db := w.h.app.DB.SQL
	var id int64
	if err := db.QueryRow(`INSERT INTO media_files (kind, item_id, path, size, quality_id, languages_json, mediainfo_json, date_added)
		VALUES (?, ?, ?, ?, 3, '[]', '{}', 1) RETURNING id`, kind, itemID, filepath.ToSlash(p), len(body)).Scan(&id); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(link, append([]any{id}, args...)...); err != nil {
		t.Fatal(err)
	}
	return id
}

// waitBlockedOrImported waits for the item kind's download to be imported
// or held, and returns its card (nil when it was imported).
func waitBlockedOrImported(t *testing.T, w *filmWorld, kind string) map[string]any {
	t.Helper()
	db := w.h.app.DB.SQL
	var status, blocked string
	waitFor(t, "the "+kind+" import", 30*time.Second, func() bool {
		_ = db.QueryRow(`SELECT status, coalesce(blocked_json, '') FROM downloads WHERE item_kind = ?`, kind).Scan(&status, &blocked)
		return status == "imported" || status == "blocked"
	})
	if status != "blocked" {
		return map[string]any{"status": status}
	}
	var b map[string]any
	if err := json.Unmarshal([]byte(blocked), &b); err != nil {
		t.Fatalf("blocked_json %q: %v", blocked, err)
	}
	return b
}

// stillHeld checks the other title's file is where it was, as it was, and
// still recorded.
func stillHeld(t *testing.T, w *filmWorld, p, body string, fileID int64) {
	t.Helper()
	if b, err := os.ReadFile(p); err != nil || string(b) != body {
		t.Errorf("the other title's file %s: %q, %v; want it untouched", filepath.Base(p), b, err)
	}
	var path string
	if err := w.h.app.DB.SQL.QueryRow(`SELECT path FROM media_files WHERE id = ?`, fileID).Scan(&path); err != nil || path != filepath.ToSlash(p) {
		t.Errorf("the other title's file record %d: %q, %v; want it kept", fileID, path, err)
	}
}
