package found

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
)

func writeTracks(t *testing.T, dir string, spec testfakes.AlbumSpec) {
	t.Helper()
	for _, f := range testfakes.AlbumFiles(spec) {
		p := filepath.Join(dir, filepath.FromSlash(f.Path))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, f.Content, 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// Which of a music folder's folders are one album (item 155): its tracks
// in it or in disc folders, or a "year - title" name; an artist's folder
// holds album folders, and loose tracks beside them stay the artist's
// unless their tags name the folder's own album. In temp folders.
func TestAlbumAt(t *testing.T) {
	root := t.TempDir()
	arc := func(album string, folder string, n int) testfakes.AlbumSpec {
		return testfakes.AlbumSpec{Artist: "The Northern Arc", Album: album, Year: 2022, Tracks: testfakes.GlassWeatherTracks[:n], Folder: folder}
	}
	writeTracks(t, filepath.Join(root, "1990 - Glass Weather"), arc("Glass Weather", "", 2))
	writeTracks(t, filepath.Join(root, "Glass Weather"), arc("Glass Weather", "", 2))
	writeTracks(t, filepath.Join(root, "Tidewater"), arc("Tidewater", "CD1", 1))
	writeTracks(t, filepath.Join(root, "Tidewater"), arc("Tidewater", "Disc 2", 1))
	writeTracks(t, filepath.Join(root, "The Northern Arc", "Glass Weather"), arc("Glass Weather", "", 2))
	writeTracks(t, filepath.Join(root, "The Northern Arc", "Tidewater"), arc("Tidewater", "", 2))
	// Loose singles beside the artist's album folders.
	writeTracks(t, filepath.Join(root, "Brightwater"), testfakes.AlbumSpec{Artist: "Brightwater", Album: "Shingle", Tracks: testfakes.BrightwaterTracks[:1]})
	writeTracks(t, filepath.Join(root, "Brightwater", "Brightwater"), testfakes.AlbumSpec{Artist: "Brightwater", Album: "Brightwater", Tracks: testfakes.BrightwaterTracks[:2]})
	// An album's bonus folder beside its tracks.
	writeTracks(t, filepath.Join(root, "Lowland Static"), testfakes.AlbumSpec{Artist: "The Northern Arc", Album: "Lowland Static", Tracks: testfakes.GlassWeatherTracks[:2]})
	writeTracks(t, filepath.Join(root, "Lowland Static", "Bonus"), testfakes.AlbumSpec{Artist: "The Northern Arc", Album: "Lowland Static", Tracks: testfakes.GlassWeatherTracks[:1]})

	s := &Service{}
	for _, c := range []struct {
		folder        string
		album         bool
		title, artist string
		year, files   int
	}{
		{"1990 - Glass Weather", true, "Glass Weather", "The Northern Arc", 2022, 2}, // the tags' year over the name's
		{"Glass Weather", true, "Glass Weather", "The Northern Arc", 2022, 2},
		{"Tidewater", true, "Tidewater", "The Northern Arc", 2022, 2},
		{"The Northern Arc", false, "", "", 0, 0},
		{"Brightwater", false, "", "", 0, 0},
		{"Lowland Static", true, "Lowland Static", "The Northern Arc", 0, 3},
	} {
		af, ok := s.albumAt(context.Background(), filepath.Join(root, c.folder))
		if ok != c.album {
			t.Errorf("%s: album %v, want %v", c.folder, ok, c.album)
			continue
		}
		if ok && (af.title != c.title || af.artist != c.artist || af.year != c.year || len(af.files) != c.files) {
			t.Errorf("%s: %q by %q (%d), %d files; want %q by %q (%d), %d files", c.folder, af.title, af.artist, af.year, len(af.files),
				c.title, c.artist, c.year, c.files)
		}
	}
}
