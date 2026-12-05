package app_test

import (
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// TestARemovalReadsTheTitleInItsTurn is item 181c (v0.4.4's release
// review, on 156 M-3): Delete and a request's Undo read the title, then
// waited up to 5 s for its turn, and acted on what they had read. An
// import that ended during the wait gave the film a file: Delete then left
// that file on disk, untracked, and Undo removed a film that had just got
// one. Both now read the title in its turn. Class: every removal that
// reads the title before taking its turn (films, series, Undo).
func TestARemovalReadsTheTitleInItsTurn(t *testing.T) {
	t.Parallel()
	// importInTheWait holds the film's turn as an import does, starts the
	// removal, and once it is waiting in line imports a file by hand.
	importInTheWait := func(t *testing.T, w *filmWorld, filmID int64, filmPath string, remove func() *http.Response) (string, *http.Response) {
		t.Helper()
		unlock := w.h.app.Items.Lock("film", filmID)
		done := make(chan *http.Response, 1)
		go func() { done <- remove() }()
		waitFor(t, "the removal in line for the film's turn", 4*time.Second, func() bool { return w.h.app.Items.Waiting("film", filmID) == 1 })
		file := filepath.Join(filepath.FromSlash(filmPath), "Northlight (2024).mkv")
		placeHeld(t, w, file, "the imported film", "film", filmID, `UPDATE films SET file_id = ? WHERE id = ?`, filmID)
		unlock()
		return file, <-done
	}
	addFilm := func(t *testing.T, w *filmWorld) (int64, string) {
		t.Helper()
		var film map[string]any
		expect(t, w.c.do("POST", "/api/v1/films", map[string]any{"tmdbId": 812001, "profileId": w.profiles["Any"], "monitored": true, "search": false}, &film), http.StatusCreated)
		return int64(film["id"].(float64)), film["path"].(string)
	}
	t.Run("delete", func(t *testing.T) {
		t.Parallel()
		w := newFilmWorld(t, nil, nil)
		id, path := addFilm(t, w)
		file, resp := importInTheWait(t, w, id, path, func() *http.Response {
			return w.c.do("DELETE", fmt.Sprintf("/api/v1/films/%d?deleteFiles=true", id), nil, nil)
		})
		if resp.StatusCode != http.StatusNoContent {
			t.Fatalf("delete: %d", resp.StatusCode)
		}
		var records int
		_ = w.h.app.DB.SQL.QueryRow(`SELECT count(*) FROM media_files WHERE path = ?`, filepath.ToSlash(file)).Scan(&records)
		if _, err := os.Stat(file); !errors.Is(err, os.ErrNotExist) || records != 0 {
			t.Errorf("the file imported during the wait: on disk %v, %d records; want it recycled with the film", err == nil, records)
		}
	})
	t.Run("undo", func(t *testing.T) {
		t.Parallel()
		w := newFilmWorld(t, nil, nil)
		expect(t, w.c.do("POST", "/api/v1/users", map[string]any{"displayName": "Sam", "username": "sam", "email": "sam@home.lan",
			"role": "member", "password": "a long local password sam"}, nil), http.StatusCreated)
		sam := w.h.client()
		expect(t, sam.do("POST", "/api/v1/auth/login", map[string]any{"username": "sam", "password": "a long local password sam"}, nil), http.StatusOK)
		var created map[string]any
		expect(t, sam.do("POST", "/api/v1/requests", map[string]any{"kind": "film", "tmdbId": 812001}, &created), http.StatusCreated)
		reqID := int64(created["request"].(map[string]any)["id"].(float64))
		expect(t, w.c.do("POST", fmt.Sprintf("/api/v1/requests/%d/approve", reqID), nil, nil), http.StatusOK)
		var id int64
		var path string
		if err := w.h.app.DB.SQL.QueryRow(`SELECT id, path FROM films WHERE tmdb_id = 812001`).Scan(&id, &path); err != nil {
			t.Fatal(err)
		}
		// The approval's search takes the film's turn too: done first, so only
		// the Undo is in line.
		waitFor(t, "the approval's search", 20*time.Second, func() bool {
			var n int
			_ = w.h.app.DB.SQL.QueryRow(`SELECT count(*) FROM jobs WHERE status IN ('queued', 'running') AND kind LIKE '%search%'`).Scan(&n)
			return n == 0
		})
		file, resp := importInTheWait(t, w, id, path, func() *http.Response {
			return w.c.do("POST", fmt.Sprintf("/api/v1/requests/%d/undo", reqID), nil, nil)
		})
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("undo: %d", resp.StatusCode)
		}
		var fileID *int64
		if err := w.h.app.DB.SQL.QueryRow(`SELECT file_id FROM films WHERE id = ?`, id).Scan(&fileID); err != nil || fileID == nil {
			t.Errorf("undo removed the film that got its file during the wait (%v); want it kept, with its file", err)
		}
		if _, err := os.Stat(file); err != nil {
			t.Errorf("the imported file went: %v", err)
		}
	})
}
