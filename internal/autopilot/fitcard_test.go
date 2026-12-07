package autopilot

import (
	"strings"
	"testing"

	"github.com/stayarrwhile/stayarrwhile/internal/decision"
	"github.com/stayarrwhile/stayarrwhile/internal/library"
)

// The "files don't fit" card links to the filter that lists the files it
// names, and its link is drawn: the page draws a card's address only for
// an open (or search) choice, and the card had only Not now, while
// Settings says it has a link. It also always sent the owner to Films,
// whose filter is empty when only episode files don't fit: those are under
// Series' own.
func TestTheFitCardLinksToWhereItsFilesAre(t *testing.T) {
	why := library.FileFit{Reasons: []decision.Misfit{{Code: decision.CodeSizeTooLarge, Text: "21.4 GB, over the 8.5 GB limit"}}}
	film := library.Misfit{FileID: 1, Kind: "film", FilmID: 3, Title: "Northlight (2024)", Size: 40 << 30, Fit: why}
	episode := library.Misfit{FileID: 2, Kind: "episode", SeriesID: 5, Title: "Undertow", Size: 21 << 30, Fit: why}
	for _, c := range []struct {
		what  string
		ms    []library.Misfit
		href  string
		names []string // the filters its next step names
	}{
		{"films only", []library.Misfit{film, film}, "/films?fit=misfit", []string{"Films"}},
		{"episodes only", []library.Misfit{episode, episode}, "/series?fit=misfit", []string{"Series"}},
		{"both", []library.Misfit{episode, film}, "/films?fit=misfit", []string{"Films", "Series"}},
	} {
		t.Run(c.what, func(t *testing.T) {
			card := fitCard(c.ms)
			t.Logf("href %q, next step %q, choices %+v", card.Href, card.NextStep, card.Choices)
			if card.Href != c.href {
				t.Errorf("href %q, want %q", card.Href, c.href)
			}
			for _, n := range []string{"Films", "Series"} {
				if want := strings.Contains(strings.Join(c.names, " "), n); strings.Contains(card.NextStep, n) != want {
					t.Errorf("next step %q names %s: %v, want %v", card.NextStep, n, !want, want)
				}
			}
			var open, later bool
			for _, ch := range card.Choices {
				open = open || ch.Action == "open"
				later = later || ch.Action == "later"
			}
			if !open || !later {
				t.Errorf("choices %+v: want one that opens the filter (the page draws the link only for it) and Not now", card.Choices)
			}
		})
	}
}
