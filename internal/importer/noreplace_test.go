package importer

import (
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/clock"
	"github.com/stayarrwhile/stayarrwhile/internal/settings"
)

// An import checks that nothing is at a file's destination, then renames
// its staged file there. A file that arrived in between (another program
// on the share) was overwritten: rename replaces. The importer's moves now
// refuse instead, so the import stops with the file that arrived kept, and
// the download's file kept too.
func TestAnImportNeverReplacesAFileThatArrivesAtItsDestination(t *testing.T) {
	for _, c := range []struct {
		protocol string
		mm       settings.MediaManagement
	}{
		{"torrent", settings.MediaManagement{Hardlinks: true}},
		{"usenet", settings.MediaManagement{}},
	} {
		t.Run(c.protocol, func(t *testing.T) {
			dir := t.TempDir()
			dl := filepath.Join(dir, "downloads", "Northlight.2024.1080p.WEB-DL", "Northlight.2024.1080p.WEB-DL.mkv")
			oldFile(t, dl)
			folder := filepath.Join(dir, "films", "Northlight (2024)")
			if err := os.MkdirAll(folder, 0o755); err != nil {
				t.Fatal(err)
			}
			dest := filepath.Join(folder, "Northlight (2024).mkv")
			im := &Importer{Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
			im.defaults() // the real moves
			real := im.Rename
			im.Rename = func(from, to string) error {
				if to == dest {
					// Arrives after the check, before the move.
					if err := os.WriteFile(dest, []byte("theirs"), 0o644); err != nil {
						t.Fatal(err)
					}
				}
				return real(from, to)
			}
			st, err := im.stage(dl, dest, c.protocol, c.mm, nil)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := im.commit(st, dest, folder, nil, c.mm, false); err == nil {
				t.Fatal("the import said it placed its file over another")
			}
			if b, _ := os.ReadFile(dest); string(b) != "theirs" {
				t.Errorf("the file that arrived was replaced: %q", b)
			}
			if b, err := os.ReadFile(dl); err != nil || !strings.HasPrefix(string(b), "video ") {
				t.Errorf("the download's file: %q %v", b, err)
			}
			entries, _ := os.ReadDir(folder)
			if len(entries) != 1 {
				t.Errorf("left in the film's folder: %v", entries)
			}
		})
	}
}

// Recycling never lands on a file already in the bin: a name taken since
// the check gets another.
func TestRecyclingNeverReplacesWhatIsInTheBin(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "_recycle")
	folder := filepath.Join(dir, "films", "Northlight (2024)")
	old := filepath.Join(folder, "Northlight (2024).mkv")
	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(old, []byte("old copy"), 0o644); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 11, 20, 10, 58, 0, 0, time.UTC)
	im := &Importer{Log: slog.New(slog.NewTextHandler(io.Discard, nil)), Clock: clock.NewFake(now)}
	im.defaults()
	inBin := filepath.Join(bin, "Northlight (2024)")
	// One recycled earlier, and one recycled in the same second.
	for _, n := range []string{"Northlight (2024).mkv", "Northlight (2024).20261120-105800.mkv"} {
		if err := os.MkdirAll(inBin, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(inBin, n), []byte("earlier "+n), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	real := im.Rename
	im.Rename = func(from, to string) error {
		if strings.HasSuffix(to, ".20261120-105800.mkv") {
			// The timestamped name is taken too, as the check saw it free.
			_ = os.WriteFile(to, []byte("raced"), 0o644)
		}
		return real(from, to)
	}
	_ = os.Remove(filepath.Join(inBin, "Northlight (2024).20261120-105800.mkv"))
	to, err := im.recycle(settings.MediaManagement{RecycleBin: filepath.ToSlash(bin)}, folder, old)
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(filepath.FromSlash(to)) != "Northlight (2024).20261120-105800.2.mkv" {
		t.Errorf("recycled as %s", to)
	}
	for n, want := range map[string]string{
		"Northlight (2024).mkv":                   "earlier Northlight (2024).mkv",
		"Northlight (2024).20261120-105800.mkv":   "raced",
		"Northlight (2024).20261120-105800.2.mkv": "old copy",
	} {
		if b, _ := os.ReadFile(filepath.Join(inBin, n)); string(b) != want {
			t.Errorf("%s: %q, want %q", n, b, want)
		}
	}
}
