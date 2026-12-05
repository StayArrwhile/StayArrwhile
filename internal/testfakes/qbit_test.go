package testfakes

import (
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// TestQBitBigFinishDoesntBlock is field notes item 85: finishing a torrent
// wrote every byte while the fake held its lock, so with real sizes (the
// showcase's 15 GB re-grabs) every other call waited minutes. A big file is
// now written in an instant (its first 64 KB, then its length), and
// outside the lock; other calls see it at 99.9% meanwhile.
func TestQBitBigFinishDoesntBlock(t *testing.T) {
	dir := t.TempDir()
	q := NewQBit("admin", "pass", dir)
	t.Cleanup(q.Close)
	q.Step = 1 // finished on the first poll
	const size = 3 << 30
	// The content hook stands in for a slow write: it holds the first poll
	// while a second one comes in.
	hold := make(chan struct{})
	entered := make(chan struct{})
	var once sync.Once
	q.Content = func(name, p string) []byte {
		once.Do(func() { close(entered); <-hold })
		return nil
	}
	q.mu.Lock()
	q.jobs = append(q.jobs, &job{id: "abc123", name: "Big.Film.2026.2160p.WEB-DL", files: []TorrentFile{{Size: size}}, size: size,
		save: dir, dir: dir, moveLeft: -1})
	q.mu.Unlock()

	hc := &http.Client{Timeout: 10 * time.Second}
	res, err := hc.PostForm(q.URL+"/api/v2/auth/login", url.Values{"username": {"admin"}, "password": {"pass"}})
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	cookie := res.Cookies()[0]
	info := func() string {
		req, _ := http.NewRequest(http.MethodGet, q.URL+"/api/v2/torrents/info", nil)
		req.AddCookie(cookie)
		r, err := hc.Do(req)
		if err != nil {
			t.Error(err)
			return ""
		}
		defer r.Body.Close()
		b := new(strings.Builder)
		_, _ = io.Copy(b, r.Body)
		return b.String()
	}
	first := make(chan string, 1)
	go func() { first <- info() }()
	<-entered
	start := time.Now()
	second := info()
	if took := time.Since(start); took > 2*time.Second {
		t.Errorf("a call while the finished torrent was written took %s", took)
	}
	if !strings.Contains(second, `"progress":0.999`) || strings.Contains(second, `"state":"uploading"`) {
		t.Errorf("while writing, the torrent reads %s", second)
	}
	close(hold)
	if got := <-first; !strings.Contains(got, `"state":"uploading"`) {
		t.Errorf("the finishing poll: %s", got)
	}
	st, err := os.Stat(filepath.Join(dir, "Big.Film.2026.2160p.WEB-DL"))
	if err != nil || st.Size() != size {
		t.Fatalf("the big file: %v, %v", st, err)
	}
}

// TestQBitReportsAOneFileTorrentByItsFile is D-4's leftover (F35 stage 2,
// strict fakes): qBittorrent's TorrentImpl::contentPath (release-5.0.0)
// is a one-file torrent's file even when it sits in a folder
// (Name/Name.mkv), the root folder for more files, and the storage
// location itself for a flat torrent. The fake reported the folder for the
// one file in a folder, kinder than the real thing.
func TestQBitReportsAOneFileTorrentByItsFile(t *testing.T) {
	dir := t.TempDir()
	q := NewQBit("admin", "pass", dir)
	t.Cleanup(q.Close)
	q.Step = 1
	q.mu.Lock()
	q.jobs = append(q.jobs,
		&job{id: "a1", name: "Glass.Harbour.2025.1080p", files: []TorrentFile{{Path: "Glass.Harbour.2025.1080p.mkv", Size: 1 << 10}}, save: dir, dir: dir, moveLeft: -1},
		&job{id: "b2", name: "Northlight.2024.1080p.mkv", files: []TorrentFile{{Size: 1 << 10}}, save: dir, dir: dir, moveLeft: -1},
		&job{id: "c3", name: "Undertow.S01.1080p", files: []TorrentFile{{Path: "Undertow.S01E01.mkv", Size: 1 << 10}, {Path: "Undertow.S01E02.mkv", Size: 1 << 10}},
			save: dir, dir: dir, moveLeft: -1},
		&job{id: "d4", name: "Saltmarsh.2026.1080p", files: []TorrentFile{{Path: "Saltmarsh.2026.1080p.mkv", Size: 1 << 10}, {Path: "sample.mkv", Size: 1 << 8}},
			save: dir, dir: dir, moveLeft: -1, flat: true},
	)
	q.mu.Unlock()

	hc := &http.Client{Timeout: 10 * time.Second}
	res, err := hc.PostForm(q.URL+"/api/v2/auth/login", url.Values{"username": {"admin"}, "password": {"pass"}})
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	req, _ := http.NewRequest(http.MethodGet, q.URL+"/api/v2/torrents/info", nil)
	req.AddCookie(res.Cookies()[0])
	r, err := hc.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Body.Close()
	var list []struct {
		Hash        string `json:"hash"`
		ContentPath string `json:"content_path"`
	}
	if err := json.NewDecoder(r.Body).Decode(&list); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"a1": filepath.Join(dir, "Glass.Harbour.2025.1080p", "Glass.Harbour.2025.1080p.mkv"), // one file in a folder: the file
		"b2": filepath.Join(dir, "Northlight.2024.1080p.mkv"),                                // a single-file torrent
		"c3": filepath.Join(dir, "Undertow.S01.1080p"),                                       // more files: the root folder
		"d4": dir,                                                                            // flat: the storage location
	}
	for _, tor := range list {
		if tor.ContentPath != want[tor.Hash] {
			t.Errorf("%s: content_path %s, want %s", tor.Hash, tor.ContentPath, want[tor.Hash])
		}
		if _, err := os.Stat(tor.ContentPath); err != nil {
			t.Errorf("%s: content_path %s isn't on disk: %v", tor.Hash, tor.ContentPath, err)
		}
	}
}
