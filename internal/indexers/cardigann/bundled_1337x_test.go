package cardigann

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/indexers/newznab"
)

// 1337x's size cell carries the seeders again, in a span shown on phones:
// <td class="coll-4 size mob-uploader">21.4 GB<span class="seeds">29</span></td>.
// The bundled definition reads the whole cell, "21.4 GB29", and the size
// was read as 21 bytes. A release that size is never over 10 GB, so a
// profile's "Size: over 10 GB" format at -10000 let 21 and 44 GB releases
// through with a score of 0. Prowlarr reads the digits together, 21.429
// GB; here it is the 21.4 GB the site shows.
func TestBundled1337xReadsTheSizeCell(t *testing.T) {
	var rec recorder
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rec.add(r)
		w.Header().Set("Content-Type", "text/html")
		switch {
		case strings.HasPrefix(r.URL.Path, "/torrent/"):
			_, _ = w.Write(bundledFixture(t, "1337x", "details.html"))
		case strings.Contains(r.URL.Path, "/Northlight+2024/") && strings.HasSuffix(r.URL.Path, "/1/"):
			_, _ = w.Write(bundledFixture(t, "1337x", "search.html"))
		default:
			_, _ = w.Write(bundledFixture(t, "1337x", "none.html"))
		}
	}))
	t.Cleanup(srv.Close)
	d := bundledDef(t, "1337x")
	d.RequestDelay = 0 // the site asks for 3 s between pages; the fake doesn't
	e := New(d, "1337x", srv.URL, nil, &http.Client{Timeout: 5 * time.Second})
	e.Now = func() time.Time { return fixtureNow }
	rels, err := e.Search(context.Background(), newznab.Query{Type: "search", Q: "Northlight 2024", Categories: []int{2000}})
	if err != nil {
		t.Fatal(err)
	}
	if got := rec.list(); len(got) == 0 || !strings.HasPrefix(got[0], "/sort-search/Northlight+2024/time/desc/1/") {
		t.Errorf("asked %v", got)
	}
	if len(rels) != 3 {
		t.Fatalf("%d releases: %+v", len(rels), rels)
	}
	for i, want := range []struct {
		title   string
		size    string
		seeders int
	}{
		{"Northlight.2024.1080p.BluRay.REMUX.AVC.DTS HD.MA.7.1-GRP", "21.4 GB", 29},
		{"Northlight.2024.2160p.WEB-DL.DDP5.1.H.265-FLUX", "44.4 GB", 1137},
		{"Northlight.2024.720p.WEB-DL.x264-NTb", "812.5 MB", 35}, // a no-break space before the unit
	} {
		r := rels[i]
		if r.Title != want.title || r.Size != ParseSize(want.size) || r.Seeders != want.seeders {
			t.Errorf("release %d: %q, %d bytes, %d seeders; want %q, %s (%d bytes), %d seeders",
				i, r.Title, r.Size, r.Seeders, want.title, want.size, ParseSize(want.size), want.seeders)
		}
	}
	if gb := float64(rels[0].Size) / (1 << 30); gb < 21.39 || gb > 21.41 {
		t.Errorf("the Remux reads as %.2f GB, want 21.4", gb)
	}
	// The download block reads the magnet from the details page.
	_, _, magnet, err := e.Download(context.Background(), rels[0].Link)
	if err != nil || !strings.HasPrefix(magnet, "magnet:?xt=urn:btih:cccc000000000000000000000000000000000011") {
		t.Errorf("download: %q %v", magnet, err)
	}
}
