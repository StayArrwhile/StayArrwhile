package testfakes

import (
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

// The browser test of "Left in the download folder" has the fake client
// forget a torrent and keep its files, as qBittorrent's share limit does,
// and bring it back: /_fake/forget and /_fake/remember.
func TestQBitForgetsATorrentAndRemembersIt(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	q := NewQBit("admin", "pass", dir)
	t.Cleanup(q.Close)
	q.mu.Lock()
	q.jobs = append(q.jobs, &job{id: "f1", name: "Cormorant.Tally.2025.1080p", size: 1, save: dir, dir: dir, moveLeft: -1},
		&job{id: "f2", name: "Other.2025.1080p", size: 1, save: dir, dir: dir, moveLeft: -1})
	q.mu.Unlock()
	hc := &http.Client{Timeout: 10 * time.Second}
	res, err := hc.PostForm(q.URL+"/api/v2/auth/login", url.Values{"username": {"admin"}, "password": {"pass"}})
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	cookie := res.Cookies()[0]
	info := func() string {
		t.Helper()
		req, _ := http.NewRequest(http.MethodGet, q.URL+"/api/v2/torrents/info", nil)
		req.AddCookie(cookie)
		r, err := hc.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer r.Body.Close()
		b, _ := io.ReadAll(r.Body)
		return string(b)
	}
	post := func(path string) int {
		t.Helper()
		r, err := hc.Post(q.URL+path, "text/plain", nil)
		if err != nil {
			t.Fatal(err)
		}
		_ = r.Body.Close()
		return r.StatusCode
	}

	if code := post("/_fake/forget?name=Cormorant.Tally.2025.1080p"); code != http.StatusNoContent {
		t.Fatalf("forget: %d", code)
	}
	if s := info(); strings.Contains(s, "Cormorant") || !strings.Contains(s, "Other.2025") {
		t.Fatalf("after forget the client lists %s", s)
	}
	if q.RemovedWithData != nil {
		t.Errorf("forget removed files: %v", q.RemovedWithData)
	}
	if code := post("/_fake/forget?name=Nothing.Here"); code != http.StatusNotFound {
		t.Errorf("forgetting a torrent it doesn't have: %d, want 404", code)
	}
	post("/_fake/remember?name=Cormorant.Tally.2025.1080p")
	if s := info(); !strings.Contains(s, "Cormorant") {
		t.Fatalf("after remember the client lists %s", s)
	}
}
