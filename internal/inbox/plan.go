package inbox

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/stayarrwhile/stayarrwhile/internal/importer"
	"github.com/stayarrwhile/stayarrwhile/internal/library"
	"github.com/stayarrwhile/stayarrwhile/internal/quality"
	"github.com/stayarrwhile/stayarrwhile/internal/settings"
)

// The plan says where each file would go: <music root>/<artist folder>/
// the library's music pattern, as an import names an album's tracks. It
// only reads (whether anything is at a destination); filing it is a step
// of its own, which checks it all again.

// Move is one file's way from the inbox into the library.
type Move struct {
	From  string `json:"from"`
	To    string `json:"to"`
	Disc  int    `json:"disc"`
	Track int    `json:"track"`
	Title string `json:"title"`
}

// Plan is how a unit would be filed, as its best guess.
type Plan struct {
	ArtistMBID   string `json:"artistMbid"`
	Artist       string `json:"artist"`
	ArtistFolder string `json:"artistFolder"`
	NewArtist    bool   `json:"newArtist"` // the artist isn't in the library yet
	GroupMBID    string `json:"groupMbid"`
	Album        string `json:"album"`
	Year         int    `json:"year"`
	ReleaseMBID  string `json:"releaseMbid"`
	Release      string `json:"release"`
	Moves        []Move `json:"moves"`
	// Left are audio files that match none of the edition's tracks: they
	// stay in the inbox.
	Left []string `json:"left"`
	// Tracks is how many the edition has; Complete, whether the files
	// cover them all. Only a complete album is monitored when filed, so a
	// partial one never starts downloads of the rest.
	Tracks   int  `json:"tracks"`
	Complete bool `json:"complete"`
	// Problems say why it can't be filed as planned (a file in the way).
	Problems []string `json:"problems"`
}

// Library is what a plan needs to know about the library.
type Library struct {
	Root  string // the music root folder's path
	Inbox string // the inbox's path
	MM    settings.MediaManagement
	// ArtistPath is a library artist's folder, by MusicBrainz id.
	ArtistPath func(mbid string) (string, bool)
}

// PlanFor plans filing a unit as a guess. af is the unit's files as read.
func PlanFor(lib Library, g Guess, af *importer.AlbumFolder) Plan {
	p := Plan{ArtistMBID: g.ArtistMBID, Artist: g.Artist, GroupMBID: g.GroupMBID, Album: g.Album, Year: g.Year,
		ReleaseMBID: g.ReleaseMBID, Release: g.Release, Tracks: g.Tracks, Moves: []Move{}, Left: []string{}, Problems: []string{}}
	pattern, colon := lib.MM.TrackPattern(), lib.MM.ColonReplacement
	if path, ok := lib.ArtistPath(g.ArtistMBID); ok && path != "" {
		p.ArtistFolder = filepath.FromSlash(path)
	} else {
		p.NewArtist = true
		p.ArtistFolder = filepath.Join(lib.Root, filepath.FromSlash(library.ArtistFolder(pattern, g.Artist, colon)))
	}
	discs := 1
	for _, r := range g.match.Match.Rows {
		discs = max(discs, r.Disc)
	}
	used := map[string]bool{}
	for _, r := range g.match.Match.Rows {
		if r.File == "" || r.Score < importer.TrackThreshold {
			continue
		}
		from := filepath.Join(af.Dir, filepath.FromSlash(r.File))
		used[from] = true
		q := ""
		if info, ok := af.Info(from); ok {
			q = quality.MusicFromStream(info.Codec, info.BitRate, info.BitDepth).Name
		}
		rel := library.TrackPath(pattern, library.TrackNaming{Artist: g.Artist, Album: g.Album, Year: g.Year, Disc: r.Disc, Discs: discs,
			Track: r.Number, Title: r.Title, Quality: q}, colon)
		to := filepath.Join(p.ArtistFolder, filepath.FromSlash(rel)) + strings.ToLower(filepath.Ext(from))
		p.Moves = append(p.Moves, Move{From: from, To: to, Disc: r.Disc, Track: r.Number, Title: r.Title})
	}
	for _, f := range af.Paths() {
		if !used[f] {
			p.Left = append(p.Left, f)
		}
	}
	sort.Strings(p.Left)
	p.Complete = len(p.Moves) > 0 && len(p.Moves) == p.Tracks
	p.Problems = check(lib, p)
	return p
}

// check finds why a plan can't be filed as it is: a destination that
// exists (any file, the library's or not: nothing is ever overwritten),
// two files for one name, a path outside the music root or the inbox, or
// a track that isn't an ordinary file (a link to a file elsewhere: filing
// it would put the link, not the music, in the library).
func check(lib Library, p Plan) []string {
	out := []string{}
	if len(p.Moves) == 0 {
		return append(out, "No file matches a track of the album, so there is nothing to file.")
	}
	seen := map[string]string{}
	for _, m := range p.Moves {
		if !inside(lib.Inbox, m.From) {
			out = append(out, fmt.Sprintf("%s isn't in the inbox.", m.From))
		}
		if fi, err := os.Lstat(m.From); err == nil && !fi.Mode().IsRegular() {
			out = append(out, fmt.Sprintf("%s is a link or another special file, not the music itself; only ordinary files are filed (copy the file itself into the inbox).",
				filepath.Base(m.From)))
		}
		if !inside(lib.Root, m.To) || inside(lib.Inbox, m.To) {
			out = append(out, fmt.Sprintf("%s would land outside the music folder.", m.To))
		}
		key := strings.ToLower(m.To)
		if other, ok := seen[key]; ok {
			out = append(out, fmt.Sprintf("%s and %s would both be named %s.", filepath.Base(other), filepath.Base(m.From), filepath.Base(m.To)))
		}
		seen[key] = m.From
		if _, err := os.Lstat(m.To); err == nil {
			out = append(out, fmt.Sprintf("A file is already at %s; nothing is ever filed over another file.", m.To))
		}
	}
	return out
}

// inside says whether path is dir or under it.
func inside(dir, path string) bool {
	rel, err := filepath.Rel(filepath.Clean(dir), filepath.Clean(path))
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}
