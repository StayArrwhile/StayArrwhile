package app_test

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
)

// TestShareLimitRemovalIsWarned is item 113: qBittorrent's share limit
// removed finished torrents and their files 5 minutes into seeding, before
// nine 2160p imports had finished, and one episode's files were gone. The
// client's Test and System health now say so, and what to change.
func TestShareLimitRemovalIsWarned(t *testing.T) {
	t.Parallel()
	w := newFilmWorld(t, nil, nil)
	w.qbit.Configure(func(q *testfakes.QBit) {
		q.ShareLimit = map[string]any{"max_seeding_time_enabled": true, "max_seeding_time": 5, "max_ratio_act": 3}
	})
	var clients []map[string]any
	expect(t, w.c.do("GET", "/api/v1/clients", nil, &clients), http.StatusOK)
	var test struct {
		Version  string
		Warnings []string
	}
	expect(t, w.c.do("POST", "/api/v1/clients/"+jsonNum(clients[0]["id"].(float64))+"/test", nil, &test), http.StatusOK)
	if len(test.Warnings) != 1 || !strings.Contains(test.Warnings[0], "after 5 minutes of seeding") || !strings.Contains(test.Warnings[0], "Stop torrent") {
		t.Fatalf("the client test's warnings = %v", test.Warnings)
	}
	var hs []map[string]any
	expect(t, w.c.do("POST", "/api/v1/system/health/run", nil, &hs), http.StatusOK)
	found := false
	for _, h := range hs {
		found = found || (h["kind"] == "client" && h["tone"] == "warn" && strings.Contains(h["detail"].(string), "removes finished torrents and their files"))
	}
	if !found {
		t.Fatalf("System health doesn't warn about the share limit: %v", hs)
	}
}

// TestSABCategoryCheckedBeforeSaving is audit C1-1's follow-up: the test
// a person runs before saving a SABnzbd checks its categories too, so a
// missing one is said before any grab is lost.
func TestSABCategoryCheckedBeforeSaving(t *testing.T) {
	t.Parallel()
	w := newFilmWorld(t, nil, nil)
	sab := testfakes.NewSAB("sab-api-key-1234", t.TempDir())
	t.Cleanup(sab.Close)
	sab.Cats = []string{"*", "movies", "tv", "audio", "software"}
	u, _ := url.Parse(sab.URL)
	port, _ := strconv.Atoi(u.Port())
	var p map[string]any
	resp := w.c.do("POST", "/api/v1/clients/test", map[string]any{"kind": "sabnzbd", "name": "SABnzbd", "host": u.Hostname(), "port": port,
		"secret": "sab-api-key-1234", "category": "stayarr-films", "tvCategory": "stayarr-tv", "enabled": true}, &p)
	if resp.StatusCode == http.StatusOK || !strings.Contains(p["detail"].(string), "no category") {
		t.Fatalf("the test before saving passed a SABnzbd without StayArrwhile's categories: %d %v", resp.StatusCode, p)
	}
}
