package sabnzbd

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/stayarrwhile/stayarrwhile/internal/downloads/client"
	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
)

// TestCategoriesSABnzbdLacks is audit C1-1 (field notes item 135): SABnzbd
// files a download whose category it doesn't have under its default one,
// and lower-cases the rest. A grab into StayArrwhile's default category on
// a stock SABnzbd was never found again, failed as gone and grabbed again in
// a loop; a category typed with capitals wasn't found either. The grab is
// now refused with a plain reason, and categories match whatever the case.
func TestCategoriesSABnzbdLacks(t *testing.T) {
	ctx := context.Background()
	sab := testfakes.NewSAB("k", t.TempDir())
	t.Cleanup(sab.Close)
	c := &Client{BaseURL: sab.URL, APIKey: "k", HTTP: sab.Client()}

	// A stock SABnzbd: no stayarr-films.
	sab.Cats = []string{"*", "movies", "tv", "audio", "software"}
	_, err := c.Add(ctx, client.Add{Title: "Film.2024.1080p", Category: "stayarr-films", Data: []byte("<nzb/>")})
	if !errors.Is(err, client.ErrRefused) || !strings.Contains(err.Error(), `no category "stayarr-films"`) {
		t.Fatalf("a grab into a category SABnzbd lacks: %v", err)
	}
	if missing, _ := c.MissingCategories(ctx, []string{"stayarr-films", "tv", ""}); len(missing) != 1 || missing[0] != "stayarr-films" {
		t.Errorf("missing = %v", missing)
	}

	// A category typed with capitals: SABnzbd keeps it lower case.
	sab.Cats = []string{"*", "films"}
	id, err := c.Add(ctx, client.Add{Title: "Film.2024.1080p", Category: "Films", Data: []byte("<nzb/>")})
	if err != nil {
		t.Fatal(err)
	}
	items, err := c.Items(ctx, "Films")
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, it := range items {
		found = found || it.ID == id
	}
	if !found {
		t.Fatalf("Items(\"Films\") doesn't list %s, filed under \"films\": %+v", id, items)
	}
}

// SABnzbd is never given a link to fetch itself (its addurl): that fetch
// could reach this machine or the local network, past the guard every
// fetch StayArrwhile makes keeps. An Add without the NZB is refused, and
// SABnzbd is never asked to fetch anything. (The shared fake has no addurl,
// so this SABnzbd records what it is asked.)
func TestSABnzbdIsNeverGivenALinkToFetch(t *testing.T) {
	ctx := context.Background()
	var mu sync.Mutex
	var asked []string
	sab := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mode := r.URL.Query().Get("mode")
		mu.Lock()
		asked = append(asked, mode)
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		if mode == "get_cats" {
			_, _ = io.WriteString(w, `{"categories":["*","films"]}`)
			return
		}
		_, _ = io.WriteString(w, `{"status":true,"nzo_ids":["SABnzbd_nzo_1"]}`)
	}))
	t.Cleanup(sab.Close)
	c := &Client{BaseURL: sab.URL, APIKey: "k", HTTP: sab.Client()}
	for _, link := range []string{"http://192.0.2.10/1.nzb", "magnet:?xt=urn:btih:1111111111111111111111111111111111111111"} {
		if id, err := c.Add(ctx, client.Add{Title: "Film.2024.1080p", Category: "films", URL: link}); err == nil {
			t.Errorf("Add(%q) took a link: %s", link, id)
		}
	}
	mu.Lock()
	defer mu.Unlock()
	for _, m := range asked {
		if m != "get_cats" {
			t.Errorf("SABnzbd was asked %q; it should only have been asked for its categories", m)
		}
	}
}
