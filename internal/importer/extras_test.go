package importer

import (
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"testing"

	"github.com/stayarrwhile/stayarrwhile/internal/settings"
)

func writeFile(t *testing.T, p, s string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestSingleFileExtrasAreItsOwn is audit R3-1 (field notes item 127): a
// single-file download sits loose in the client's folder, beside other
// downloads, and its extras import walked that whole folder: another
// film's subtitle and another download's NFO were placed beside this film.
// Only files named after the video come with it now.
func TestSingleFileExtrasAreItsOwn(t *testing.T) {
	root := t.TempDir()
	cat := filepath.Join(root, "downloads", "films")
	writeFile(t, filepath.Join(cat, "Old.Film.2019.1080p.BluRay.x264-GRP", "Old.Film.2019.1080p.BluRay.x264-GRP.en.srt"), "OLD FILM SUBTITLE")
	writeFile(t, filepath.Join(cat, "Other.Show.S01.1080p", "readme.nfo"), "OTHER NFO")
	writeFile(t, filepath.Join(cat, "Stray.en.srt"), "STRAY")
	video := filepath.Join(cat, "New.Film.2024.1080p.WEB-DL.x264-NEW.mkv")
	writeFile(t, video, "video")
	writeFile(t, filepath.Join(cat, "New.Film.2024.1080p.WEB-DL.x264-NEW.en.srt"), "ITS OWN")
	folder := filepath.Join(root, "media", "films", "New Film (2024)")
	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(folder, "New Film (2024) [WEBDL-1080p].mkv")
	im := &Importer{Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	im.defaults()
	if n := im.importExtras(video, video, dest, "torrent", settings.DefaultMediaManagement()); n != 1 {
		t.Fatalf("placed %d extras, want 1 (its own subtitle)", n)
	}
	b, err := os.ReadFile(filepath.Join(folder, "New Film (2024) [WEBDL-1080p].en.srt"))
	if err != nil || string(b) != "ITS OWN" {
		t.Fatalf("the film's subtitle is %q (%v), want its own", b, err)
	}
}

// TestPackEpisodeTakesItsOwnSubtitle: one episode taken from a season pack
// gets its own subtitle, not the first episode's (audit R3-1, the pack
// case: series imports now use the named sidecars for a pack).
func TestPackEpisodeTakesItsOwnSubtitle(t *testing.T) {
	root := t.TempDir()
	pack := filepath.Join(root, "downloads", "Show.S01.1080p.WEB-DL")
	writeFile(t, filepath.Join(pack, "Show.S01E01.1080p.WEB-DL.mkv"), "e01")
	writeFile(t, filepath.Join(pack, "Show.S01E01.1080p.WEB-DL.en.srt"), "E01 SUB")
	video := filepath.Join(pack, "Show.S01E10.1080p.WEB-DL.mkv")
	writeFile(t, video, "e10")
	writeFile(t, filepath.Join(pack, "Show.S01E10.1080p.WEB-DL.en.srt"), "E10 SUB")
	folder := filepath.Join(root, "media", "tv", "Show", "Season 01")
	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(folder, "Show - S01E10 [WEBDL-1080p].mkv")
	im := &Importer{Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	im.defaults()
	im.importSidecars(video, dest, "torrent", settings.DefaultMediaManagement())
	b, err := os.ReadFile(filepath.Join(folder, "Show - S01E10 [WEBDL-1080p].en.srt"))
	if err != nil || string(b) != "E10 SUB" {
		t.Fatalf("E10's subtitle is %q (%v), want E10's own", b, err)
	}
}

// TestOldVobSubPairGoesTogether is audit R3-8 (field notes item 127): an
// upgrade recycled the old file's VobSub .idx but not its .sub, which was
// then paired with the new release's .idx. Both go now.
func TestOldVobSubPairGoesTogether(t *testing.T) {
	folder := filepath.Join(t.TempDir(), "Film (2001)")
	old := filepath.Join(folder, "Film (2001) [WEBDL-1080p].mkv")
	writeFile(t, old, "old")
	writeFile(t, filepath.Join(folder, "Film (2001) [WEBDL-1080p].en.idx"), "OLD IDX")
	writeFile(t, filepath.Join(folder, "Film (2001) [WEBDL-1080p].en.sub"), "OLD SUB")
	got := oldSidecars(old)
	want := map[string]bool{".idx": false, ".sub": false}
	for _, p := range got {
		want[filepath.Ext(p)] = true
	}
	if !want[".idx"] || !want[".sub"] {
		t.Fatalf("the old file's sidecars to replace: %v, want the .idx and its .sub", got)
	}
}
