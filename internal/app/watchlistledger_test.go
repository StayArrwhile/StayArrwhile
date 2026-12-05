package app_test

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
)

// Field notes item 134, R10-1: removing and reconnecting Plex wiped the
// watchlist ledger (it was keyed by the server's row), so the next sync
// asked again for every watchlist title: here a film the owner had deleted
// after watching was requested, auto-approved and added again.
func TestReconnectingPlexKeepsTheWatchlistLedger(t *testing.T) {
	hw := newHouseholdWorld(t)
	srv := connectPlexViaAPI(t, hw)
	hw.plex.AddToWatchlist(hw.plex.Account("harbour-h").Token, testfakes.PlexItem{RatingKey: "w3", Type: "movie", Title: "Kite Season", Year: 2026, TMDbID: 812013})
	kite := func() []map[string]any {
		var page struct {
			Items []map[string]any `json:"items"`
		}
		expect(t, hw.c.do("GET", "/api/v1/films?search=Kite", nil, &page), http.StatusOK)
		return page.Items
	}
	runJob(t, hw.c, "request_sync")
	items := kite()
	if len(items) != 1 {
		t.Fatalf("the watchlist film wasn't added: %v", items)
	}
	expect(t, hw.c.do("DELETE", fmt.Sprintf("/api/v1/films/%d", int64(items[0]["id"].(float64))), nil, nil), http.StatusNoContent)
	runJob(t, hw.c, "request_sync")
	if len(kite()) != 0 {
		t.Fatal("re-added on the same connection")
	}
	expect(t, hw.c.do("DELETE", fmt.Sprintf("/api/v1/mediaservers/%d", int64(srv["id"].(float64))), nil, nil), http.StatusNoContent)
	connectPlexViaAPI(t, hw)
	runJob(t, hw.c, "request_sync")
	if items := kite(); len(items) != 0 {
		t.Errorf("after reconnecting Plex, the deleted watchlist film was requested and added again")
	}
}
