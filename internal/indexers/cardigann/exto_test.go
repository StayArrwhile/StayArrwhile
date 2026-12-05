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

// TestOwnExtTo is field notes item 63: EXT (ext.to), which neither
// Prowlarr/Indexers nor Jackett has, as StayArrwhile's own definition. It
// runs against synthetic pages in the site's published structure
// (testdata/cardigann/fixtures/bundled/ext-to), never the live site.
func TestOwnExtTo(t *testing.T) {
	d := bundledDef(t, "ext-to")
	if d.Name != "EXT" || d.Type != "public" || !d.FlareSolverr || d.Login != nil || d.Source != "bundled" ||
		!strings.Contains(d.Description, "needs FlareSolverr") {
		t.Fatalf("definition = %+v", d)
	}
	var rec recorder
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rec.add(r)
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if r.URL.Path == "/search/" && strings.EqualFold(r.URL.Query().Get("q"), "Northlight 2024") {
			_, _ = w.Write(bundledFixture(t, "ext-to", "search.html"))
			return
		}
		_, _ = w.Write(bundledFixture(t, "ext-to", "none.html"))
	}))
	t.Cleanup(srv.Close)
	e := New(d, "EXT", srv.URL+"/", map[string]string{}, srv.Client())
	e.Now = func() time.Time { return fixtureNow }
	ctx := context.Background()
	rels, err := e.Search(ctx, newznab.Query{Type: "movie", Q: "Northlight 2024", Categories: []int{2000, 5000}})
	if err != nil {
		t.Fatal(err)
	}
	if got := rec.list()[0]; !strings.HasPrefix(got, "/search/?") || !strings.Contains(got, "q=Northlight") {
		t.Errorf("asked %s", got)
	}
	if len(rels) != 3 {
		t.Fatalf("%d releases: %+v", len(rels), rels)
	}
	byTitle := map[string]newznab.Release{}
	for _, r := range rels {
		byTitle[r.Title] = r
	}
	r := byTitle["Northlight 2024 1080p BluRay x264-SPARKS"]
	if r.Size != 13314398618 || r.Seeders != 1204 || r.Peers != 1204+87 ||
		r.InfoHash != "aaaa0000000000000000000000000000000e0001" ||
		!strings.HasPrefix(r.MagnetURL, "magnet:?xt=urn:btih:aaaa0000000000000000000000000000000e0001&dn=") ||
		r.InfoURL != srv.URL+"/northlight-2024-1080p-bluray-x264-sparks-900001/" ||
		r.Link != r.MagnetURL ||
		!r.PublishDate.Equal(fixtureNow.Add(-5*24*time.Hour)) || r.DownloadVol != 0 || r.UploadVol != 1 {
		t.Errorf("release %+v", r)
	}
	if len(r.Categories) == 0 || r.Categories[0] != 2000 {
		t.Errorf("a film maps to Movies: %v", r.Categories)
	}
	uhd := byTitle["Northlight 2024 2160p WEB-DL DDP5 1 H 265-FLUX"]
	if uhd.Size != 858762772 || uhd.Seeders != 60 || uhd.Peers != 64 ||
		!uhd.PublishDate.Equal(fixtureNow.Add(-2*time.Hour)) || uhd.InfoURL != "https://ext.to/northlight-2024-2160p-web-dl-ddp5-1-h-265-flux-900002/" {
		t.Errorf("release %+v", uhd)
	}
	ep := byTitle["Undertow S02E03 1080p WEB H264-HARBOUR"]
	if len(ep.Categories) == 0 || ep.Categories[0] != 5000 {
		t.Errorf("an episode maps to TV: %+v", ep)
	}
	// Nothing found: no rows, no error.
	if rels, err := e.Search(ctx, newznab.Query{Type: "search", Q: "nothing at all"}); err != nil || len(rels) != 0 {
		t.Errorf("no results: %v %v", rels, err)
	}
	// The test with no keywords reads the latest list.
	if _, err := e.Test(ctx); err != nil {
		t.Logf("test against an empty latest page: %v", err)
	}
	if got := rec.list(); !strings.HasPrefix(got[len(got)-1], "/latest/") {
		t.Errorf("the keywordless test asked %s", got[len(got)-1])
	}
}
