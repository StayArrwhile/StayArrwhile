package downloads

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/downloads/client"
)

// TestBlockedAndGoneIsFailed is item 113 (and 157 D-5: every shape a
// download's files take, a folder or one file in a folder of its own, and
// every place they may be: gone, there, or out of sight): a download blocked in Needs you
// whose torrent the client removed, files and all (its share limit), could
// never be imported and held its title for good. Once it has waited half
// an hour for a person it is failed, which searches the title again. One
// whose files are still there, or that was blocked just now, waits.
func TestBlockedAndGoneIsFailed(t *testing.T) {
	ctx := context.Background()
	present := t.TempDir()
	presentFile := filepath.Join(present, "Northlight.2024.1080p.mkv")
	if err := os.WriteFile(presentFile, []byte("video"), 0o644); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name, path string
		age        time.Duration
		want       string
	}{
		{"gone for long enough", filepath.ToSlash(filepath.Join(t.TempDir(), "gone")), time.Hour, "failed"},
		// Item 157 D-5: one file in a folder of its own, named by the file;
		// its folder went with it, the category folder is left.
		{"one file in a folder, folder and all", filepath.ToSlash(filepath.Join(t.TempDir(), "Northlight.2024.1080p", "Northlight.2024.1080p.mkv")), time.Hour, "failed"},
		{"blocked just now", filepath.ToSlash(filepath.Join(t.TempDir(), "gone")), time.Minute, "blocked"},
		{"files still there", filepath.ToSlash(present), time.Hour, "blocked"},
		{"one file still there", filepath.ToSlash(presentFile), time.Hour, "blocked"},
		{"a folder it can't see at all", "/srv/qbittorrent/complete/Northlight.2024.1080p", time.Hour, "blocked"},
		{"one file in a folder it can't see at all", "/srv/qbittorrent/complete/Northlight.2024.1080p/Northlight.2024.1080p.mkv", time.Hour, "blocked"},
		{"a folder next to a volume's root", "/Northlight.2024.1080p/Northlight.2024.1080p.mkv", time.Hour, "blocked"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s, cfg, _ := statusWorld(t, "blocked")
			at := s.Clock.Now().Add(-c.age).UnixMilli()
			if _, err := s.DB.SQL.ExecContext(ctx, "UPDATE downloads SET output_path = ?, updated_at = ?", c.path, at); err != nil {
				t.Fatal(err)
			}
			d, err := s.DB.Q.GetDownload(ctx, 1)
			if err != nil {
				t.Fatal(err)
			}
			changed := s.trackFrom(ctx, cfg, d, client.Item{}, false, d.Status)
			if got := statusOf(t, s); got != c.want || changed != (c.want == "failed") {
				t.Fatalf("status = %s (changed %v), want %s", got, changed, c.want)
			}
			if c.want == "failed" {
				d, _ = s.DB.Q.GetDownload(ctx, 1)
				if d.Error != "qBittorrent no longer has this download and its files are gone." {
					t.Fatalf("error = %q", d.Error)
				}
			}
		})
	}
	if _, err := os.Stat(present); err != nil {
		t.Fatal(err)
	}
}
