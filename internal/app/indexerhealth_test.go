package app_test

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
)

// Field notes item 118: System health's Indexers row said "● 1 of 5
// answering" in green while four rested. It's ▲ when fewer than half
// answer, or when no indexer that searches a kind of title (music, say)
// is answering, and says which kinds can't be searched.
func TestTheIndexersRowWarnsWhenMostRest(t *testing.T) {
	w := newFilmWorld(t, nil, nil)
	type check struct{ ID, Detail, Tone, State string }
	row := func() check {
		t.Helper()
		var checks []check
		expect(t, w.c.do("GET", "/api/v1/system/health", nil, &checks), http.StatusOK)
		for _, c := range checks {
			if c.ID == "indexers" {
				return c
			}
		}
		t.Fatal("no Indexers row")
		return check{}
	}
	add := func(name string, cats, music []int) int64 {
		var ix map[string]any
		expect(t, w.c.do("POST", "/api/v1/indexers", map[string]any{"name": name, "kind": "torznab", "url": w.torznab.URL, "apiKey": "ixkey-torznab",
			"enabled": true, "enableRss": true, "enableSearch": true, "categories": cats}, &ix), http.StatusCreated)
		id := int64(ix["id"].(float64))
		if music != nil {
			if err := w.h.app.Indexers.SetMusicCategories(context.Background(), id, music); err != nil {
				t.Fatal(err)
			}
		}
		return id
	}
	rest := func(id int64) {
		if err := w.h.app.DB.Q.UpsertIndexerStatus(context.Background(), dbgen.UpsertIndexerStatusParams{IndexerID: id,
			DisabledUntil: time.Now().Add(10 * 365 * 24 * time.Hour).UnixMilli(), FailureCount: 3, LastError: "didn't answer", UpdatedAt: 1}); err != nil {
			t.Fatal(err)
		}
	}
	if c := row(); c.Tone != "ok" {
		t.Fatalf("one healthy indexer: %+v", c)
	}
	second := add("Second", []int{2000}, nil)
	add("Tunes", []int{3000}, []int{3000}) // music only
	var first int64
	var list []map[string]any
	expect(t, w.c.do("GET", "/api/v1/indexers", nil, &list), http.StatusOK)
	for _, ix := range list {
		if ix["name"] == "Lighthouse" {
			first = int64(ix["id"].(float64))
		}
	}
	// One of three resting: most still answer, and films still have one.
	rest(second)
	if c := row(); c.Tone != "ok" || !strings.HasPrefix(c.State, "● 2 of 3") {
		t.Fatalf("one of three resting: %+v", c)
	}
	// Both film indexers resting: films can't be searched, and only one of
	// three answers.
	rest(first)
	if c := row(); c.Tone != "warn" || !strings.HasPrefix(c.State, "▲ 1 of 3") || !strings.Contains(c.Detail, "films") {
		t.Fatalf("two of three resting, both film indexers: %+v", c)
	}
}
