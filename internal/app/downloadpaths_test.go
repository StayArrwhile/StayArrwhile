package app_test

import (
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
)

// reportAs makes the fake qBittorrent report the folder hidden as remote
// (a path StayArrwhile can't see, like the owner's C:\…\TORRENTS on
// Windows), and every other folder as it is.
func reportAs(hidden, remote string) func(string) string {
	return func(dir string) string {
		if rel, err := filepath.Rel(hidden, dir); err == nil && !strings.HasPrefix(rel, "..") {
			if rel == "." {
				return remote
			}
			return remote + "/" + filepath.ToSlash(rel)
		}
		return dir
	}
}

type queueView struct {
	Items []struct {
		ID      int64
		Status  string
		Note    string
		Blocked *struct {
			Code, Title, Detail string
			Choices             []struct{ Action, Label string }
		}
	}
}

// TestTryAgainAsksTheClient is field notes item 13: a download blocked on a
// path StayArrwhile can't see stays blocked with the old path even after
// qBittorrent moved the files. The stored path must follow the client
// while the download is blocked, and Try again must ask the client where
// the files are now.
func TestTryAgainAsksTheClient(t *testing.T) {
	w := newFilmWorld(t, northlightReleases[:1], nil)
	t.Parallel()
	hidden := filepath.Join(t.TempDir(), "complete")
	w.qbit.Configure(func(q *testfakes.QBit) {
		q.SaveDir = hidden
		q.ReportPath = reportAs(hidden, "/srv/qbittorrent/complete")
	})

	var film map[string]any
	expect(t, w.c.do("POST", "/api/v1/films", map[string]any{"tmdbId": 812001, "profileId": w.profiles["Any"], "monitored": true, "search": true}, &film), http.StatusCreated)
	id := jsonNum(film["id"].(float64))

	var q queueView
	waitFor(t, "the import to block on the path it can't see", 15*time.Second, func() bool {
		w.c.do("GET", "/api/v1/queue", nil, &q)
		return len(q.Items) == 1 && q.Items[0].Status == "blocked"
	})
	if b := q.Items[0].Blocked; b == nil || b.Code != "path_missing" || !strings.Contains(b.Detail, "/srv/qbittorrent/complete") {
		t.Fatalf("blocked = %+v", b)
	}
	dl := jsonNum(float64(q.Items[0].ID))

	// The owner moves the torrent somewhere StayArrwhile can see.
	w.qbit.SetLocation(northlightReleases[0].Title, w.downloads)

	// While it is still blocked, the stored path follows the client:
	// Inspect lists the files where they are now.
	waitFor(t, "Inspect to find the files in their new place", 10*time.Second, func() bool {
		return w.c.do("GET", "/api/v1/queue/"+dl+"/files", nil, nil).StatusCode == http.StatusOK
	})
	var files []map[string]any
	expect(t, w.c.do("GET", "/api/v1/queue/"+dl+"/files", nil, &files), http.StatusOK)
	if len(files) == 0 || !strings.HasSuffix(files[0]["name"].(string), ".mkv") {
		t.Fatalf("files = %v", files)
	}

	// Try again imports from where the files are now.
	expect(t, w.c.do("POST", "/api/v1/queue/"+dl+"/resolve", map[string]string{"action": "retry"}, nil), http.StatusAccepted)
	waitFor(t, "the film on disk", 15*time.Second, func() bool {
		w.c.do("GET", "/api/v1/films/"+id, nil, &film)
		return film["state"] == "ondisk"
	})
}
