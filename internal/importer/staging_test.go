package importer

import (
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/settings"
)

func stagingImporter() *Importer {
	return &Importer{
		Log:  slog.New(slog.NewTextHandler(io.Discard, nil)),
		Link: os.Link, Rename: os.Rename, Copy: copyVerified,
	}
}

// oldFile writes a download's file finished two hours ago.
func oldFile(t *testing.T, p string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("video "+filepath.Base(p)), 0o644); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-2 * time.Hour)
	if err := os.Chtimes(p, old, old); err != nil {
		t.Fatal(err)
	}
}

// TestCleanPartialsLeavesALiveImportAlone is audit R3-9 (field notes item
// 127): a staged hardlink or usenet move keeps the download's modified
// time, so when two imports placed files into one season folder, the
// second one's clean-up of "staged files an interrupted import left" took
// the first one's staged file (over an hour old by its time), and the
// first import's final rename failed. For a usenet move that was the only
// copy. Staged files of imports running now are never cleaned up.
func TestCleanPartialsLeavesALiveImportAlone(t *testing.T) {
	dir := t.TempDir()
	season := filepath.Join(dir, "tv", "Undertow", "Season 01")
	dlA := filepath.Join(dir, "downloads", "Undertow.S01E05.1080p.WEB-DL", "Undertow.S01E05.1080p.WEB-DL.mkv")
	dlB := filepath.Join(dir, "downloads", "Undertow.S01E06.1080p.WEB-DL", "Undertow.S01E06.1080p.WEB-DL.mkv")
	oldFile(t, dlA)
	oldFile(t, dlB)
	if err := os.MkdirAll(season, 0o755); err != nil {
		t.Fatal(err)
	}
	destA := filepath.Join(season, "Undertow - S01E05 [WEBDL-1080p].mkv")
	destB := filepath.Join(season, "Undertow - S01E06 [WEBDL-1080p].mkv")
	for _, c := range []struct {
		protocol string
		mm       settings.MediaManagement
	}{
		{"torrent", settings.MediaManagement{Hardlinks: true}},
		{"usenet", settings.MediaManagement{}},
	} {
		t.Run(c.protocol, func(t *testing.T) {
			oldFile(t, dlA)
			oldFile(t, dlB)
			_ = os.Remove(destA)
			_ = os.Remove(destB)
			im := stagingImporter()
			stA, err := im.stage(dlA, destA, c.protocol, c.mm, nil)
			if err != nil {
				t.Fatal(err)
			}
			// Import B stages into the same folder while A is still placing.
			stB, err := im.stage(dlB, destB, c.protocol, c.mm, nil)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := im.commit(stA, destA, season, nil, c.mm, false); err != nil {
				t.Fatalf("import A's commit failed after import B's stage: %v", err)
			}
			if _, err := im.commit(stB, destB, season, nil, c.mm, false); err != nil {
				t.Fatal(err)
			}
			for _, d := range []string{destA, destB} {
				if _, err := os.Stat(d); err != nil {
					t.Errorf("%s isn't in place: %v", filepath.Base(d), err)
				}
			}
		})
	}
}

// TestCleanPartialsStillCleansLeftovers: a staged file no import is
// working on, untouched for over an hour, is still removed.
func TestCleanPartialsStillCleansLeftovers(t *testing.T) {
	dir := t.TempDir()
	left := filepath.Join(dir, "Undertow - S01E05 [WEBDL-1080p].mkv.stayarr-abc123"+partialSuffix)
	oldFile(t, left)
	im := stagingImporter()
	im.cleanPartials(dir)
	if _, err := os.Stat(left); !os.IsNotExist(err) {
		t.Fatalf("a leftover staged file wasn't cleaned up: %v", err)
	}
}

// TestAbortKeepsAMoveItCantPutBack: when a moved usenet file can't go back
// to the download folder, it is kept under a name the clean-up never
// takes, so the only copy isn't deleted by the next import.
func TestAbortKeepsAMoveItCantPutBack(t *testing.T) {
	dir := t.TempDir()
	dl := filepath.Join(dir, "downloads", "Northlight.2024.1080p", "Northlight.2024.1080p.mkv")
	oldFile(t, dl)
	folder := filepath.Join(dir, "films", "Northlight (2024)")
	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	im := stagingImporter()
	st, err := im.stage(dl, filepath.Join(folder, "Northlight (2024) [WEBDL-1080p].mkv"), "usenet", settings.MediaManagement{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	// The download folder is gone, so the move can't be undone.
	if err := os.RemoveAll(filepath.Join(dir, "downloads")); err != nil {
		t.Fatal(err)
	}
	im.abort(st)
	im.cleanPartials(folder)
	entries, _ := os.ReadDir(folder)
	if len(entries) != 1 || strings.HasSuffix(entries[0].Name(), partialSuffix) {
		t.Fatalf("the only copy of the download wasn't kept safe: %v", entries)
	}
}

// TestVanishedFileSaysSo is item 113: when the client removed a download's
// file while it was being imported (its share limit), the hardlink failed,
// the log said "hardlink not possible, copying instead", and the copy
// failed the same way; the card said "couldn't place the file". It now
// says the file disappeared, and offers Remove and search again.
func TestVanishedFileSaysSo(t *testing.T) {
	for _, c := range []struct {
		protocol string
		mm       settings.MediaManagement
	}{
		{"torrent", settings.MediaManagement{Hardlinks: true}},
		{"torrent", settings.MediaManagement{}},
		{"usenet", settings.MediaManagement{}},
	} {
		dir := t.TempDir()
		folder := filepath.Join(dir, "films", "Northlight (2024)")
		if err := os.MkdirAll(folder, 0o755); err != nil {
			t.Fatal(err)
		}
		gone := filepath.Join(dir, "downloads", "Northlight.2024.1080p", "Northlight.2024.1080p.mkv")
		im := stagingImporter()
		_, err := im.stage(gone, filepath.Join(folder, "Northlight (2024) [Bluray-1080p].mkv"), c.protocol, c.mm, nil)
		if !errors.Is(err, errVanished) {
			t.Fatalf("%s %+v: err = %v, want the file disappeared", c.protocol, c.mm, err)
		}
		b := transferBlocked(err)
		if b.Title != "The file disappeared during the import" || len(b.Choices) == 0 || b.Choices[0].Action != "blocklist_search" {
			t.Fatalf("card = %+v", b)
		}
		if entries, _ := os.ReadDir(folder); len(entries) != 0 {
			t.Fatalf("left behind: %v", entries)
		}
	}
}

// TestEveryBlockedCardHasAWayOut is item 113: a blocked card offered only
// Try again and Inspect, so a download that could never be imported held
// its title for good. Every card now offers Remove download, and those for
// files that can't be had offer Remove and search again too.
func TestEveryBlockedCardHasAWayOut(t *testing.T) {
	for _, c := range []struct {
		code   string
		search bool
	}{
		{"path_missing", true},
		{"transfer_failed", true},
		{"name_mismatch", false},
		{"not_upgrade", false},
		{"name_taken", false},
	} {
		b := &Blocked{Code: c.code, Choices: []Choice{{Action: "retry", Label: "Try again", Primary: true}, {Action: "remove", Label: "Remove download"}}}
		withExits(b)
		withExits(b)
		n := map[string]int{}
		for _, ch := range b.Choices {
			n[ch.Action]++
		}
		if n["remove"] != 1 || (n["blocklist_search"] == 1) != c.search || n["blocklist_search"] > 1 || n["retry"] != 1 {
			t.Fatalf("%s: choices = %+v", c.code, b.Choices)
		}
	}
}
