package app_test

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Field notes item 137, W1-1: a recycle bin set to a library folder (or a
// folder holding one, such as /media) was accepted, and housekeeping or
// Empty now then deleted the library.
func TestARecycleBinThatHoldsTheLibraryIsRefused(t *testing.T) {
	w := newFilmWorld(t, nil, nil)
	films := filepath.Join(w.media, "films")
	keep := filepath.Join(films, "Northlight (2024)", "Northlight (2024).mkv")
	if err := os.MkdirAll(filepath.Dir(keep), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(keep, []byte("film"), 0o600); err != nil {
		t.Fatal(err)
	}
	var mm map[string]any
	expect(t, w.c.do("GET", "/api/v1/settings/media-management", nil, &mm), http.StatusOK)
	s := mm["settings"].(map[string]any)
	for _, bin := range []string{filepath.ToSlash(films), filepath.ToSlash(w.media)} {
		s["recycleBin"] = bin
		expect(t, w.c.do("PUT", "/api/v1/settings/media-management", s, nil), http.StatusUnprocessableEntity)
		if body, _ := lastBody.Load().(string); !strings.Contains(body, "recycleBin") || !strings.Contains(body, "delete the library") {
			t.Errorf("the refusal should say why, on the field: %s", body)
		}
	}
	// A bad bin saved before this check: Empty now refuses it in words.
	cur, err := w.h.app.Settings.MediaManagement(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	cur.RecycleBin = filepath.ToSlash(w.media)
	if err := w.h.app.Settings.SaveMediaManagement(context.Background(), nil, cur); err != nil {
		t.Fatal(err)
	}
	expect(t, w.c.do("POST", "/api/v1/settings/recycle-bin/empty", nil, nil), http.StatusConflict)
	if _, err := os.Stat(keep); err != nil {
		t.Fatalf("the library file went: %v", err)
	}
	// Setup's Paths step refuses it too.
	var paths map[string]any
	expect(t, w.c.do("GET", "/api/v1/setup/paths", nil, &paths), http.StatusOK)
	media := paths["media"].(map[string]any)
	media["recycleBin"] = filepath.ToSlash(w.media)
	var roots []map[string]string
	for _, r := range paths["roots"].([]any) {
		m := r.(map[string]any)
		roots = append(roots, map[string]string{"kind": m["kind"].(string), "path": m["path"].(string)})
	}
	expect(t, w.c.do("PUT", "/api/v1/setup/paths", map[string]any{"roots": roots, "media": media, "createMissing": true}, nil), http.StatusUnprocessableEntity)
	if body, _ := lastBody.Load().(string); !strings.Contains(body, "media.recycleBin") {
		t.Errorf("setup's refusal should be on the recycle bin field: %s", body)
	}
}
