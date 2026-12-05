package library

import (
	"context"
	"testing"

	"github.com/stayarrwhile/stayarrwhile/internal/decision"
	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
)

// Item 158 Q-4: an artist's two albums called "Moth & Lantern" (2019 and
// 2023). A remaster's year went to the newest one of them, though the
// first had been reissued that year. The album's view for the engine now
// carries each album's MusicBrainz release years, which place it.
func TestAnAlbumKnowsItsSameTitledAlbumsEditions(t *testing.T) {
	ctx := context.Background()
	m, fake := testMusic(t)
	ar := mothArtist(mothTracks())
	first := ar.Groups[0]
	first.Title, first.Date = "Moth & Lantern", "2019-03-01"
	first.Releases[0].Title, first.Releases[0].Date = "Moth & Lantern", "2019-03-01"
	reissue := first.Releases[0]
	reissue.ID, reissue.Date = "00000000-0000-4000-a000-000000088801", "2031-05-02"
	first.Releases = append(first.Releases, reissue)
	second := first
	second.ID, second.Date = testfakes.GroupMBID(388), "2023-09-09"
	again := first.Releases[0]
	again.ID, again.Date = "00000000-0000-4000-a000-000000088802", "2023-09-09"
	second.Releases = []testfakes.MBRelease{again}
	ar.Groups = []testfakes.MBGroup{first, second}
	fake.Catalog = []testfakes.MBArtist{ar}
	a, err := m.Add(ctx, AddArtist{MBID: testfakes.ArtistMBID(3), Monitored: true, Monitor: "all"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Refresh(ctx, a.ID); err != nil {
		t.Fatal(err)
	}
	albums, err := m.DB.Q.ListAlbumsForArtist(ctx, a.ID)
	if err != nil || len(albums) != 2 {
		t.Fatalf("albums: %+v %v", albums, err)
	}
	items := map[int64]decision.Item{}
	for _, al := range albums {
		it, err := m.Item(ctx, al)
		if err != nil {
			t.Fatal(err)
		}
		items[al.Year] = it
	}
	old, newer := items[2019], items[2023]
	if len(old.SameTitleYears) != 1 || old.SameTitleYears[0] != 2023 || len(old.EditionYears) != 2 || old.SameTitleEditions[2023][0] != 2023 {
		t.Fatalf("the 2019 album's view: years %v, editions %v, theirs %v", old.SameTitleYears, old.EditionYears, old.SameTitleEditions)
	}
	if decision.AlbumYearPlace(2031, old) != decision.YearMine || decision.AlbumYearPlace(2031, newer) != decision.YearTheirs {
		t.Fatalf("a 2031 reissue of the 2019 album: %v for 2019, %v for 2023", decision.AlbumYearPlace(2031, old), decision.AlbumYearPlace(2031, newer))
	}
}
