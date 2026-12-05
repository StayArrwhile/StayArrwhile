package found

import (
	"testing"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
)

// An album folder's name, read the ways people and taggers write it
// (item 105).
func TestAlbumOfFolder(t *testing.T) {
	for _, c := range []struct {
		folder, title, bare string
		year                int
	}{
		{"Glass Weather", "Glass Weather", "Glass Weather", 0},
		{"Glass Weather (2022)", "Glass Weather", "Glass Weather", 2022},
		{"2022 - Glass Weather", "Glass Weather", "Glass Weather", 2022},
		{"2022. Glass Weather [FLAC 24-96]", "Glass Weather", "Glass Weather", 2022},
		{"The Northern Arc - Glass Weather (2022) [WEB]", "Glass Weather", "Glass Weather", 2022},
		{"Glass Weather (Deluxe Edition) [2023] {Bandcamp}", "Glass Weather (Deluxe Edition)", "Glass Weather", 2023},
		{"1999", "1999", "1999", 0}, // an album called "1999"
	} {
		title, bare, year := albumOfFolder("The Northern Arc", c.folder)
		if title != c.title || bare != c.bare || year != c.year {
			t.Errorf("%q: %q, %q, %d; want %q, %q, %d", c.folder, title, bare, year, c.title, c.bare, c.year)
		}
	}
}

func TestAlbumFor(t *testing.T) {
	albums := []dbgen.Album{
		{ID: 1, Title: "Pylon Song", PrimaryType: "single", Year: 2015},
		{ID: 2, Title: "Lowland Static", PrimaryType: "album", Year: 2016},
		{ID: 3, Title: "Pylon Song", PrimaryType: "album", Year: 2019},
		{ID: 4, Title: "Glass Weather", PrimaryType: "album", Year: 2022},
		{ID: 5, Title: "Tidewater", PrimaryType: "album", Year: 2020},
		{ID: 6, Title: "Tidewater", PrimaryType: "album", Year: 2025}, // a re-recording
	}
	for _, c := range []struct {
		folder string
		want   int64 // 0: none
	}{
		{"Lowland Static", 2},
		{"2015 - Pylon Song", 1}, // the year picks the single
		{"Pylon Song", 3},        // no year: the album over the single
		{"Glass Weather (Deluxe Edition)", 4},
		{"Tidewater (2025)", 6},
		{"Live at Pier Hall", 0},
	} {
		got, ok := albumFor(albums, "The Northern Arc", c.folder)
		if (c.want == 0) == ok || ok && got.ID != c.want {
			t.Errorf("%q: album %d (found %v), want %d", c.folder, got.ID, ok, c.want)
		}
	}
}
