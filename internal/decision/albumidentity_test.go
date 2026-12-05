package decision

import (
	"strings"
	"testing"
)

// TestAlbumIdentityAndYear is audit R1-6 (field notes item 125): "(Taylor's
// Version)" was dropped as an edition, so "Red" and "Red (Taylor's
// Version)" took each other's releases, and the year was never looked at,
// so wanting Peter Gabriel's 1977 "Peter Gabriel" took the 1980 one.
// Item 158 Q-4: a reissue's year is placed by MusicBrainz's release
// dates, and one they can't place isn't taken by itself (ambiguous_item),
// but Override stays open.
func TestAlbumIdentityAndYear(t *testing.T) {
	ctx := musicCtx(musicProfile(ProfileLossless))
	red := Item{Kind: "album", ID: 11, Title: "Red", Artist: "Taylor Swift", Year: 2012}
	redTV := Item{Kind: "album", ID: 12, Title: "Red (Taylor's Version)", Artist: "Taylor Swift", Year: 2021}
	// The artist has four albums called "Peter Gabriel".
	pg1 := Item{Kind: "album", ID: 13, Title: "Peter Gabriel", Artist: "Peter Gabriel", Year: 1977, SameTitleYears: []int{1978, 1980, 1982}}
	pg3 := Item{Kind: "album", ID: 15, Title: "Peter Gabriel", Artist: "Peter Gabriel", Year: 1980, SameTitleYears: []int{1977, 1978, 1982}}
	// MusicBrainz has 2010 remasters of all four, and a 2002 one of the first.
	dated := func(it Item, mine []int) Item {
		it.EditionYears = mine
		it.SameTitleEditions = map[int][]int{}
		for y, eds := range map[int][]int{1977: {1977, 2002, 2010}, 1978: {1978, 2010}, 1980: {1980, 2010}, 1982: {1982, 2010}} {
			if y != it.Year {
				it.SameTitleEditions[y] = eds
			}
		}
		return it
	}
	pg1d := dated(pg1, []int{1977, 2002, 2010})
	pg3d := dated(pg3, []int{1980, 2010})
	const taken, other, unsure = "taken", CodeUnknownItem, CodeAmbiguousItem
	for _, c := range []struct {
		it    Item
		title string
		want  string
	}{
		{red, "Taylor Swift - Red (Taylor's Version) (2021) [FLAC]", other},
		{redTV, "Taylor Swift - Red (2012) [FLAC]", other},
		{red, "Taylor Swift - Red (2012) [FLAC]", taken},
		{red, "Taylor Swift - Red (Deluxe Edition) (2012) [FLAC]", taken},
		{redTV, "Taylor Swift - Red (Taylor's Version) (2021) [FLAC]", taken},
		{pg1, "Peter Gabriel - Peter Gabriel (1980) [FLAC]", other},
		{pg1, "Peter Gabriel - Peter Gabriel (1977) [FLAC]", taken},
		{pg3, "Peter Gabriel - Peter Gabriel (1980) [FLAC]", taken},
		// A 2010 remaster could be any of the four: none takes it by itself.
		{pg1, "Peter Gabriel - Peter Gabriel (2010) [FLAC]", unsure},
		{pg1d, "Peter Gabriel - Peter Gabriel (2010) [FLAC]", unsure},
		{pg3d, "Peter Gabriel - Peter Gabriel (2010 Remaster) [FLAC]", unsure},
		// Only the first album came out again in 2002.
		{pg1d, "Peter Gabriel - Peter Gabriel (2002) [FLAC]", taken},
		{pg3d, "Peter Gabriel - Peter Gabriel (2002) [FLAC]", other},
		// No release that year at all.
		{pg1d, "Peter Gabriel - Peter Gabriel (1979) [FLAC]", unsure},
		// No year in the name: it can't tell, so it doesn't refuse.
		{pg1, "Peter Gabriel - Peter Gabriel [FLAC]", taken},
	} {
		d := one(t, ctx, c.it, cand(c.title, mb(250)))
		got := taken
		switch {
		case d.Has(CodeUnknownItem) && d.Has(CodeAmbiguousItem):
			got = "both"
		case d.Has(CodeUnknownItem):
			got = other
		case d.Has(CodeAmbiguousItem):
			got = unsure
		}
		if got != c.want {
			t.Errorf("want %q (%d), release %q (album %q, year %d): %s, want %s; %v", c.it.Title, c.it.Year, c.title, d.Parsed.Album, d.Parsed.Year, got, c.want, codes(d))
		}
		if got == unsure && (d.Accepted() || !strings.Contains(d.Rejections[0].Message, "can't tell which") || !strings.Contains(d.Rejections[0].Message, "Override")) {
			t.Errorf("%q for %d: %+v", c.title, c.it.Year, d.Rejections)
		}
	}
}

// TestAlbumYearPlace: which of an artist's same-titled albums a release's
// year points at.
func TestAlbumYearPlace(t *testing.T) {
	pg1 := Item{Year: 1977, SameTitleYears: []int{1978, 1980, 1982}}
	for _, c := range []struct {
		release int
		want    YearPlace
	}{{1977, YearMine}, {1978, YearTheirs}, {1979, YearUnsure}, {2010, YearUnsure}, {1970, YearUnsure}, {0, YearMine}} {
		if got := AlbumYearPlace(c.release, pg1); got != c.want {
			t.Errorf("release %d for the 1977 album: %v, want %v", c.release, got, c.want)
		}
	}
	if AlbumYearPlace(2015, Item{Year: 1977}) != YearMine {
		t.Error("with no same-titled album, any year fits (remasters carry later years)")
	}
}

// TestVinylIsRankedNotBanned is audit R1-11 (field notes item 125): the
// default Lossless profile scored Vinyl -50 with a minimum of 0, so an
// album only out as a vinyl rip was never grabbed, though Lossless 24-bit
// took the same rip. Vinyl now ranks below a CD or WEB rip on both.
func TestVinylIsRankedNotBanned(t *testing.T) {
	for _, name := range []string{ProfileLossless, ProfileLossless24} {
		ctx := musicCtx(musicProfile(name))
		al := Item{Kind: "album", ID: 11, Title: "Glass Weather", Artist: "The Northern Arc", Year: 2022}
		vinyl := cand("The Northern Arc - Glass Weather (2022) [FLAC] [Vinyl]", mb(250))
		vinyl.GUID = "vinyl"
		cd := cand("The Northern Arc - Glass Weather (2022) [FLAC] [CD]", mb(250))
		cd.GUID = "cd"
		if d := one(t, ctx, al, vinyl); !d.Accepted() {
			t.Errorf("%s: a lossless vinyl rip was refused: %v (score %d)", name, codes(d), d.Score)
		}
		ds := Evaluate(ctx, al, []Candidate{vinyl, cd})
		if len(ds) != 2 || ds[0].Candidate.GUID != "cd" {
			t.Errorf("%s: the CD rip should rank first: %v", name, ds)
		}
	}
}
