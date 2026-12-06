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

// kickasstorrents.to's size cell, in the shape the site's own pages have
// (a front page archived 22 Nov 2026, a results page from 2019): the size
// on its own, padded with spaces, after a data-size attribute; a no-break
// space before the unit, or the unit in a span of its own, read the same.
func TestBundledKickassReadsTheSizeCell(t *testing.T) {
	var rec recorder
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rec.add(r)
		w.Header().Set("Content-Type", "text/html")
		if r.URL.Path == "/search/" && r.URL.Query().Get("q") == "Northlight 2024" {
			_, _ = w.Write(bundledFixture(t, "kickasstorrents-to", "search.html"))
			return
		}
		_, _ = w.Write(bundledFixture(t, "kickasstorrents-to", "none.html"))
	}))
	t.Cleanup(srv.Close)
	d := bundledDef(t, "kickasstorrents-to")
	d.RequestDelay = 0
	e := New(d, "kickasstorrents.to", srv.URL, nil, &http.Client{Timeout: 5 * time.Second})
	e.Now = func() time.Time { return fixtureNow }
	rels, err := e.Search(context.Background(), newznab.Query{Type: "search", Q: "Northlight 2024", Categories: []int{2000}})
	if err != nil {
		t.Fatal(err)
	}
	if got := rec.list(); len(got) == 0 || !strings.HasPrefix(got[0], "/search/?q=Northlight") {
		t.Errorf("asked %v", got)
	}
	want := map[string]string{
		"Northlight 2024 1080p BluRay x264-SPARKS":       "12.4 GB",
		"Northlight 2024 2160p WEB-DL DDP5 1 H 265-FLUX": "44.4 GB",
		"Northlight 2024 720p WEB-DL x264-NTb":           "812.5 MB",
	}
	if len(rels) != len(want) {
		t.Fatalf("%d releases: %+v", len(rels), rels)
	}
	for _, r := range rels {
		if size, ok := want[r.Title]; !ok || r.Size != ParseSize(size) || r.Seeders == 0 || !strings.HasPrefix(r.Link, "magnet:?xt=urn:btih:dddd") {
			t.Errorf("%q: %d bytes, %d seeders, %q; want %s", r.Title, r.Size, r.Seeders, r.Link, size)
		}
		if len(r.Categories) == 0 || r.Categories[0]/1000 != 2 {
			t.Errorf("%q: categories %v, want a film category", r.Title, r.Categories)
		}
	}
}

// About a hundred bundled definitions fill the size from a stand-in when
// the page gives none: a dozen sites. text "512 MB" for every release, EZTV.s and
// the NexusPHP sites' default "512 MB" for a row with no size cell. Read as
// a real size it passed every size rule for whatever the release weighs;
// it is unknown now (0), and a size the page gives is read as before.
func TestBundledStandInSizesAreUnknown(t *testing.T) {
	t.Run("EZTV's default, for a row with no size cell", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write(bundledFixture(t, "eztv", "search.html"))
		}))
		t.Cleanup(srv.Close)
		e := New(bundledDef(t, "eztv"), "EZTV", srv.URL, nil, &http.Client{Timeout: 5 * time.Second})
		e.Now = func() time.Time { return fixtureNow }
		rels, err := e.Search(context.Background(), newznab.Query{Type: "search", Q: "Undertow"})
		if err != nil {
			t.Fatal(err)
		}
		got := map[string]newznab.Release{}
		for _, r := range rels {
			got[r.Title] = r
		}
		if r := got["Undertow S01E03 1080p WEB H264-NTb"]; r.Size != ParseSize("1.37 GB") {
			t.Errorf("the page's size: %d bytes (%+v)", r.Size, rels)
		}
		if r, ok := got["Undertow S01E02 2160p WEB H265-FLUX"]; !ok || r.Size != 0 || r.SizeText != "512 MB" || !r.SizeStandIn {
			t.Errorf("the default stood in: %d bytes from %q, want unknown (%+v)", r.Size, r.SizeText, rels)
		}
	})
	// The size texts of showRSS, MVGroup and a dozen more ("512 MB" for
	// every release), and one that stands in only when the page has no size.
	t.Run("a constant text", func(t *testing.T) {
		for _, c := range []struct {
			text, page string
			want       int64
		}{
			{`512 MB`, "", 0},
			{`{{ if .Result.size_get }}{{ .Result.size_get }}{{ else }}5GB{{ end }}`, "", 0},
			{`{{ if .Result.size_get }}{{ .Result.size_get }}{{ else }}5GB{{ end }}`, "21.4 GB", ParseSize("21.4 GB")},
		} {
			text := c.text
			e := New(&Definition{Search: Search{Fields: Fields{{Name: "size", SelectorBlock: SelectorBlock{Text: &text}}}}}, "x", "http://192.0.2.1/", nil, &http.Client{Timeout: time.Second})
			got, _, standIn := e.pageSize(strings.TrimSpace(mustRender(t, text, c.page)))
			if standIn != (c.want == 0) {
				t.Errorf("%q with %q on the page: stand-in %v", c.text, c.page, standIn)
			}
			if got != c.want {
				t.Errorf("%q with %q on the page: %d bytes, want %d", c.text, c.page, got, c.want)
			}
		}
	})
}

func mustRender(t *testing.T, text, page string) string {
	t.Helper()
	v, err := Render(text, map[string]any{"Result": map[string]any{"size_get": page}})
	if err != nil {
		t.Fatal(err)
	}
	return v
}
