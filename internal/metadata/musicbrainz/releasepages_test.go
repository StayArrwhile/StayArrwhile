package musicbrainz

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
)

// TestReleasesOfGroupReadsEveryEdition is audit C1-5 (field notes item
// 135): MusicBrainz caps a release browse with track lists at 500 tracks,
// and the group's releases were read in one page, so a group with many
// editions lost most of them (the later ones: reissues, deluxe editions).
func TestReleasesOfGroupReadsEveryEdition(t *testing.T) {
	fake := testfakes.NewMusicBrainz()
	fake.MinGap = 0
	t.Cleanup(fake.Close)
	var tracks []testfakes.MBTrack
	for i := 1; i <= 14; i++ {
		tracks = append(tracks, testfakes.MBTrack{Title: fmt.Sprintf("Song %d", i), Len: "3:30"})
	}
	g := testfakes.MBGroup{ID: testfakes.GroupMBID(9901), Title: "Many Editions", Primary: "Album", Date: "2001-05-01"}
	for i := 0; i < 60; i++ {
		g.Releases = append(g.Releases, testfakes.MBRelease{ID: fmt.Sprintf("00000000-0000-4000-a000-%012d", 990100+i), Title: "Many Editions",
			Country: "XW", Date: "2001-05-01", Status: "Official", Media: []testfakes.MBMedium{{Format: "CD", Tracks: tracks}}})
	}
	fake.Catalog = []testfakes.MBArtist{{ID: testfakes.ArtistMBID(99), Name: "Edition Band", Sort: "Edition Band", Groups: []testfakes.MBGroup{g}}}
	c := New(fake.URL)
	c.Interval = func(string) time.Duration { return 0 }
	rels, err := c.ReleasesOfGroup(context.Background(), g.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(rels) != 60 {
		t.Fatalf("ReleasesOfGroup returned %d of the group's 60 editions", len(rels))
	}
}
