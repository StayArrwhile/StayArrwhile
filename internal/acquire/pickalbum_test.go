package acquire

import (
	"testing"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/parser"
)

// TestPickAlbumPlacesAReissue is item 158 Q-4 for RSS: a release's album,
// among an artist's albums of one title, is the one its year names, or
// the one MusicBrainz has a release of that year for; a year several (or
// none) could be goes to the first of them, where the engine says it can't
// tell (ambiguous_item) and nothing grabs it by itself.
func TestPickAlbumPlacesAReissue(t *testing.T) {
	albums := []dbgen.Album{
		{ID: 1, Title: "Peter Gabriel", Year: 1977},
		{ID: 2, Title: "Peter Gabriel", Year: 1978},
		{ID: 3, Title: "Peter Gabriel", Year: 1980},
		{ID: 4, Title: "So", Year: 1986},
	}
	editions := map[int64][]int{1: {1977, 2002, 2010}, 2: {1978, 2010}, 3: {1980, 2010}, 4: {1986, 2012}}
	asked := map[int64]int{}
	ed := func(id int64) []int { asked[id]++; return editions[id] }
	for _, c := range []struct {
		title string
		want  int64
	}{
		{"Peter Gabriel - Peter Gabriel (1980) [FLAC]", 3},
		{"Peter Gabriel - Peter Gabriel (2002 Remaster) [FLAC]", 1},
		{"Peter Gabriel - Peter Gabriel (2010) [FLAC]", 1},
		{"Peter Gabriel - Peter Gabriel [FLAC]", 1},
		{"Peter Gabriel - So (2012) [FLAC]", 4},
	} {
		al, ok := pickAlbum(parser.ParseMusic(c.title), albums, ed)
		if !ok || al.ID != c.want {
			t.Errorf("%q: album %d (%v), want %d", c.title, al.ID, ok, c.want)
		}
	}
	// "So" has no same-titled album: its editions are never looked up.
	if asked[4] != 0 {
		t.Errorf("looked up So's editions %d times", asked[4])
	}
}
