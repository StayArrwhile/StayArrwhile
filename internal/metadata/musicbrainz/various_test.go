package musicbrainz_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stayarrwhile/stayarrwhile/internal/metadata/musicbrainz"
	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
)

// Item 161: Various Artists' catalogue is never read whole. Every way the
// client reads an artist's whole catalogue (its release groups, page by
// page or all at once, and its releases) refuses it before asking, so no
// caller can page through it; a compilation is found by its title.
func TestVariousArtistsIsNeverReadWhole(t *testing.T) {
	fake := testfakes.NewMusicBrainz()
	defer fake.Close()
	c := musicbrainz.New(fake.URL)
	c.UserAgent = func() string { return musicbrainz.UserAgentFor("1.2.3", "") }
	ctx := context.Background()

	for _, id := range []string{musicbrainz.VariousArtistsMBID, "89AD4AC3-39F7-470E-963A-56509C546377"} {
		if _, err := c.ReleaseGroups(ctx, id); !errors.Is(err, musicbrainz.ErrVariousArtists) {
			t.Errorf("ReleaseGroups(%s): %v, want ErrVariousArtists", id, err)
		}
		if err := c.ReleaseGroupPages(ctx, id, func([]musicbrainz.ReleaseGroup, int, int) error { return nil }); !errors.Is(err, musicbrainz.ErrVariousArtists) {
			t.Errorf("ReleaseGroupPages(%s): %v, want ErrVariousArtists", id, err)
		}
		if _, err := c.Releases(ctx, id); !errors.Is(err, musicbrainz.ErrVariousArtists) {
			t.Errorf("Releases(%s): %v, want ErrVariousArtists", id, err)
		}
	}
	if n := len(fake.Requests()); n != 0 || fake.VABrowses() != 0 {
		t.Fatalf("asked MusicBrainz %d times (%d whole-catalogue reads); want none", n, fake.VABrowses())
	}

	// A compilation is found by its title, among Various Artists' groups.
	groups, err := c.SearchReleaseGroups(ctx, "Lantern Season (Original Soundtrack)", musicbrainz.VariousArtistsMBID, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(groups) != 2 || groups[0].ID != testfakes.GroupMBID(903) || groups[1].ID != testfakes.GroupMBID(904) {
		t.Fatalf("search: %+v", groups)
	}
	if groups, err = c.SearchReleaseGroups(ctx, `Say "Cheese"`, "", 10); err != nil || len(groups) != 0 {
		t.Fatalf("a quoted title: %+v %v", groups, err)
	}
	rels, err := c.ReleasesOfGroup(ctx, testfakes.GroupMBID(902))
	if err != nil || len(rels) != 1 || rels[0].TrackCount() != 11 || len(rels[0].Media) != 2 {
		t.Fatalf("a compilation's releases: %+v %v", rels, err)
	}
	if fake.VABrowses() != 0 || fake.Violations() != 0 {
		t.Fatalf("whole-catalogue reads %d, rate-limit violations %d", fake.VABrowses(), fake.Violations())
	}
}

func TestIsVariousArtists(t *testing.T) {
	for _, tc := range []struct {
		mbid, name string
		want       bool
	}{
		{musicbrainz.VariousArtistsMBID, "", true},
		{"", "Various Artists", true},
		{"", "various artists", true},
		{"", "VA", true},
		{"", "V.A.", true},
		{"", "V/A", true},
		{"", "Various", true},
		{"", " Various  Artists ", true},
		{"", "Various_Artists", true},
		{"", "Various Artists of the North", false},
		{"", "Vacant Lot", false},
		{testfakes.ArtistMBID(1), "The Northern Arc", false},
		{"", "", false},
	} {
		if got := musicbrainz.IsVariousArtists(tc.mbid, tc.name); got != tc.want {
			t.Errorf("IsVariousArtists(%q, %q) = %v, want %v", tc.mbid, tc.name, got, tc.want)
		}
	}
}
