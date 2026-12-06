package cardigann

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/indexers/newznab"
)

// The owner's real indexers use three bundled Prowlarr definitions: YTS,
// The Pirate Bay and LimeTorrents. These run them unchanged against
// synthetic responses in the sites' shape (testdata/cardigann/fixtures/bundled),
// served by httptest; no real site is contacted.

func bundledDef(t *testing.T, id string) *Definition {
	t.Helper()
	d, ok := Load(shipped(t), "").Get(id)
	if !ok {
		t.Fatalf("bundled definition %s missing", id)
	}
	return d
}

func bundledFixture(t *testing.T, site, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(root, "fixtures", "bundled", site, name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

type recorder struct {
	mu   sync.Mutex
	reqs []string
}

func (r *recorder) add(req *http.Request) {
	r.mu.Lock()
	r.reqs = append(r.reqs, req.URL.RequestURI())
	r.mu.Unlock()
}

func (r *recorder) list() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.reqs...)
}

func TestBundledYTS(t *testing.T) {
	var rec recorder
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rec.add(r)
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/api/v2/list_movies.json" && r.URL.Query().Get("query_term") == "tt9100001" {
			_, _ = w.Write(bundledFixture(t, "yts", "list_movies.json"))
			return
		}
		_, _ = w.Write(bundledFixture(t, "yts", "none.json"))
	}))
	t.Cleanup(srv.Close)
	d := bundledDef(t, "yts")
	e := New(d, "YTS", srv.URL, map[string]string{"apiurl": srv.Listener.Addr().String()}, srv.Client())
	e.Now = func() time.Time { return fixtureNow }
	rels, err := e.Search(context.Background(), newznab.Query{Type: "movie", IMDbID: "tt9100001", Categories: []int{2000}})
	if err != nil {
		t.Fatal(err)
	}
	if len(rels) != 2 {
		t.Fatalf("%d releases: %+v", len(rels), rels)
	}
	if got := rec.list()[0]; !strings.HasPrefix(got, "/api/v2/list_movies.json?") || !strings.Contains(got, "query_term=tt9100001") {
		t.Errorf("asked %s", got)
	}
	r := rels[1]
	if r.Title != "Northlight (2024) 2160p WEBRip 5.1 10Bit x265 -YTS" || r.IMDbID != "tt9100001" || r.Size != 5690831667 ||
		r.Seeders != 95 || r.InfoHash != "aaaa000000000000000000000000000000000002" || r.DownloadVol != 0 ||
		!strings.HasPrefix(r.InfoURL, srv.URL+"/movies/northlight-2024") || r.PublishDate.Unix() != 1795165200 {
		t.Errorf("release %+v", r)
	}
	if len(r.Categories) == 0 || r.Categories[0] != 2045 {
		t.Errorf("2160p maps to Movies/UHD: %v", r.Categories)
	}
	if rels, err := e.Search(context.Background(), newznab.Query{Type: "search", Q: "nothing"}); err != nil || len(rels) != 0 {
		t.Errorf("movie_count 0: %v %v", rels, err)
	}
}

func TestBundledThePirateBay(t *testing.T) {
	var rec recorder
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rec.add(r)
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/q.php" && r.URL.Query().Get("q") == "kestrel.2024" {
			_, _ = w.Write(bundledFixture(t, "thepiratebay", "q.json"))
			return
		}
		_, _ = w.Write(bundledFixture(t, "thepiratebay", "none.json"))
	}))
	t.Cleanup(srv.Close)
	d := bundledDef(t, "thepiratebay")
	e := New(d, "The Pirate Bay", srv.URL, map[string]string{"apiurl": srv.Listener.Addr().String()}, srv.Client())
	e.Now = func() time.Time { return fixtureNow }
	rels, err := e.Search(context.Background(), newznab.Query{Type: "search", Q: "Kestrel 2024", Categories: []int{2000, 5000}})
	if err != nil {
		t.Fatal(err)
	}
	got := rec.list()[0]
	if !strings.HasPrefix(got, "/q.php?q=kestrel.2024&cat=") {
		t.Errorf("asked %s (the definition lower-cases keywords and joins words with dots)", got)
	}
	if len(rels) != 2 {
		t.Fatalf("%d releases: %+v", len(rels), rels)
	}
	if rels[0].Title != "Kestrel.2024.2160p.BluRay.REMUX.HEVC.DTS-HD.MA.7.1-FGT" || rels[0].IMDbID != "tt9100003" ||
		!strings.HasPrefix(rels[0].MagnetURL, "magnet:?xt=urn:btih:cccc000000000000000000000000000000000001") ||
		rels[0].InfoURL != srv.URL+"/description.php?id=5501" || rels[0].Seeders != 30 {
		t.Errorf("release 0 %+v", rels[0])
	}
	// "Season 1 Complete" becomes S01, and "- GRP" becomes "-GRP".
	if rels[1].Title != "Kestrel 2024 S01 1080p -GRP" {
		t.Errorf("title filters: %q", rels[1].Title)
	}
	if rels, err := e.Search(context.Background(), newznab.Query{Type: "search", Q: "nothing here"}); err != nil || len(rels) != 0 {
		t.Errorf("the no-results row: %v %v", rels, err)
	}
}

func TestBundledLimeTorrents(t *testing.T) {
	var rec recorder
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rec.add(r)
		w.Header().Set("Content-Type", "text/html")
		switch {
		case strings.HasPrefix(r.URL.Path, "/search/all/"), r.URL.Path == "/latest100":
			_, _ = w.Write(bundledFixture(t, "limetorrents", "search.html"))
		case strings.HasSuffix(r.URL.Path, "-torrent-31337.html"):
			_, _ = w.Write(bundledFixture(t, "limetorrents", "details.html"))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	d := bundledDef(t, "limetorrents")
	e := New(d, "LimeTorrents", srv.URL, nil, &http.Client{Timeout: 5 * time.Second})
	e.Now = func() time.Time { return fixtureNow }
	rels, err := e.Search(context.Background(), newznab.Query{Type: "search", Q: "Wren 2025"})
	if err != nil {
		t.Fatal(err)
	}
	if got := rec.list()[0]; got != "/search/all/Wren+2025/date/1/" {
		t.Errorf("asked %s", got)
	}
	if len(rels) != 2 {
		t.Fatalf("%d releases: %+v", len(rels), rels)
	}
	w := rels[0]
	if w.Title != "Wren 2025 1080p WEB DL DDP5 1 H 264 NTb" || w.Size != ParseSize("6.1 GB") || w.Seeders != 15 || w.Peers != 17 ||
		w.PublishDate != fixtureNow.Add(-72*time.Hour) {
		t.Errorf("release %+v", w)
	}
	if len(w.Categories) == 0 || w.Categories[0]/1000 != 2 {
		t.Errorf("\"in Movies\" maps to a film category: %v", w.Categories)
	}
	if len(rels[1].Categories) == 0 || rels[1].Categories[0]/1000 != 5 {
		t.Errorf("\"in TV shows\" maps to a TV category: %v", rels[1].Categories)
	}
	// The download block reads the magnet from the details page (the default primary link).
	_, _, magnet, err := e.Download(context.Background(), w.Link)
	if err != nil || magnet != "magnet:?xt=urn:btih:bbbb000000000000000000000000000000000001&dn=Wren" {
		t.Errorf("download: %q %v", magnet, err)
	}
}

// The Pirate Bay's "Filter by Uploader" setting keeps that uploader's rows.
func TestBundledThePirateBayUploader(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(bundledFixture(t, "thepiratebay", "q.json"))
	}))
	t.Cleanup(srv.Close)
	e := New(bundledDef(t, "thepiratebay"), "The Pirate Bay", srv.URL,
		map[string]string{"apiurl": srv.Listener.Addr().String(), "uploader": "fgt"}, srv.Client())
	rels, err := e.Search(context.Background(), newznab.Query{Type: "search", Q: "kestrel"})
	if err != nil || len(rels) != 1 || !strings.HasPrefix(rels[0].Title, "Kestrel.2024.2160p") {
		t.Fatalf("uploader filter: %v %+v", err, rels)
	}
}
