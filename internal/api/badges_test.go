package api

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"testing"
	"time"

	apigen "github.com/stayarrwhile/stayarrwhile/internal/api/gen"
	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/library"
)

// vocabulary reads testdata/badge-words.json, the words both this package
// and the web app's tests hold every poster badge to (item 107).
func vocabulary(t *testing.T) []*regexp.Regexp {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "testdata", "badge-words.json"))
	if err != nil {
		t.Fatal(err)
	}
	var v struct {
		Badges []struct {
			Pattern string `json:"pattern"`
		} `json:"badges"`
	}
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatal(err)
	}
	var out []*regexp.Regexp
	for _, b := range v.Badges {
		out = append(out, regexp.MustCompile(b.Pattern))
	}
	return out
}

func inVocabulary(words []*regexp.Regexp, w string) bool {
	for _, p := range words {
		if p.MatchString(w) {
			return true
		}
	}
	return false
}

func TestBadgesComeFromTheVocabulary(t *testing.T) {
	words := vocabulary(t)
	s := &Server{}
	var cards []apigen.LibraryCard
	for _, st := range []string{"downloading", "ondisk", "wanted", "upcoming", "unmonitored"} {
		for _, hasFile := range []bool{false, true} {
			cards = append(cards, s.filmCard(library.FilmRow{ID: 1, Title: "Northlight", State: st, HasFile: hasFile,
				Progress: 0.62, AvailableAt: time.Date(2027, 2, 3, 12, 0, 0, 0, time.UTC).UnixMilli()}))
		}
		cards = append(cards, seriesCard(apigen.SeriesRow{Id: 2, Title: "Undertow", State: apigen.SeriesRowState(st),
			Missing: 3, Progress: 0.4}, dbgen.Series{}))
	}
	for _, a := range []library.ArtistRow{
		{ID: 3, Name: "The Northern Arc", Tracks: 10, TrackFiles: 10},
		{ID: 3, Name: "The Northern Arc", Tracks: 10, TrackFiles: 4},
		{ID: 3, Name: "The Northern Arc", Tracks: 10},
		{ID: 3, Name: "The Northern Arc", Tracks: 10, Monitored: true},
	} {
		cards = append(cards, artistCard(a))
	}
	for _, ev := range []string{"imported", "upgraded"} {
		c := newCard("film", 1, "Northlight", "")
		docked(&c, ev, 1)
		cards = append(cards, c)
	}
	for _, c := range cards {
		if !inVocabulary(words, c.Badge) {
			t.Errorf("%s's badge %q isn't in testdata/badge-words.json", c.Title, c.Badge)
		}
	}
	for _, b := range []badge{badgeHere, badgeUnloading, badgePartlyHere, badgeAsked, badgeAskedMoving, badgeWanted,
		badgeNeedsYou, badgeNotOutYet, badgeNotFollowed, badgeAtSea(0), badgeAtSea(0.62),
		badgeOut(0, time.UTC), badgeOut(time.Date(2027, 2, 3, 12, 0, 0, 0, time.UTC).UnixMilli(), time.UTC)} {
		if !inVocabulary(words, b.word) {
			t.Errorf("%q isn't in testdata/badge-words.json", b.word)
		}
	}
}

// Docked and Upgraded are events: the line under the poster, never its badge.
func TestDockedIsAnEventNotABadge(t *testing.T) {
	c := newCard("film", 1, "Northlight", "")
	docked(&c, "upgraded", 42)
	if c.Badge != "Here" || c.AtWord != apigen.LibraryCardAtWordUpgraded || c.At != 42 {
		t.Errorf("upgraded card = %q %q %d", c.Badge, c.AtWord, c.At)
	}
	cards := quiet([]apigen.LibraryCard{c})
	if cards[0].Badge != "" {
		t.Errorf("a library row's Here isn't quiet: %q", cards[0].Badge)
	}
}
