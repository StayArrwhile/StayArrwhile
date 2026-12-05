package library

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/clock"
	"github.com/stayarrwhile/stayarrwhile/internal/db/dbtest"
	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/events"
	"github.com/stayarrwhile/stayarrwhile/internal/metadata/musicbrainz"
	"github.com/stayarrwhile/stayarrwhile/internal/settings"
	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
)

// testMusic is the music library over a fresh database and the fake
// MusicBrainz (no spacing between requests).
func testMusic(t *testing.T) (*Music, *testfakes.MusicBrainz) {
	t.Helper()
	ctx := context.Background()
	d := dbtest.Open(t)
	c := clock.NewFake(time.Date(2026, 11, 23, 10, 0, 0, 0, time.UTC))
	st := settings.New(d, c)
	p := &Profiles{DB: d, Clock: c, Settings: st}
	if err := p.EnsureDefaults(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Q.CreateRootFolder(ctx, dbgen.CreateRootFolderParams{Path: t.TempDir(), Kind: "music", Now: 1}); err != nil {
		t.Fatal(err)
	}
	fake := testfakes.NewMusicBrainz()
	fake.MinGap = 0
	t.Cleanup(fake.Close)
	mb := musicbrainz.New(fake.URL)
	mb.Interval = func(string) time.Duration { return 0 }
	m := &Music{DB: d, Clock: c, MB: mb, Settings: st, Profiles: p, Bus: events.New(c.Now), Log: slog.New(slog.NewTextHandler(io.Discard, nil)), Zone: time.UTC}
	return m, fake
}

// mothArtist is Moth & Lantern with one edition of its album, on the
// given discs.
func mothArtist(discs ...[]testfakes.MBTrack) testfakes.MBArtist {
	src := testfakes.MusicCatalog[2]
	g := src.Groups[0]
	r := g.Releases[0]
	r.Media = nil
	for _, d := range discs {
		r.Media = append(r.Media, testfakes.MBMedium{Format: "Digital Media", Tracks: d})
	}
	g.Releases = []testfakes.MBRelease{r}
	src.Groups = []testfakes.MBGroup{g}
	return src
}

func mothTracks() []testfakes.MBTrack {
	return append([]testfakes.MBTrack{}, testfakes.MusicCatalog[2].Groups[0].Releases[0].Media[0].Tracks...)
}

// linkTrackFiles gives tracks a file each.
func linkTrackFiles(t *testing.T, m *Music, al dbgen.Album, tracks []dbgen.Track) {
	t.Helper()
	ctx := context.Background()
	for _, tr := range tracks {
		mf, err := m.DB.Q.CreateMediaFile(ctx, dbgen.CreateMediaFileParams{Kind: "track", ItemID: al.ID, Path: "/music/Moth & Lantern/" + tr.Title + ".flac",
			Size: 30 << 20, QualityID: 1, LanguagesJson: "[]", MediainfoJson: "{}", DateAdded: 1})
		if err != nil {
			t.Fatal(err)
		}
		if err := m.DB.Q.SetTrackFile(ctx, dbgen.SetTrackFileParams{ID: tr.ID, FileID: &mf.ID}); err != nil {
			t.Fatal(err)
		}
	}
}

// TestDroppedTrackIsDropped is audit R4-2 (field notes item 128): a track
// MusicBrainz removed from a release stayed in the library with no file,
// so the album could never be complete: wanted for good, each import held
// in Needs you, and grabbed again. A refresh now drops it.
func TestDroppedTrackIsDropped(t *testing.T) {
	ctx := context.Background()
	m, fake := testMusic(t)
	fake.Catalog = []testfakes.MBArtist{mothArtist(mothTracks())}
	ar, err := m.Add(ctx, AddArtist{MBID: testfakes.ArtistMBID(3), Monitored: true, Monitor: "all"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Refresh(ctx, ar.ID); err != nil {
		t.Fatal(err)
	}
	// Editors drop the last track.
	short := mothTracks()[:len(mothTracks())-1]
	fake.Catalog = []testfakes.MBArtist{mothArtist(short)}
	if _, err := m.Refresh(ctx, ar.ID); err != nil {
		t.Fatal(err)
	}
	albums, _ := m.DB.Q.ListAlbumsForArtist(ctx, ar.ID)
	al := albums[0]
	tracks, _ := m.SelectedTracks(ctx, al)
	if len(tracks) != len(short) {
		t.Fatalf("MusicBrainz lists %d tracks, the album keeps %d", len(short), len(tracks))
	}
	linkTrackFiles(t, m, al, tracks)
	al, _ = m.Album(ctx, al.ID)
	it, _ := m.Item(ctx, al)
	wanted, _ := m.DB.Q.ListWantedAlbums(ctx, dbgen.ListWantedAlbumsParams{Now: m.Clock.Now().UnixMilli(), Lim: 100})
	if len(wanted) != 0 || it.Existing == nil {
		t.Errorf("with every listed track on disk the album is still wanted (%d) or has no file (%v)", len(wanted), it.Existing)
	}
}

// TestRenumberedTracksKeepTheirFiles: a release renumbered (one disc split
// into two) keeps its files: each moves to the track of the same recording.
func TestRenumberedTracksKeepTheirFiles(t *testing.T) {
	ctx := context.Background()
	m, fake := testMusic(t)
	all := mothTracks()
	fake.Catalog = []testfakes.MBArtist{mothArtist(all)}
	ar, err := m.Add(ctx, AddArtist{MBID: testfakes.ArtistMBID(3), Monitored: true, Monitor: "all"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Refresh(ctx, ar.ID); err != nil {
		t.Fatal(err)
	}
	albums, _ := m.DB.Q.ListAlbumsForArtist(ctx, ar.ID)
	al := albums[0]
	tracks, _ := m.SelectedTracks(ctx, al)
	linkTrackFiles(t, m, al, tracks)
	// The one disc becomes two.
	half := len(all) / 2
	fake.Catalog = []testfakes.MBArtist{mothArtist(all[:half], all[half:])}
	if _, err := m.Refresh(ctx, ar.ID); err != nil {
		t.Fatal(err)
	}
	tracks, _ = m.SelectedTracks(ctx, al)
	if len(tracks) != len(all) {
		t.Fatalf("%d tracks after the split, want %d", len(tracks), len(all))
	}
	for _, tr := range tracks {
		if tr.FileID == nil {
			t.Errorf("disc %d track %d (%s) lost its file in the renumbering", tr.Disc, tr.Number, tr.Title)
		}
	}
}

// TestPinnedEditionKeepsFilesAcrossDiscLayouts is audit R4-3 (field notes
// item 128): pinning an edition with another disc layout (the 2-CD "Live at
// Pier Hall" for the digital one on disk) moved files by disc and number
// only, so the second CD's tracks lost their files, the album read as half
// missing and was grabbed again. Files now follow their recordings.
func TestPinnedEditionKeepsFilesAcrossDiscLayouts(t *testing.T) {
	ctx := context.Background()
	m, _ := testMusic(t)
	ar, err := m.Add(ctx, AddArtist{MBID: testfakes.ArtistMBID(1), Monitored: true, Monitor: "all"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Refresh(ctx, ar.ID); err != nil {
		t.Fatal(err)
	}
	albums, _ := m.DB.Q.ListAlbumsForArtist(ctx, ar.ID)
	var al dbgen.Album
	for _, a := range albums {
		if a.Title == "Live at Pier Hall" {
			al = a
		}
	}
	rels, _ := m.DB.Q.ListAlbumReleases(ctx, al.ID)
	var digital, cd dbgen.AlbumRelease
	for _, r := range rels {
		if r.DiscCount == 2 {
			cd = r
		} else {
			digital = r
		}
	}
	if err := m.UseRelease(ctx, al.ID, digital.ID, false); err != nil {
		t.Fatal(err)
	}
	dt, _ := m.DB.Q.ListReleaseTracks(ctx, digital.ID)
	linkTrackFiles(t, m, al, dt)
	if err := m.ChooseRelease(ctx, al.ID, cd.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Refresh(ctx, ar.ID); err != nil {
		t.Fatal(err)
	}
	al, _ = m.Album(ctx, al.ID)
	ct, _ := m.SelectedTracks(ctx, al)
	have := 0
	for _, tr := range ct {
		if tr.FileID != nil {
			have++
		}
	}
	if have != len(ct) {
		t.Errorf("pinning the 2-CD edition left %d of %d tracks linked, though every recording is on disk", have, len(ct))
	}
}

// TestLidarrNamedFilesJoinTheirTracks is audit R4-5 (field notes item 128):
// files brought over from Lidarr join their tracks at the refresh after the
// import, by the number in their names; Lidarr's stock names put the artist
// and album first ("Artist - Album - 01 - Title"), which wasn't read, so
// those albums stayed wanted and were downloaded again.
func TestLidarrNamedFilesJoinTheirTracks(t *testing.T) {
	for _, tc := range []struct {
		name string
		path func(n int, title string) string
	}{
		{"NN - Title", func(n int, title string) string {
			return fmt.Sprintf("/music/Moth & Lantern/Moth & Lantern (2026)/%02d - %s.flac", n, title)
		}},
		{"Artist - Album - NN - Title", func(n int, title string) string {
			return fmt.Sprintf("/music/Moth & Lantern/Moth & Lantern (2026)/Moth & Lantern - Moth & Lantern - %02d - %s.flac", n, title)
		}},
		{"Artist - NN - Title", func(n int, title string) string {
			return fmt.Sprintf("/music/Moth & Lantern/Moth & Lantern (2026)/Moth & Lantern - %02d - %s.flac", n, title)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			m, fake := testMusic(t)
			fake.Catalog = []testfakes.MBArtist{mothArtist(mothTracks())}
			ar, err := m.Add(ctx, AddArtist{MBID: testfakes.ArtistMBID(3), Monitored: true, Monitor: "all"})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := m.Refresh(ctx, ar.ID); err != nil {
				t.Fatal(err)
			}
			albums, _ := m.DB.Q.ListAlbumsForArtist(ctx, ar.ID)
			al := albums[0]
			for i, tr := range mothTracks() { // as the Lidarr import records them: no track links yet
				if _, err := m.DB.Q.CreateMediaFile(ctx, dbgen.CreateMediaFileParams{Kind: "track", ItemID: al.ID, Path: tc.path(i+1, tr.Title), Size: 1,
					QualityID: 6, RevisionVersion: 1, LanguagesJson: "[]", MediainfoJson: `{"reader":"lidarr"}`, DateAdded: 1}); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := m.Refresh(ctx, ar.ID); err != nil {
				t.Fatal(err)
			}
			linked, _ := m.DB.Q.ListAlbumTrackFiles(ctx, al.ID)
			if len(linked) != len(mothTracks()) {
				t.Errorf("%d of %d brought-over files joined their tracks", len(linked), len(mothTracks()))
			}
		})
	}
}

// undatedMoth is Moth & Lantern with no release date anywhere.
func undatedMoth() testfakes.MBArtist {
	a := mothArtist(mothTracks())
	a.Groups[0].Date = ""
	a.Groups[0].Releases[0].Date = ""
	return a
}

// TestUndatedAlbumIsSearched is audit R4-7 (field notes item 128): an album
// MusicBrainz gives no date was shown as missing and "searched on
// schedule", but the missing search never listed it, and "Only albums
// released from now on" took it for an upcoming one. It now counts as
// released for both.
func TestUndatedAlbumIsSearched(t *testing.T) {
	ctx := context.Background()
	m, fake := testMusic(t)
	fake.Catalog = []testfakes.MBArtist{undatedMoth()}
	ar, err := m.Add(ctx, AddArtist{MBID: testfakes.ArtistMBID(3), Monitored: true, Monitor: "all"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Refresh(ctx, ar.ID); err != nil {
		t.Fatal(err)
	}
	wanted, _ := m.DB.Q.ListWantedAlbums(ctx, dbgen.ListWantedAlbumsParams{Now: m.Clock.Now().UnixMilli(), Lim: 100})
	n, _ := m.DB.Q.CountWantedAlbums(ctx, m.Clock.Now().UnixMilli())
	if len(wanted) != 1 || n != 1 {
		t.Errorf("the undated album: missing search lists %d, Overview counts %d (want 1 and 1)", len(wanted), n)
	}

	m2, fake2 := testMusic(t)
	fake2.Catalog = []testfakes.MBArtist{undatedMoth()}
	ar2, err := m2.Add(ctx, AddArtist{MBID: testfakes.ArtistMBID(3), Monitored: true, Monitor: "future"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m2.RefreshWith(ctx, ar2.ID, RefreshOptions{FirstMonitor: "future"}); err != nil {
		t.Fatal(err)
	}
	albums, _ := m2.DB.Q.ListAlbumsForArtist(ctx, ar2.ID)
	if len(albums) != 1 || albums[0].Monitored != 0 {
		t.Errorf("an undated album was monitored as upcoming by \"from now on\": %+v", albums)
	}
}

// TestFirstMonitorSurvivesAFailedFirstRefresh is audit R4-1 (field notes
// item 128): an artist added with "Only albums released from now on" kept
// that choice only in the add's refresh job. When that job failed
// (MusicBrainz busy), the next plain refresh created every album monitored
// and the missing search grabbed the whole back catalogue.
func TestFirstMonitorSurvivesAFailedFirstRefresh(t *testing.T) {
	ctx := context.Background()
	m, _ := testMusic(t)
	ar, err := m.Add(ctx, AddArtist{MBID: testfakes.ArtistMBID(1), Monitored: true, Monitor: "future", MonitorNew: "all",
		Known: &KnownArtist{Name: "The Northern Arc"}})
	if err != nil {
		t.Fatal(err)
	}
	// The add's own job never ran: a plain refresh (04:00, bulk) comes first.
	if _, err := m.Refresh(ctx, ar.ID); err != nil {
		t.Fatal(err)
	}
	albums, _ := m.DB.Q.ListAlbumsForArtist(ctx, ar.ID)
	var past []string
	for _, al := range albums {
		if al.Monitored != 0 && al.ReleaseAt > 0 && al.ReleaseAt < m.today().UnixMilli() {
			past = append(past, al.Title)
		}
	}
	if len(past) > 0 {
		t.Errorf("added with \"from now on\", yet past albums are monitored after a plain refresh: %v", past)
	}
	got, _ := m.DB.Q.GetArtist(ctx, ar.ID)
	if got.FirstMonitor != "" {
		t.Errorf("the first-monitoring choice is still set after the albums were created: %q", got.FirstMonitor)
	}
}
