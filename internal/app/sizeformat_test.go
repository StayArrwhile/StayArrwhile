package app_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
)

// A profile scored "Size: over 10 GB" at -10000 with a minimum score of 0,
// yet the missing search grabbed a 21.4 GB Remux and a 44.4 GB WEB-DL from
// 1337x, each with a score of 0. 1337x's size cell carries the seeders
// again ("21.4 GB<span class="seeds">29</span>"), and the size was read as
// 21 bytes: never over 10 GB. A quality size with no minimum (Radarr's own
// default, which an import from Radarr brings) lets a 21-byte Remux
// through; with one, every 1337x release of that quality was refused as
// too small instead. Here the install is set up as a person does it, in
// the screens' own JSON: the hand-made format from the format editor, the
// profile's scores, the quality size; then the scheduled missing search
// runs against 1337x's bundled definition on a page in the site's shape.
func TestASizeFormatRefusesA1337xReleaseOverItsSize(t *testing.T) {
	t.Parallel()
	w := newFilmWorld(t, nil, nil)

	// 1337x, unchanged but for its 3 s between pages, which the fake doesn't need.
	def, err := os.ReadFile("../../indexer-definitions/1337x.yml")
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(w.h.dir, "definitions")
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(def), "\nrequestDelay: 3\n") {
		t.Fatal("1337x's definition no longer asks for 3 s between pages; update this test")
	}
	def = []byte(strings.Replace(string(def), "\nrequestDelay: 3\n", "\nrequestDelay: 0\n", 1))
	if err := os.WriteFile(filepath.Join(dir, "1337x.yml"), def, 0o600); err != nil {
		t.Fatal(err)
	}
	expect(t, w.c.do("POST", "/api/v1/indexers/definitions/reload", nil, nil), http.StatusOK)
	// The fake qBittorrent takes .torrent files, so the details page offers
	// one by the definition's other download link (iTorrents), served here.
	site := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		p := r.URL.Path
		if id, ok := strings.CutPrefix(p, "/dl/"); ok {
			data, _ := testfakes.MakeTorrent("Northlight."+strings.TrimSuffix(id, "//itorrents.torrent"), []testfakes.TorrentFile{{Path: "Northlight.mkv", Size: 1 << 20}})
			rw.Header().Set("Content-Type", "application/x-bittorrent")
			_, _ = rw.Write(data)
			return
		}
		rw.Header().Set("Content-Type", "text/html")
		if id, ok := strings.CutPrefix(p, "/torrent/"); ok {
			id, _, _ = strings.Cut(id, "/")
			_, _ = fmt.Fprintf(rw, `<ul><li><a href="/dl/%s//itorrents.torrent">Torrent Download</a></li></ul>`, id)
			return
		}
		page := "none.html"
		if strings.HasSuffix(p, "/1/") && (strings.Contains(p, "Northlight") || strings.HasPrefix(p, "/cat/Movies/")) {
			page = "search.html"
		}
		_, _ = rw.Write(fixturePage(t, filepath.Join("bundled", "1337x"), page))
	}))
	t.Cleanup(site.Close)
	expect(t, w.c.do("POST", "/api/v1/indexers", map[string]any{
		"name": "1337x", "kind": "cardigann", "definitionId": "1337x", "url": site.URL, "priority": 25,
		"enabled": true, "enableRss": false, "enableSearch": true, "categories": []int{2000},
		"settings": map[string]string{"primarydownloadlink": "//itorrents."},
	}, nil), http.StatusCreated)

	// The format editor: New format, Add condition, Kind "Size (GB)",
	// Minimum 10, Save. Its JSON, as the editor sends it.
	var handMade map[string]any
	expect(t, w.c.do("POST", "/api/v1/custom-formats", map[string]any{
		"id": 0, "name": "Over 10 GB", "includeCustomFormatWhenRenaming": false,
		"specifications": []map[string]any{{"name": "Condition", "implementation": "SizeSpecification",
			"negate": false, "required": false, "value": "", "min": 10}},
	}, &handMade), http.StatusCreated)
	var formats []map[string]any
	expect(t, w.c.do("GET", "/api/v1/custom-formats", nil, &formats), http.StatusOK)
	sizeID := ""
	for _, f := range formats {
		if f["name"] == "Size: over 10 GB" {
			sizeID = fmt.Sprint(f["id"])
		}
	}
	if sizeID == "" {
		t.Fatalf("no default size format in %v", formats)
	}

	// The profile, edited on the Profiles screen: Remux-1080p and WEB 2160p
	// allowed, "Size: over 10 GB" at -10000, the hand-made one at 0,
	// minimum score 0, upgrade until score 0, minimum step 1.
	var profiles []map[string]any
	expect(t, w.c.do("GET", "/api/v1/profiles", nil, &profiles), http.StatusOK)
	var p map[string]any
	for _, x := range profiles {
		if x["name"] == "Best Quality" {
			p = x
		}
	}
	if p == nil {
		t.Fatal("no Best Quality profile")
	}
	for _, it := range p["items"].([]any) {
		if m := it.(map[string]any); m["name"] == "WEB 2160p" {
			m["allowed"] = true
		}
	}
	p["formatScores"] = map[string]int{sizeID: -10000}
	p["minFormatScore"], p["cutoffFormatScore"], p["minUpgradeFormatScore"] = 0, 0, 1
	expect(t, w.c.do("PUT", fmt.Sprintf("/api/v1/profiles/%v", p["id"]), p, nil), http.StatusOK)

	// Quality sizes: no minimum for Remux-1080p, so a release read as 21
	// bytes isn't refused as too small, as on the install that grabbed.
	var defs []map[string]any
	expect(t, w.c.do("GET", "/api/v1/quality-definitions?kind=film", nil, &defs), http.StatusOK)
	for _, d := range defs {
		if d["title"] == "Remux-1080p" {
			d["minSize"] = 0
			expect(t, w.c.do("PUT", "/api/v1/quality-definitions?kind=film", []map[string]any{d}, nil), http.StatusOK)
		}
	}

	var film map[string]any
	expect(t, w.c.do("POST", "/api/v1/films", map[string]any{"tmdbId": 812001, "profileId": p["id"], "monitored": true, "search": false}, &film), http.StatusCreated)
	id := int64(film["id"].(float64))

	runJob(t, w.c, "missing_search")
	var n int
	if err := w.h.app.DB.SQL.QueryRowContext(context.Background(), `SELECT COUNT(*) FROM downloads`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 || len(w.qbit.Added()) != 0 {
		t.Fatalf("grabbed %d (%v); a release over 10 GB scores -10000, below the minimum of 0", n, w.qbit.Added())
	}
	if note := filmNote(t, w, id); !strings.Contains(note, "Custom format score -10000 is below the profile minimum of 0") {
		t.Errorf("the search note says %q, want the score below the minimum", note)
	}

	// The release table reads the site's size, and both size formats match it.
	var res struct {
		Decisions []struct {
			Candidate struct {
				Title string `json:"title"`
				Size  int64  `json:"size"`
			} `json:"candidate"`
			Formats []struct {
				Name string `json:"name"`
			} `json:"formats"`
			Score int `json:"score"`
		} `json:"decisions"`
	}
	expect(t, w.c.do("GET", fmt.Sprintf("/api/v1/films/%d/releases", id), nil, &res), http.StatusOK)
	seen := 0
	for _, d := range res.Decisions {
		if !strings.Contains(d.Candidate.Title, "REMUX") && !strings.Contains(d.Candidate.Title, "2160p") {
			continue
		}
		seen++
		var names []string
		for _, f := range d.Formats {
			names = append(names, f.Name)
		}
		if gb := float64(d.Candidate.Size) / (1 << 30); gb < 21 || d.Score != -10000 ||
			!slices.Contains(names, "Size: over 10 GB") || !slices.Contains(names, "Over 10 GB") {
			t.Errorf("%s: %.1f GB, score %d, formats %v; want over 10 GB, -10000, both size formats", d.Candidate.Title, gb, d.Score, names)
		}
	}
	if seen != 2 {
		t.Errorf("%d of the two large releases in the table: %+v", seen, res.Decisions)
	}
}
