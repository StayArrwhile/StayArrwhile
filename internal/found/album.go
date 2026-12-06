package found

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/stayarrwhile/stayarrwhile/internal/audio"
	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/library"
	"github.com/stayarrwhile/stayarrwhile/internal/metadata/musicbrainz"
	"github.com/stayarrwhile/stayarrwhile/internal/parser"
)

// An album folder put straight into a music root (item 155): "1990 -
// Painkiller", one album's tracks. Found on disk took every folder of a
// music root for an artist's, so Add made that album folder the artist's
// folder, where every album later monitored would have downloaded, and
// matched no album in it. Now a folder whose tracks sit in it (or in disc
// folders), or whose name reads "year - title", is an album: its row says
// so, and Add puts the artist in the music root, named by the naming
// rules, and records the album's files where they are. Nothing on disk is
// written; sorting and renaming are F36.

// discFolder: "CD1", "Disc 2", "disk 3".
var discFolder = regexp.MustCompile(`(?i)^(?:cd|dis[ck])[\s._-]*\d+`)

// albumFolder is what an album folder and its tracks' tags say.
type albumFolder struct {
	name   string // the folder's own name
	title  string // the album: its tags', else read from the folder's name
	year   int
	artist string // its tags' album artist (else artist); "" when they don't agree or say
	// MusicBrainz ids in the tags, when every track read agrees.
	artistMBID, groupMBID string
	fromTags              bool // the title is the tags'
	files                 []audioFile
}

// shape counts a folder's audio files that sit in it, and its subfolders
// holding audio: disc folders and others.
func shape(dir string) (direct []audioFile, discs, others int) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, 0, 0
	}
	for _, e := range entries {
		if skipName(e.Name()) {
			continue
		}
		p := filepath.Join(dir, e.Name())
		if !e.IsDir() {
			if parser.IsAudioExtension(filepath.Ext(e.Name())) {
				if info, err := e.Info(); err == nil {
					direct = append(direct, audioFile{p, info.Size()})
				}
			}
			continue
		}
		if n, _, _ := contents(slash(p), true); n == 0 {
			continue
		}
		if discFolder.MatchString(e.Name()) {
			discs++
		} else {
			others++
		}
	}
	return direct, discs, others
}

// albumAt reads a music root's folder as one album, when it is one: its
// tracks sit in it or in disc folders, or its name reads "year - title".
// A folder with tracks beside folders of their own is an artist's, unless
// those tracks' tags name the folder's own album.
func (s *Service) albumAt(ctx context.Context, dir string) (albumFolder, bool) {
	name := filepath.Base(dir)
	direct, discs, others := shape(dir)
	named := yearFirst.MatchString(name)
	switch {
	case named || (others == 0 && (len(direct) > 0 || discs > 0)):
		return s.readAlbum(ctx, dir, audioFiles(dir)), true
	case len(direct) > 0:
		af := s.readAlbum(ctx, dir, direct)
		folderTitle, _, _ := albumOfFolder(af.artist, name)
		if !af.fromTags || parser.CleanTitle(af.title) != parser.CleanTitle(folderTitle) {
			return albumFolder{}, false
		}
		af.files = audioFiles(dir) // its other folders' tracks too (a bonus disc)
		return af, true
	}
	return albumFolder{}, false
}

// readAlbum reads the album's tags from a few of its tracks.
func (s *Service) readAlbum(ctx context.Context, dir string, files []audioFile) albumFolder {
	sort.Slice(files, func(i, j int) bool { return files[i].path < files[j].path })
	af := albumFolder{name: filepath.Base(dir), files: files}
	reader := s.Audio
	if reader == nil {
		reader = audio.Native{}
	}
	var tags []audio.Tags
	for _, f := range files[:min(3, len(files))] {
		if info, err := reader.Read(ctx, f.path); err == nil {
			tags = append(tags, info.Tags)
		}
	}
	agreed := func(of func(audio.Tags) string) string {
		v := ""
		for i, t := range tags {
			x := strings.TrimSpace(of(t))
			if x == "" || (i > 0 && !strings.EqualFold(x, v)) {
				return ""
			}
			v = x
		}
		return v
	}
	af.artist = agreed(func(t audio.Tags) string {
		if t.AlbumArtist != "" {
			return t.AlbumArtist
		}
		return t.Artist
	})
	af.title = agreed(func(t audio.Tags) string { return t.Album })
	af.artistMBID = strings.ToLower(agreed(func(t audio.Tags) string { return t.MBArtistID }))
	af.groupMBID = strings.ToLower(agreed(func(t audio.Tags) string { return t.MBReleaseGroupID }))
	if d := agreed(func(t audio.Tags) string { return t.Date }); len(d) >= 4 {
		af.year, _ = strconv.Atoi(d[:4])
	}
	title, _, year := albumOfFolder(af.artist, af.name)
	af.fromTags = af.title != ""
	if !af.fromTags {
		af.title = title
	}
	if af.year == 0 {
		af.year = year
	}
	return af
}

// note is the row's line on the Found on disk page.
func (af albumFolder) note() string {
	what := af.title
	if af.year > 0 {
		what = fmt.Sprintf("%s (%d)", af.title, af.year)
	}
	if af.artist == "" {
		return "This looks like an album: " + what + ". Its tracks don't name the artist: pick them with Match to…"
	}
	return "This looks like an album: " + what + ", " + af.artist + ". Add adds the artist and keeps these files where they are."
}

// compilationNote is an album folder's line when its tracks say Various
// Artists (item 161).
func (af albumFolder) compilationNote() string {
	what := af.title
	if af.year > 0 {
		what = fmt.Sprintf("%s (%d)", af.title, af.year)
	}
	return "This looks like a compilation: " + what + ". Add looks it up on MusicBrainz on its own, never Various Artists' whole catalogue, and keeps these files where they are."
}

// sameLeftovers says whether a Various Artists folder's note (an add's,
// with why each wasn't added) still names just these compilations and
// loose tracks, so a scan keeps its reasons.
func sameLeftovers(note string, todo []leftover, stray int) bool {
	if len(todo) == 0 || !strings.HasPrefix(note, "Compilations: ") || !strings.Contains(note, " Not in the library yet: ") {
		return false
	}
	for _, l := range todo {
		if !strings.Contains(note, l.name) {
			return false
		}
	}
	if strings.Count(note, "; ") != len(todo)-1 {
		return false
	}
	return strings.Contains(note, " sit in the folder itself") == (stray > 0) &&
		(stray == 0 || strings.Contains(note, fmt.Sprintf(" %d %s sit", stray, plural(stray, "track", "tracks"))))
}

// readMusicRow keeps a music folder's row current at every scan: an album
// folder is titled by its artist, so Add and Match to… look them up, and
// its note says what it is; an artist's folder by its name.
func (s *Service) readMusicRow(ctx context.Context, r dbgen.FoundOnDisk, have map[string]bool) {
	title, year, note := strings.TrimSpace(r.Name), int64(0), ""
	switch af, ok := s.albumAt(ctx, filepath.FromSlash(r.Path)); {
	case isCompilationsFolder(r.Name):
		// Item 161: a Various Artists folder. Its row keeps what an add
		// found out about the compilations still in it, until they change.
		units, stray := compilationsIn(filepath.FromSlash(r.Path))
		var todo []leftover
		for _, u := range left(units, have) {
			todo = append(todo, leftover{name: u.name})
		}
		title, note = musicbrainz.VariousArtistsName, compilationsNote(todo, stray)
		if strings.HasPrefix(r.Note, "Adding: ") || sameLeftovers(r.Note, todo, stray) {
			note = r.Note
		}
	case ok && musicbrainz.IsVariousArtists(af.artistMBID, af.artist):
		title, year, note = musicbrainz.VariousArtistsName, int64(af.year), af.compilationNote()
	case ok:
		title, year, note = af.artist, int64(af.year), af.note()
	case strings.HasPrefix(r.Note, notSure):
		// An artist folder Add all looked up and MusicBrainz couldn't
		// settle: it says why until the owner adds or matches it.
		note = r.Note
	}
	if title == r.Title && year == r.Year && note == r.Note {
		return
	}
	if err := s.DB.Q.SetFoundGuess(ctx, dbgen.SetFoundGuessParams{ID: r.ID, Title: title, Year: year, Note: note}); err != nil {
		s.Log.Warn("found on disk: read a music folder", "path", r.Path, "err", err)
	}
}

// addAlbumFolder adds an album folder's artist, or finds them in the
// library, and records the album's files where they are.
func (s *Service) addAlbumFolder(ctx context.Context, r dbgen.FoundOnDisk, af albumFolder, in AddInput, monitor string) (AddResult, error) {
	mbid := strings.ToLower(strings.TrimSpace(in.MBID))
	if mbid == "" {
		mbid = af.artistMBID
	}
	if mbid == "" {
		if af.artist == "" {
			return AddResult{}, &library.Problem{Status: 422, Title: "Pick the artist", Field: "mbid",
				Detail: fmt.Sprintf("The tracks in %s don't name their artist.", r.Name), Fix: "Use Match to… and pick the artist from MusicBrainz."}
		}
		var err error
		if mbid, err = s.matchArtistNamed(ctx, af.artist, true); err != nil {
			return AddResult{}, err
		}
	}
	ar, err := s.DB.Q.GetArtistByMBID(ctx, mbid)
	added := err != nil
	if added {
		first := "none"
		if monitor == "all" {
			first = "all"
		}
		// No path: the artist's folder is the music root's, named by the
		// naming rules, not the album's.
		if ar, err = s.Music.Add(ctx, library.AddArtist{MBID: mbid, ProfileID: in.ProfileID, RootFolderID: r.RootFolderID, Monitored: true, Monitor: first}); err != nil {
			return AddResult{}, err
		}
	}
	res := AddResult{Kind: "artist", ID: ar.ID, Title: ar.Name, Path: ar.Path}
	albums, err := s.DB.Q.ListAlbumsForArtist(ctx, ar.ID)
	if err != nil {
		return res, fmt.Errorf("the artist's albums: %w", err)
	}
	al, ok := af.match(albums, ar.Name)
	verb := "Added " + ar.Name
	if !added {
		verb = ar.Name + " is in the library already"
	}
	if !ok {
		res.Unlinked = len(af.files)
		res.Summary = fmt.Sprintf("%s · %s didn't match any of their albums, so its files aren't recorded. Use Match to… if it's another artist's.", verb, af.title)
	} else {
		n, ok := s.recordAlbumFiles(ctx, al.ID, af.files, s.addWait())
		if !ok {
			return res, beingMoved(ctx, al.Title)
		}
		res.Linked = n
		res.Unlinked = len(af.files) - res.Linked
		if monitor != "none" {
			if err := s.DB.Q.SetAlbumMonitored(ctx, dbgen.SetAlbumMonitoredParams{ID: al.ID, Monitored: 1}); err != nil {
				s.Log.Warn("found on disk: monitor an album with files", "album_id", al.ID, "err", err)
			}
		}
		res.Summary = fmt.Sprintf("%s · %s matched (%d %s, kept where they are)", verb, al.Title, res.Linked, plural(res.Linked, "file", "files"))
	}
	if s.RefreshArtist != nil {
		s.RefreshArtist(ctx, ar.ID)
	}
	s.history(ctx, "artist", ar.ID, ar.Name, r)
	return res, nil
}

// match finds the album: by the tags' MusicBrainz id, then their title,
// then the folder's name.
func (af albumFolder) match(albums []dbgen.Album, artist string) (dbgen.Album, bool) {
	if af.groupMBID != "" {
		for _, al := range albums {
			if strings.EqualFold(al.Mbid, af.groupMBID) {
				return al, true
			}
		}
	}
	name := af.title
	if af.year > 0 {
		name = fmt.Sprintf("%s (%d)", af.title, af.year)
	}
	if al, ok := albumFor(albums, artist, name); ok {
		return al, true
	}
	return albumFor(albums, artist, af.name)
}
