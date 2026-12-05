package library

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path"
	"strings"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/events"
	"github.com/stayarrwhile/stayarrwhile/internal/metadata/musicbrainz"
	"github.com/stayarrwhile/stayarrwhile/internal/parser"
)

// Various Artists (item 161). MusicBrainz's Various Artists credits every
// compilation there is, so it is never added whole: adding it paged
// through 2,000 near-random compilations and up to 5,000 releases, at one
// request a second, and linked almost none of the owner's. The library
// holds a Various Artists entry with only the compilations chosen
// (AddCompilation), and its refresh reads only theirs.

var errVariousArtists = &Problem{Status: 422, Title: "Various Artists isn't added whole",
	Detail: "MusicBrainz credits every compilation there is to Various Artists, so adding it would bring thousands of albums that aren't yours.",
	Fix:    "Add compilations one at a time: put them in a Various Artists folder in your music folder and add it from Found on disk.",
	Field:  "mbid"}

// EnsureVariousArtists returns the library's Various Artists entry,
// creating it, with no albums, in the music root folder (rootFolderID; 0:
// the first) when there is none. It asks MusicBrainz nothing.
func (m *Music) EnsureVariousArtists(ctx context.Context, rootFolderID, profileID int64) (dbgen.Artist, error) {
	if ar, err := m.DB.Q.GetArtistByMBID(ctx, musicbrainz.VariousArtistsMBID); err == nil {
		return ar, nil
	} else if !errors.Is(err, sql.ErrNoRows) {
		return dbgen.Artist{}, fmt.Errorf("various artists: %w", err)
	}
	root, err := m.musicRoot(ctx, rootFolderID)
	if err != nil {
		return dbgen.Artist{}, err
	}
	if profileID == 0 {
		if profileID, err = m.defaultProfile(ctx, root); err != nil {
			return dbgen.Artist{}, err
		}
	}
	if pr, err := m.Profiles.Get(ctx, profileID); err != nil || pr.Kind != "music" {
		return dbgen.Artist{}, &Problem{Status: 422, Title: "Unknown profile", Detail: "That isn't a music quality profile.", Fix: "Pick a profile from the music list.", Field: "profileId"}
	}
	metaID, err := m.Profiles.DefaultMetadataProfileID(ctx)
	if err != nil {
		return dbgen.Artist{}, err
	}
	mm, _ := m.Settings.MediaManagement(ctx)
	name := musicbrainz.VariousArtistsName
	rootID := root.ID
	ar, err := m.DB.Q.CreateArtist(ctx, dbgen.CreateArtistParams{
		Mbid: musicbrainz.VariousArtistsMBID, Name: name, SortName: name, CleanName: parser.CleanTitle(name),
		Disambiguation: "compilations, added one at a time", ArtistType: "Other", GenresJson: "[]", AltNamesJson: "[]",
		// Never new albums of its own: it holds only what is added to it.
		Monitored: 1, MonitorNew: "none", ProfileID: profileID, MetadataProfileID: metaID, RootFolderID: &rootID,
		Path:    path.Join(strings.ReplaceAll(root.Path, `\`, "/"), ArtistFolder(mm.TrackPattern(), name, mm.ColonReplacement)),
		AddedAt: m.Clock.Now().UnixMilli(), RefreshedAt: m.Clock.Now().UnixMilli(),
	})
	if err != nil {
		// Another add made it meanwhile.
		if again, gerr := m.DB.Q.GetArtistByMBID(ctx, musicbrainz.VariousArtistsMBID); gerr == nil {
			return again, nil
		}
		return dbgen.Artist{}, fmt.Errorf("add various artists: %w", err)
	}
	m.Log.Info("various artists added, for compilations one at a time", "artist_id", ar.ID)
	m.Bus.Publish(EventItemAdded, events.Everyone, ItemEvent{Kind: "artist", ID: ar.ID, Title: ar.Name})
	return ar, nil
}

// AddCompilation puts one compilation (a release group) under Various
// Artists, or returns it when the library has it already. Its releases
// and tracks come with the artist's refresh.
func (m *Music) AddCompilation(ctx context.Context, artistID int64, g musicbrainz.ReleaseGroup, monitored bool) (al dbgen.Album, added bool, err error) {
	if al, err := m.DB.Q.GetAlbumByMBID(ctx, g.ID); err == nil {
		return al, false, nil
	}
	if al, err = m.createAlbum(ctx, artistID, g, monitored); err != nil {
		if again, gerr := m.DB.Q.GetAlbumByMBID(ctx, g.ID); gerr == nil {
			return again, false, nil
		}
		return al, false, err
	}
	m.Bus.Publish(EventMusicChanged, events.Everyone, map[string]any{"artistId": artistID})
	return al, true, nil
}

// refreshCompilations is Various Artists' refresh: each compilation it
// holds that is monitored or has files reads its own releases; its
// catalogue is never read. Albums a Various Artists added whole before
// v0.4.4 brought (unmonitored, no files) are left as they are rather than
// read one by one, thousands of requests.
func (m *Music) refreshCompilations(ctx context.Context, ar dbgen.Artist, step func(FetchState, float64)) (RefreshResult, error) {
	var res RefreshResult
	if ar.FirstMonitor != "" {
		if err := m.DB.Q.SetArtistFirstMonitor(ctx, dbgen.SetArtistFirstMonitorParams{ID: ar.ID}); err != nil {
			m.Log.Warn("clear the artist's first monitoring choice", "artist_id", ar.ID, "err", err)
		}
	}
	albums, err := m.DB.Q.ListAlbumsForArtist(ctx, ar.ID)
	if err != nil {
		return res, err
	}
	var held []dbgen.Album
	for _, al := range albums {
		if al.Monitored != 0 {
			held = append(held, al)
			continue
		}
		if files, err := m.DB.Q.ListTrackFilesForAlbum(ctx, al.ID); err == nil && len(files) > 0 {
			held = append(held, al)
		}
	}
	res.Albums = len(albums)
	g, _ := m.Settings.General(ctx)
	for i, al := range held {
		rs, err := m.MB.ReleasesOfGroup(ctx, al.Mbid)
		if err != nil {
			return res, fmt.Errorf("releases of %s: %w", al.Title, err)
		}
		// In the album's turn, as RefreshWith's (F35 stage 2), not waited
		// for: one being moved or imported waits for the next refresh.
		unlock, ok := m.albumTurn(ctx, al.ID, 0)
		if !ok {
			m.Log.Info("refresh: a compilation's files are being moved; its track lists wait for the next refresh", "album_id", al.ID, "title", al.Title)
			continue
		}
		n, t, err := m.saveReleases(ctx, al, rs, g.Metadata.CertificationCountry)
		if err == nil {
			err = m.adoptFiles(ctx, al.ID)
		}
		unlock()
		if err != nil {
			return res, err
		}
		res.Releases += n
		res.Tracks += t
		step(FetchState{Step: "tracks", Done: i + 1, Total: len(held),
			Message: fmt.Sprintf("Track lists: %d of %d compilations", i+1, len(held))}, 0.35+0.4*float64(i+1)/float64(max(len(held), 1)))
	}
	step(FetchState{Step: "covers", Message: "Fetching covers from the Cover Art Archive"}, 0.8)
	got, missed := m.FetchCovers(ctx, ar.ID, false)
	res.Covers, res.CoverMissed = got, missed
	m.Bus.Publish(EventMusicChanged, events.Everyone, map[string]any{"artistId": ar.ID})
	return res, nil
}
