package inbox

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/library"
	"github.com/stayarrwhile/stayarrwhile/internal/metadata/musicbrainz"
)

// The library side of filing: the guess's artist and album in the library,
// and the album's turn.

// ensureArtist finds the guess's artist in the library, or adds them
// following nothing, so nothing downloads but the album filed. What the
// library refuses comes back as the inbox's own refusal (fromLibrary).
func (s *Service) ensureArtist(ctx context.Context, root dbgen.RootFolder, g Guess) (dbgen.Artist, bool, error) {
	if g.Compilation || musicbrainz.IsVariousArtists(g.ArtistMBID, "") {
		va, err := s.Music.EnsureVariousArtists(ctx, root.ID, 0)
		return va, false, fromLibrary(err, g)
	}
	if ar, err := s.DB.Q.GetArtistByMBID(ctx, g.ArtistMBID); err == nil {
		return ar, false, nil
	} else if !errors.Is(err, sql.ErrNoRows) {
		return dbgen.Artist{}, false, fromLibrary(err, g)
	}
	ar, err := s.Music.Add(ctx, library.AddArtist{MBID: g.ArtistMBID, RootFolderID: root.ID, Monitored: true, Monitor: "none", MonitorNew: "none"})
	var lp *library.Problem
	if errors.As(err, &lp) && lp.Status == 409 {
		// Added meanwhile (another filing, a search): that one is theirs.
		if again, gerr := s.DB.Q.GetArtistByMBID(ctx, g.ArtistMBID); gerr == nil {
			return again, false, nil
		}
	}
	return ar, err == nil, fromLibrary(err, g)
}

// fromLibrary is what the library said, as an inbox refusal in plain words
// with its status (4xx: the owner settles it; 5xx: it can be tried again).
func fromLibrary(err error, g Guess) error {
	var p *Problem
	var lp *library.Problem
	switch {
	case err == nil, errors.As(err, &p):
		return err
	case errors.As(err, &lp) && lp.Status == 404:
		return &Problem{404, "Not on MusicBrainz any more", fmt.Sprintf("MusicBrainz no longer has the page of %s (merged into another artist, or removed), so they can't be added.", g.Artist),
			"Pick another match, or file it by hand."}
	case errors.As(err, &lp):
		return &Problem{lp.Status, lp.Title, lp.Detail, lp.Fix}
	default:
		return &Problem{500, "Couldn't be added to the library", err.Error(), "Try again in a moment; if it keeps failing, the log says more."}
	}
}

// ensureAlbum finds the guess's album among the artist's.
func (s *Service) ensureAlbum(ctx context.Context, ar dbgen.Artist, g Guess) (dbgen.Album, error) {
	if g.Compilation || musicbrainz.IsVariousArtists(g.ArtistMBID, "") {
		al, _, err := s.Music.AddCompilation(ctx, ar.ID, musicbrainz.ReleaseGroup{ID: g.GroupMBID, Title: g.Album}, false)
		return al, fromLibrary(err, g)
	}
	albums, err := s.DB.Q.ListAlbumsForArtist(ctx, ar.ID)
	if err != nil {
		return dbgen.Album{}, fromLibrary(err, g)
	}
	for _, al := range albums {
		if strings.EqualFold(al.Mbid, g.GroupMBID) {
			return al, nil
		}
	}
	return dbgen.Album{}, &Problem{409, "Not among the artist's albums", fmt.Sprintf("%s is not among the albums of %s in the library; the metadata profile may leave its kind out.", g.Album, ar.Name),
		"Check the artist's metadata profile, then file it again."}
}

func (s *Service) turn(ctx context.Context, albumID int64) (func(), bool) {
	if s.Items == nil {
		return func() {}, true
	}
	wait := s.TurnWait
	if wait <= 0 {
		wait = TurnWait
	}
	return s.Items.LockWithin(ctx, "album", albumID, wait)
}

// albumHas says whether the library has files of an album: its tracks
// joined to files, or files recorded against it not joined to tracks (yet:
// an artist without track lists, an import before its refresh).
func (s *Service) albumHas(ctx context.Context, albumID int64) (bool, string) {
	n := 0
	if files, err := s.DB.Q.ListAlbumTrackFiles(ctx, albumID); err == nil {
		n = len(files)
	}
	if recs, err := s.DB.Q.ListTrackFilesForAlbum(ctx, albumID); err == nil && len(recs) > n {
		n = len(recs)
	}
	if n == 0 {
		return false, ""
	}
	return true, fmt.Sprintf("%d %s", n, plural(n, "track", "tracks"))
}
