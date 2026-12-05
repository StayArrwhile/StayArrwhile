package found

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/audio"
	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/library"
	"github.com/stayarrwhile/stayarrwhile/internal/metadata/musicbrainz"
	"github.com/stayarrwhile/stayarrwhile/internal/parser"
	"github.com/stayarrwhile/stayarrwhile/internal/quality"
)

// Found on disk for music (item 105). An artist folder no artist owns is
// added like a film's or a series' folder: matched on MusicBrainz by its
// name (or the artist picked with Match to…), added with its folder where
// it is, and each album folder's audio files recorded against the album
// its name matches. The refresh that follows brings the editions and track
// lists, picks the edition the files complete (FitRelease, item 93) and
// joins each file to its track by its number. Nothing on disk is written.

// addMusic adds a found music folder: an album folder (item 155) by its
// artist, an artist's folder as the artist.
func (s *Service) addMusic(ctx context.Context, r dbgen.FoundOnDisk, in AddInput) (AddResult, error) {
	if s.Music == nil {
		return AddResult{}, &library.Problem{Status: 503, Title: "Music isn't set up", Detail: "This server was started without music.", Fix: "Restart StayArrwhile."}
	}
	monitor := in.Monitor
	if monitor == "" {
		monitor = "existing"
	}
	if monitor != "existing" && monitor != "all" && monitor != "none" {
		return AddResult{}, &library.Problem{Status: 422, Title: "Unknown monitoring option",
			Detail: "An artist from disk monitors the albums it has (existing), every album (all) or none.", Fix: "Pick existing, all or none.", Field: "monitor"}
	}
	// Item 161: Various Artists is never added whole. Its folder's
	// compilations are added one at a time, as is an album folder whose
	// tracks say Various Artists; Match to… Various Artists means the same.
	if isCompilationsFolder(r.Name) || musicbrainz.IsVariousArtists(in.MBID, "") {
		return s.startCompilations(ctx, r, in, monitor)
	}
	if af, ok := s.albumAt(ctx, filepath.FromSlash(r.Path)); ok {
		if musicbrainz.IsVariousArtists(af.artistMBID, af.artist) {
			return s.addOneCompilation(ctx, r, af, in, monitor)
		}
		return s.addAlbumFolder(ctx, r, af, in, monitor)
	}
	return s.addArtist(ctx, r, in, monitor)
}

// addArtist adds a found artist folder.
func (s *Service) addArtist(ctx context.Context, r dbgen.FoundOnDisk, in AddInput, monitor string) (AddResult, error) {
	mbid := strings.ToLower(strings.TrimSpace(in.MBID))
	if mbid == "" {
		var err error
		if mbid, err = s.matchArtist(ctx, r); err != nil {
			return AddResult{}, err
		}
	}
	if musicbrainz.IsVariousArtists(mbid, "") {
		return s.startCompilations(ctx, r, in, monitor)
	}
	first := "none"
	if monitor == "all" {
		first = "all"
	}
	ar, err := s.Music.Add(ctx, library.AddArtist{MBID: mbid, ProfileID: in.ProfileID, RootFolderID: r.RootFolderID, Monitored: true,
		Monitor: first, Path: r.Path})
	if err != nil {
		return AddResult{}, err
	}
	res := AddResult{Kind: "artist", ID: ar.ID, Title: ar.Name, Path: ar.Path}
	l := s.linkAlbums(ctx, ar)
	res.Linked, res.Unlinked = l.files, l.unlinked
	if monitor == "existing" {
		for _, id := range l.albums {
			if err := s.DB.Q.SetAlbumMonitored(ctx, dbgen.SetAlbumMonitoredParams{ID: id, Monitored: 1}); err != nil {
				s.Log.Warn("found on disk: monitor an album with files", "album_id", id, "err", err)
			}
		}
	}
	if s.RefreshArtist != nil {
		s.RefreshArtist(ctx, ar.ID)
	}
	res.Summary = fmt.Sprintf("Added %s from disk · %d %s matched (%d %s)", ar.Name, len(l.albums), plural(len(l.albums), "album folder", "album folders"),
		l.files, plural(l.files, "file", "files"))
	if l.missed > 0 {
		res.Summary += fmt.Sprintf(" · %d %s didn't match an album", l.missed, plural(l.missed, "folder", "folders"))
	}
	if l.files == 0 && l.unlinked > 0 {
		// Loose tracks and no album folder that matched: nothing of theirs
		// is recorded, which "Added" alone hid (item 155).
		res.Summary = fmt.Sprintf("Added %s, but none of the %d %s in its folder matched an album, so none is recorded. Put each album's tracks in a folder named for it, then Look now.",
			ar.Name, l.unlinked, plural(l.unlinked, "track", "tracks"))
	}
	s.history(ctx, "artist", ar.ID, ar.Name, r)
	return res, nil
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

// matchArtist finds the folder's artist on MusicBrainz: the one artist
// called exactly that. None, or more than one, is the owner's pick.
func (s *Service) matchArtist(ctx context.Context, r dbgen.FoundOnDisk) (string, error) {
	name := r.Title
	if name == "" {
		name = r.Name
	}
	return s.matchArtistNamed(ctx, name, false)
}

// matchArtistNamed is matchArtist by a name; inLibrary takes an artist the
// library has already (an album folder's, item 155) rather than refusing.
func (s *Service) matchArtistNamed(ctx context.Context, name string, inLibrary bool) (string, error) {
	pick := &library.Problem{Status: 422, Title: "Pick the artist", Fix: "Use Match to… and pick the artist from MusicBrainz.", Field: "mbid"}
	if s.LookupArtist == nil {
		pick.Detail = "StayArrwhile can't look artists up on MusicBrainz here."
		return "", pick
	}
	found, err := s.LookupArtist(ctx, name)
	if err != nil {
		return "", &library.Problem{Status: 502, Title: "MusicBrainz didn't answer", Detail: err.Error(), Fix: "Try again in a minute."}
	}
	want := parser.CleanTitle(name)
	var hits []library.ArtistLookup
	for _, a := range found {
		if parser.CleanTitle(a.Name) == want {
			hits = append(hits, a)
		}
	}
	switch len(hits) {
	case 1:
		if hits[0].ArtistID != 0 && !inLibrary {
			return "", &library.Problem{Status: 409, Title: "Already in the library", Detail: hits[0].Name + " is already in your library, in another folder.",
				Fix: "Open them from Music; you can ignore this folder."}
		}
		return hits[0].MBID, nil
	case 0:
		pick.Detail = fmt.Sprintf("MusicBrainz has no artist called %q.", name)
	default:
		pick.Detail = fmt.Sprintf("MusicBrainz has %d artists called %q.", len(hits), name)
	}
	return "", pick
}

// TakeInArtistFolder records the audio files already in an artist's
// folder against the albums their folders' names match, where they are
// (item 148): every refresh of an artist, the first after an add from
// Music included, takes in what is on disk, so a complete album isn't
// wanted and downloaded again, as Lidarr does. Various Artists' folder
// holds compilations, added one at a time (item 161). It writes nothing on
// disk, and returns how many files it recorded.
func (s *Service) TakeInArtistFolder(ctx context.Context, ar dbgen.Artist) int {
	if musicbrainz.IsVariousArtists(ar.Mbid, "") || ar.Path == "" {
		return 0
	}
	if st, err := os.Stat(filepath.FromSlash(ar.Path)); err != nil || !st.IsDir() {
		return 0 // no folder yet: nothing to take in
	}
	return s.linkAlbums(ctx, ar).files
}

type albumLinks struct {
	files, unlinked, missed int
	albums                  []int64 // the albums that have files now
}

type audioFile struct {
	path string
	size int64
}

// linkAlbums records each album folder's audio files against the album
// its name matches, where they are.
func (s *Service) linkAlbums(ctx context.Context, ar dbgen.Artist) albumLinks {
	var out albumLinks
	albums, err := s.DB.Q.ListAlbumsForArtist(ctx, ar.ID)
	if err != nil {
		s.Log.Warn("found on disk: the artist's albums", "artist_id", ar.ID, "err", err)
		return out
	}
	dir := filepath.FromSlash(ar.Path)
	entries, err := os.ReadDir(dir)
	if err != nil {
		s.Log.Warn("found on disk: read the artist's folder", "path", ar.Path, "err", err)
		return out
	}
	for _, e := range entries {
		if skipName(e.Name()) {
			continue
		}
		if !e.IsDir() {
			if parser.IsAudioExtension(filepath.Ext(e.Name())) {
				out.unlinked++ // a loose track: no album folder to tell its album
			}
			continue
		}
		files := audioFiles(filepath.Join(dir, e.Name()))
		if len(files) == 0 {
			continue
		}
		al, ok := albumFor(albums, ar.Name, e.Name())
		if !ok {
			out.missed++
			out.unlinked += len(files)
			continue
		}
		n, _ := s.recordAlbumFiles(ctx, al.ID, files, 0) // a busy album waits for the next refresh (182.4)
		out.files += n
		if n > 0 {
			out.albums = append(out.albums, al.ID)
		}
	}
	return out
}

// recordAlbumFiles records audio files against an album, where they are,
// in the album's turn (D-9's class: the album's import waits for it, and
// it for the import), waiting at most wait for it (0: not at all). It says
// how many it recorded, and whether it had the turn.
//
// Item 182.4: an artist refresh took the turn without bound, from a listing
// made before. During a move, which holds every album's turn, it waited the
// whole move and then recorded the old paths; after an MP3 to FLAC import
// it recorded the recycled MP3s, so those tracks were no longer wanted. So
// a file listed but gone by the time the turn comes isn't recorded.
func (s *Service) recordAlbumFiles(ctx context.Context, albumID int64, files []audioFile, wait time.Duration) (int, bool) {
	unlock, ok := s.turn(ctx, "album", albumID, wait)
	if !ok {
		s.Log.Info("found on disk: an album's files are being moved or imported; they wait for the next look", "album_id", albumID)
		return 0, false
	}
	defer unlock()
	now := s.Clock.Now().UnixMilli()
	n := 0
	for _, f := range files {
		st, err := os.Stat(f.path)
		if err != nil || st.IsDir() {
			continue // moved away or recycled since the listing
		}
		if _, err := s.DB.Q.GetMediaFileByPath(ctx, slash(f.path)); err == nil {
			continue // known already: not read again at every refresh (item 148)
		}
		q, info := s.trackQuality(ctx, f.path)
		if _, err := s.DB.Q.CreateMediaFile(ctx, dbgen.CreateMediaFileParams{Kind: "track", ItemID: albumID, Path: slash(f.path), Size: st.Size(),
			QualityID: int64(q.ID), RevisionVersion: 1, LanguagesJson: "[]", MediainfoJson: info, DateAdded: now}); err != nil {
			if !strings.Contains(err.Error(), "UNIQUE") {
				s.Log.Warn("found on disk: record a track file", "path", f.path, "err", err)
			}
			continue
		}
		n++
	}
	return n, true
}

// audioFiles lists a folder's audio files, disc folders included.
func audioFiles(dir string) []audioFile {
	var out []audioFile
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil //nolint:nilerr // a folder we can't read is skipped
		}
		if d.IsDir() {
			if rel, _ := filepath.Rel(dir, p); p != dir && (strings.Count(rel, string(filepath.Separator)) >= 1 || skipName(d.Name())) {
				return filepath.SkipDir
			}
			return nil
		}
		if !parser.IsAudioExtension(filepath.Ext(d.Name())) {
			return nil
		}
		if info, err := d.Info(); err == nil {
			out = append(out, audioFile{p, info.Size()})
		}
		return nil
	})
	return out
}

// trackQuality reads a track's quality from its stream (reading only), or
// from its extension when the reader can't; and the facts as the import
// keeps them.
func (s *Service) trackQuality(ctx context.Context, p string) (quality.Quality, string) {
	reader := s.Audio
	if reader == nil {
		reader = audio.Native{}
	}
	if info, err := reader.Read(ctx, p); err == nil {
		j, _ := json.Marshal(library.TrackInfo{Codec: info.Codec, DurationMs: info.DurationMs, SampleRate: info.SampleRate,
			BitDepth: info.BitDepth, BitRate: info.BitRate, Reader: info.Reader})
		return quality.MusicFromStream(info.Codec, info.BitRate, info.BitDepth), string(j)
	}
	return quality.MusicFromStream(codecOfExt(filepath.Ext(p)), 0, 0), "{}"
}

func codecOfExt(ext string) string {
	switch strings.ToLower(ext) {
	case ".flac":
		return "flac"
	case ".mp3":
		return "mp3"
	case ".m4a", ".aac":
		return "aac"
	case ".alac":
		return "alac"
	case ".ogg", ".oga":
		return "vorbis"
	case ".wav", ".aiff", ".aif":
		return "wav"
	case ".ape":
		return "ape"
	case ".wv":
		return "wavpack"
	case ".wma":
		return "wma"
	}
	return ""
}

var (
	// "2022 - Glass Weather", "2022. Glass Weather"
	yearFirst = regexp.MustCompile(`^((?:19|20)\d{2})\s*[-–.]\s+`)
	// "Glass Weather (2022)", "Glass Weather [2022]"
	yearLast = regexp.MustCompile(`\s*[\(\[]((?:19|20)\d{2})[\)\]]`)
	// "[FLAC]", "{Bandcamp}"
	tagged = regexp.MustCompile(`\s*[\[\{][^\]\}]*[\]\}]`)
	// "(Deluxe Edition)"
	aside = regexp.MustCompile(`\s*\([^)]*\)`)
)

// albumOfFolder reads an album folder's name: its title, the title without
// asides such as "(Deluxe Edition)", and its year.
func albumOfFolder(artist, name string) (title, bare string, year int) {
	n := strings.TrimSpace(name)
	if m := yearFirst.FindStringSubmatch(n); m != nil {
		year, _ = strconv.Atoi(m[1])
		n = n[len(m[0]):]
	}
	if m := yearLast.FindStringSubmatch(n); m != nil {
		if year == 0 {
			year, _ = strconv.Atoi(m[1])
		}
		n = yearLast.ReplaceAllString(n, "")
	}
	n = strings.TrimSpace(tagged.ReplaceAllString(n, ""))
	// "The Northern Arc - Glass Weather"
	if low, a := strings.ToLower(n), strings.ToLower(artist)+" - "; strings.HasPrefix(low, a) {
		n = strings.TrimSpace(n[len(a):])
	}
	return n, strings.TrimSpace(aside.ReplaceAllString(n, "")), year
}

// albumFor picks the album an album folder's name matches: the same title
// (with or without its asides), the same year first, then an album over a
// single or an EP.
func albumFor(albums []dbgen.Album, artist, folder string) (dbgen.Album, bool) {
	title, bare, year := albumOfFolder(artist, folder)
	want, wantBare := parser.CleanTitle(title), parser.CleanTitle(bare)
	best, bestScore := dbgen.Album{}, -1
	for _, al := range albums {
		c := parser.CleanTitle(al.Title)
		if c != want && c != wantBare {
			continue
		}
		score := 1
		if year > 0 && al.Year == int64(year) {
			score += 4
		}
		if al.PrimaryType == "album" {
			score += 2
		}
		if c == want {
			score++
		}
		if score > bestScore {
			best, bestScore = al, score
		}
	}
	return best, bestScore >= 0
}
