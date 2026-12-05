package musicscan_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/audio"
	"github.com/stayarrwhile/stayarrwhile/internal/metadata/musicbrainz"
	"github.com/stayarrwhile/stayarrwhile/internal/musicscan"
	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
)

func write(t *testing.T, dir string, files []testfakes.TorrentFile) {
	t.Helper()
	for _, f := range files {
		p := filepath.Join(dir, filepath.FromSlash(f.Path))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, f.Content, 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func filesOf(t *testing.T, title string) []testfakes.TorrentFile {
	t.Helper()
	for _, r := range testfakes.AlbumReleases() {
		if r.Title == title {
			return r.Files
		}
	}
	t.Fatalf("no fake release %q", title)
	return nil
}

// snapshot lists every entry under root with its mode, time and content hash.
func snapshot(t *testing.T, root string) []string {
	t.Helper()
	var out []string
	err := filepath.WalkDir(root, func(p string, de fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		// Stat each path itself: a directory listing can report a stale time.
		info, err := os.Stat(p)
		if err != nil {
			return err
		}
		line := p + " " + info.Mode().String() + " " + info.ModTime().UTC().Format(time.RFC3339Nano)
		if !de.IsDir() {
			b, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			sum := sha256.Sum256(b)
			line += " " + hex.EncodeToString(sum[:])
		}
		out = append(out, line)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(out)
	return out
}

// TestScanIsReadOnlyAndMatches: the dry run finds each folder's album on
// MusicBrainz, scores it with the import's matcher, and leaves the folder
// exactly as it was.
func TestScanIsReadOnlyAndMatches(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, "Brightwater", "Brightwater (2026)"), filesOf(t, "Brightwater-Brightwater-24BIT-96KHZ-WEB-FLAC-2026-GRP"))
	write(t, filepath.Join(root, "The Northern Arc - Glass Weather (2022)"), filesOf(t, "The Northern Arc - Glass Weather (2022) [FLAC]"))
	write(t, filepath.Join(root, "The Northern Arc - Tidewater (2020)"), filesOf(t, "The Northern Arc - Tidewater (2020) [MP3 320]"))
	write(t, filepath.Join(root, "Nobody Known - Nothing (2020)"), testfakes.AlbumFiles(testfakes.AlbumSpec{
		Artist: "Nobody Known", Album: "Nothing", Year: 2020, Tracks: testfakes.BrightwaterTracks[:2]}))
	if err := os.WriteFile(filepath.Join(root, "Brightwater", "folder.jpg"), []byte("not audio"), 0o644); err != nil {
		t.Fatal(err)
	}
	before := snapshot(t, root)

	mb := testfakes.NewMusicBrainz()
	t.Cleanup(mb.Close)
	c := musicbrainz.New(mb.URL)
	c.UserAgent = func() string { return musicbrainz.UserAgentFor("test", "") }
	rep, err := musicscan.Scan(context.Background(), musicscan.Options{Root: root, Reader: audio.Native{}, MB: c})
	if err != nil {
		t.Fatal(err)
	}
	if after := snapshot(t, root); strings.Join(after, "\n") != strings.Join(before, "\n") {
		t.Errorf("the scan changed the folder:\nbefore %v\nafter  %v", before, after)
	}
	by := map[string]musicscan.Folder{}
	for _, f := range rep.Folders {
		by[f.Folder] = f
	}
	if len(by) != 4 {
		t.Fatalf("folders: %v", rep.Folders)
	}

	bw := by["Brightwater/Brightwater (2026)"]
	if bw.Verdict != "would import" || bw.Result.Match.Matched != 11 || bw.Result.Match.Tracks != 11 || bw.From != "tags" ||
		bw.MBArtist == nil || bw.MBArtist.Name != "Brightwater" || bw.ReleaseGroup.Name != "Brightwater" || bw.Format != "FLAC 24bit (24-bit/96 kHz)" {
		t.Errorf("Brightwater: %+v (artist %+v, group %+v, result %+v)", bw, bw.MBArtist, bw.ReleaseGroup, bw.Result)
	}
	gw := by["The Northern Arc - Glass Weather (2022)"]
	if gw.Verdict != "needs you" || gw.Result.Match.Confidence >= 80 || len(gw.Result.Match.Rows) != 8 {
		t.Errorf("Glass Weather: %+v %+v", gw, gw.Result)
	}
	tw := by["The Northern Arc - Tidewater (2020)"]
	if tw.Verdict != "would import" || tw.Format != "MP3-320" || tw.Result.Match.Matched != tw.Result.Match.Tracks {
		t.Errorf("Tidewater: %+v %+v", tw, tw.Result)
	}
	nk := by["Nobody Known - Nothing (2020)"]
	if nk.Verdict != "not found" || !strings.Contains(nk.Note, "no artist called") {
		t.Errorf("Nobody Known: %+v", nk)
	}
	tot := rep.Totals
	if tot.Folders != 4 || tot.WouldImport != 2 || tot.NeedsYou != 1 || tot.NotFound != 1 || tot.Artists != 2 || tot.Albums != 3 {
		t.Errorf("totals: %+v", tot)
	}
	// Each artist is searched once and its release groups read once (The
	// Northern Arc's two albums share them): 3 searches, 2 release-group
	// lists, 3 release lists.
	if rep.MusicBrainz.Requests != 8 || mb.Violations() != 0 {
		t.Errorf("%d MusicBrainz requests (%d too soon): %+v", rep.MusicBrainz.Requests, mb.Violations(), mb.Requests())
	}
	// File paths in the comparison are relative to the album folder.
	for _, r := range bw.Result.Match.Rows {
		if strings.Contains(r.File, root) || strings.Contains(r.File, "/") {
			t.Errorf("row file %q isn't relative", r.File)
		}
	}
}

// Item 161: a compilation's artist is Various Artists, whose catalogue is
// never read whole: the dry run looks the compilation up by its title.
func TestACompilationIsLookedUpByItsTitle(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, "Harbour Lights - Songs of the Coast (2014)"), testfakes.AlbumFiles(testfakes.AlbumSpec{
		Artist: "Various Artists", Album: "Harbour Lights: Songs of the Coast", Year: 2014, Tracks: testfakes.HarbourLightsTracks}))
	mb := testfakes.NewMusicBrainz()
	t.Cleanup(mb.Close)
	c := musicbrainz.New(mb.URL)
	c.UserAgent = func() string { return musicbrainz.UserAgentFor("test", "") }
	rep, err := musicscan.Scan(context.Background(), musicscan.Options{Root: root, Reader: audio.Native{}, MB: c})
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Folders) != 1 {
		t.Fatalf("folders: %+v", rep.Folders)
	}
	f := rep.Folders[0]
	if f.Verdict != "would import" || f.ReleaseGroup == nil || f.ReleaseGroup.ID != testfakes.GroupMBID(901) || f.Result.Match.Matched != 10 {
		t.Errorf("the compilation: %+v (group %+v, result %+v)", f, f.ReleaseGroup, f.Result)
	}
	if n := mb.VABrowses(); n != 0 {
		t.Errorf("Various Artists' whole catalogue was read %d times", n)
	}
}
