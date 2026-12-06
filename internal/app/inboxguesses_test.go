package app_test

// The music inbox's guesses tell apart artists of one name: the page shows
// each guess by its words, with "File as this" beside it. In temp folders,
// against the fake MusicBrainz.

import (
	"testing"

	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
)

// Two artists of one name each have the album. The page shows each guess
// by its "why" alone (with "File as this" beside it), so the two lines
// must tell the artists apart.
func TestTwoGuessesOfArtistsOfOneNameReadApart(t *testing.T) {
	w := newInboxWorld(t)
	w.mb.Catalog = saltmarshTwice()
	w.drop(t, "Saltmarsh - Salt Songs", testfakes.AlbumSpec{Artist: "Saltmarsh", Album: "Salt Songs", Year: 2019, Tracks: testfakes.NightswimmerTracks[:4]})
	it := w.look(t, "Saltmarsh - Salt Songs")
	if it.State != "unsure" || len(it.Guesses) != 2 {
		t.Fatalf("set-up: %+v", it)
	}
	a, b := it.Guesses[0], it.Guesses[1]
	t.Logf("guess 1: %q\nguess 2: %q", a.Why, b.Why)
	if a.Why == b.Why && a.Artist == b.Artist && a.Album == b.Album {
		t.Errorf("the two guesses read the same on the page (why, artist and album): the owner can't tell which artist \"File as this\" files under")
	}
}

// Two artists of one name that MusicBrainz describes alike (the same type
// and country, no note: common for little-known artists) still read
// apart.
func TestTwoArtistsDescribedAlikeStillReadApart(t *testing.T) {
	for _, tc := range []struct{ name, typ, country string }{
		{"both a group from GB", "Group", "GB"},
		{"both a person, no country", "Person", ""},
		{"nothing known of either", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := newInboxWorld(t)
			cat := saltmarshTwice()
			for i := range cat {
				if cat[i].Name == "Saltmarsh" {
					cat[i].Type, cat[i].Country, cat[i].Disambiguation = tc.typ, tc.country, ""
				}
			}
			w.mb.Catalog = cat
			w.drop(t, "Saltmarsh - Salt Songs", testfakes.AlbumSpec{Artist: "Saltmarsh", Album: "Salt Songs", Year: 2019, Tracks: testfakes.NightswimmerTracks[:4]})
			it := w.look(t, "Saltmarsh - Salt Songs")
			if it.State != "unsure" || len(it.Guesses) != 2 {
				t.Fatalf("set-up: %+v", it)
			}
			a, b := it.Guesses[0], it.Guesses[1]
			t.Logf("guess 1: %q\nguess 2: %q", a.Why, b.Why)
			if a.Why == b.Why && a.Artist == b.Artist && a.Album == b.Album {
				t.Errorf("the two guesses read the same (why, artist and album)")
			}
		})
	}
}
