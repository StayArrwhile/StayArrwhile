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

// Every popular public site with a page in testdata, through its bundled
// definition unchanged: each film or TV release reads as the site shows it,
// never as a few bytes or kilobytes, which would slip past every size rule.
// Only a row the page gives no size for is unknown (EZTV's, where the
// definition's default stands in). The size field's raw words come with
// each release, for the log.
func TestBundledSitesReadTheirSizes(t *testing.T) {
	const minVideo = 1 << 20 // indexers.MinVideoSize
	standIn := map[string]bool{"eztv/Undertow S01E02 2160p WEB H265-FLUX": true}
	for _, c := range []struct {
		id, fixture string
		tls         bool
		apiurl      bool
		query       newznab.Query
		page        func(r *http.Request) string // the fixture page for a request ("" for none)
	}{
		{id: "1337x", fixture: "1337x", query: newznab.Query{Type: "search", Q: "Northlight 2024"},
			page: func(r *http.Request) string {
				if strings.Contains(r.URL.Path, "/Northlight+2024/") && strings.HasSuffix(r.URL.Path, "/1/") {
					return "search.html"
				}
				return "none.html"
			}},
		{id: "kickasstorrents-to", fixture: "kickasstorrents-to", query: newznab.Query{Type: "search", Q: "Northlight 2024"},
			page: func(r *http.Request) string {
				if r.URL.Query().Get("q") == "Northlight 2024" && !strings.Contains(r.URL.RawQuery, "page=") {
					return "search.html"
				}
				return "none.html"
			}},
		{id: "limetorrents", fixture: "limetorrents", query: newznab.Query{Type: "search", Q: "Wren 2025"},
			page: func(r *http.Request) string {
				if strings.HasPrefix(r.URL.Path, "/search/all/") {
					return "search.html"
				}
				return ""
			}},
		{id: "thepiratebay", fixture: "thepiratebay", tls: true, apiurl: true, query: newznab.Query{Type: "search", Q: "Kestrel 2024", Categories: []int{2000, 5000}},
			page: func(r *http.Request) string {
				if r.URL.Path == "/q.php" && r.URL.Query().Get("q") == "kestrel.2024" {
					return "q.json"
				}
				return "none.json"
			}},
		{id: "yts", fixture: "yts", tls: true, apiurl: true, query: newznab.Query{Type: "movie", IMDbID: "tt9100001", Categories: []int{2000}},
			page: func(r *http.Request) string {
				if r.URL.Query().Get("query_term") == "tt9100001" {
					return "list_movies.json"
				}
				return "none.json"
			}},
		{id: "ext-to", fixture: "ext-to", tls: true, query: newznab.Query{Type: "movie", Q: "Northlight 2024", Categories: []int{2000, 5000}},
			page: func(r *http.Request) string {
				if r.URL.Path == "/search/" && strings.EqualFold(r.URL.Query().Get("q"), "Northlight 2024") {
					return "search.html"
				}
				return "none.html"
			}},
		{id: "eztv", fixture: "eztv", query: newznab.Query{Type: "search", Q: "Undertow"},
			page: func(*http.Request) string { return "search.html" }},
	} {
		t.Run(c.id, func(t *testing.T) {
			t.Parallel()
			h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				name := c.page(r)
				if name == "" {
					http.NotFound(w, r)
					return
				}
				w.Header().Set("Content-Type", map[bool]string{true: "application/json", false: "text/html"}[strings.HasSuffix(name, ".json")])
				_, _ = w.Write(bundledFixture(t, c.fixture, name))
			})
			srv := httptest.NewServer(h)
			client := &http.Client{Timeout: 5 * time.Second}
			if c.tls {
				srv.Close()
				srv = httptest.NewTLSServer(h)
				client = srv.Client()
			}
			t.Cleanup(srv.Close)
			d := bundledDef(t, c.id)
			d.RequestDelay = 0
			settings := map[string]string{}
			if c.apiurl {
				settings["apiurl"] = srv.Listener.Addr().String()
			}
			base := srv.URL
			if c.id == "ext-to" {
				base += "/"
			}
			e := New(d, c.id, base, settings, client)
			e.Now = func() time.Time { return fixtureNow }
			rels, err := e.Search(context.Background(), c.query)
			if err != nil {
				t.Fatal(err)
			}
			video := 0
			for _, r := range rels {
				isVideo := false
				for _, cat := range r.Categories {
					isVideo = isVideo || cat/1000 == 2 || cat/1000 == 5
				}
				if !isVideo {
					continue
				}
				video++
				switch {
				case standIn[c.id+"/"+r.Title]:
					if r.Size != 0 || !r.SizeStandIn {
						t.Errorf("%q: %d bytes from %q, want unknown (the definition's stand-in)", r.Title, r.Size, r.SizeText)
					}
				case r.Size < minVideo:
					t.Errorf("%q reads as %d bytes from %q", r.Title, r.Size, r.SizeText)
				}
			}
			if video == 0 {
				t.Fatalf("no film or TV release among %d: %+v", len(rels), rels)
			}
		})
	}
}
