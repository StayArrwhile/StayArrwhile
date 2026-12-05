// Package musicscan is a read-only dry run over a folder of music (phase 8):
// it reads folder names and each audio file's tags and length, finds the
// album on MusicBrainz, and scores the files against its editions with the
// import's own matcher. It writes nothing anywhere: no database, no cover,
// no sidecar, no temp file. The caller decides where the report goes.
package musicscan

import (
	"context"
	"fmt"
	"io/fs"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/audio"
	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/importer"
	"github.com/stayarrwhile/stayarrwhile/internal/metadata/musicbrainz"
	"github.com/stayarrwhile/stayarrwhile/internal/parser"
	"github.com/stayarrwhile/stayarrwhile/internal/quality"
)

// Options for a scan.
type Options struct {
	Root   string
	Reader audio.Reader
	MB     *musicbrainz.Client
	// Progress, if set, hears about each folder.
	Progress func(folder string)
}

// Report is the dry run's result. Folder paths are relative to the root.
type Report struct {
	Root        string            `json:"root"`
	Started     time.Time         `json:"started"`
	TookMs      int64             `json:"tookMs"`
	Totals      Totals            `json:"totals"`
	Folders     []Folder          `json:"folders"`
	MusicBrainz musicbrainz.Stats `json:"musicBrainz"`
	Threshold   int               `json:"threshold"`
	Note        string            `json:"note"`
}

// Totals counts the report.
type Totals struct {
	Folders       int `json:"folders"`
	AudioFiles    int `json:"audioFiles"`
	Readable      int `json:"readable"`
	Artists       int `json:"artists"`       // found on MusicBrainz
	Albums        int `json:"albums"`        // release groups found
	WouldImport   int `json:"wouldImport"`   // confident enough to import on their own
	NeedsYou      int `json:"needsYou"`      // would wait with a comparison
	NotFound      int `json:"notFound"`      // no artist or album on MusicBrainz
	Unreadable    int `json:"unreadable"`    // folders with no file the reader could read
	Tracks        int `json:"tracks"`        // tracks of the chosen editions
	TracksMatched int `json:"tracksMatched"` // with a file scoring at least the track threshold
}

// Ref names a MusicBrainz entity.
type Ref struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Extra string `json:"extra,omitempty"`
}

// Folder is one album folder.
type Folder struct {
	Folder       string               `json:"folder"`
	AudioFiles   int                  `json:"audioFiles"`
	Readable     int                  `json:"readable"`
	Unreadable   []string             `json:"unreadable,omitempty"`
	Format       string               `json:"format"`
	Artist       string               `json:"artist"`
	Album        string               `json:"album"`
	Year         int                  `json:"year,omitempty"`
	From         string               `json:"from"` // tags | folder name | MusicBrainz ids in the tags
	MBArtist     *Ref                 `json:"mbArtist,omitempty"`
	ReleaseGroup *Ref                 `json:"releaseGroup,omitempty"`
	Result       *importer.DryRun     `json:"result,omitempty"`
	Verdict      string               `json:"verdict"` // would import | needs you | not found | unreadable
	Note         string               `json:"note,omitempty"`
	Tags         []TagLine            `json:"tags,omitempty"`
	match        *importer.AlbumMatch // shortcut for totals
}

// TagLine is what one file's tags say.
type TagLine struct {
	Track      int    `json:"track,omitempty"`
	Disc       int    `json:"disc,omitempty"`
	Title      string `json:"title,omitempty"`
	DurationMs int64  `json:"durationMs"`
	Codec      string `json:"codec"`
	BitRate    int64  `json:"bitRate,omitempty"`
	Reader     string `json:"reader"`
}

var discFolder = regexp.MustCompile(`(?i)^(?:cd|dis[ck])[\s._-]*\d{1,2}$`)

// Scan runs the dry run.
func Scan(ctx context.Context, o Options) (*Report, error) {
	rep := &Report{Root: o.Root, Started: time.Now().UTC(), Threshold: importer.MatchThreshold,
		Note: "Dry run: nothing was written, moved, renamed or tagged, and nothing was imported."}
	dirs, err := albumDirs(o.Root)
	if err != nil {
		return nil, err
	}
	s := &scanner{o: o, artists: map[string]*musicbrainz.Artist{}, groups: map[string][]musicbrainz.ReleaseGroup{}}
	for _, dir := range dirs {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		rel, _ := filepath.Rel(o.Root, dir)
		if o.Progress != nil {
			o.Progress(rel)
		}
		f := s.folder(ctx, dir, filepath.ToSlash(rel))
		rep.Folders = append(rep.Folders, f)
	}
	for _, f := range rep.Folders {
		t := &rep.Totals
		t.Folders++
		t.AudioFiles += f.AudioFiles
		t.Readable += f.Readable
		if f.ReleaseGroup != nil {
			t.Albums++
		}
		switch f.Verdict {
		case "would import":
			t.WouldImport++
		case "needs you":
			t.NeedsYou++
		case "not found":
			t.NotFound++
		case "unreadable":
			t.Unreadable++
		}
		if f.match != nil {
			t.Tracks += f.match.Tracks
			t.TracksMatched += f.match.Matched
		}
	}
	rep.Totals.Artists = s.foundArtists()
	if o.MB != nil {
		rep.MusicBrainz = o.MB.Stats()
	}
	rep.TookMs = time.Since(rep.Started).Milliseconds()
	return rep, nil
}

// albumDirs lists the folders that hold audio files (a "CD2" folder counts
// as its parent's).
func albumDirs(root string) ([]string, error) {
	seen := map[string]bool{}
	err := filepath.WalkDir(root, func(p string, de fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if de.IsDir() || !parser.IsAudioExtension(filepath.Ext(p)) {
			return nil
		}
		dir := filepath.Dir(p)
		if discFolder.MatchString(filepath.Base(dir)) && dir != root {
			dir = filepath.Dir(dir)
		}
		seen[dir] = true
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("list %s: %w", root, err)
	}
	out := make([]string, 0, len(seen))
	for d := range seen {
		out = append(out, d)
	}
	sort.Strings(out)
	return out, nil
}

type scanner struct {
	o       Options
	mu      sync.Mutex
	artists map[string]*musicbrainz.Artist // by normalised name (nil = not found)
	groups  map[string][]musicbrainz.ReleaseGroup
}

func (s *scanner) foundArtists() int {
	n := 0
	for _, a := range s.artists {
		if a != nil {
			n++
		}
	}
	return n
}

func (s *scanner) folder(ctx context.Context, dir, rel string) Folder {
	f := Folder{Folder: rel}
	af, err := importer.ReadAlbumFolder(ctx, s.o.Reader, dir)
	if err != nil {
		f.Verdict, f.Note = "unreadable", err.Error()
		return f
	}
	infos := af.Infos()
	f.AudioFiles, f.Readable, f.Unreadable = af.All, len(infos), af.Problems
	for _, in := range infos {
		f.Tags = append(f.Tags, TagLine{Track: in.Tags.Track, Disc: in.Tags.Disc, Title: in.Tags.Title, DurationMs: in.DurationMs,
			Codec: in.Codec, BitRate: in.BitRate, Reader: in.Reader})
	}
	f.Format = format(infos)
	f.Artist, f.Album, f.Year, f.From = Identify(infos, filepath.Base(dir))
	if len(infos) == 0 {
		f.Verdict, f.Note = "unreadable", "no audio file could be read"
		return f
	}
	if s.o.MB == nil {
		f.Verdict, f.Note = "not found", "MusicBrainz isn't set up"
		return f
	}
	rgID := vote(infos, func(t audio.Tags) string { return t.MBReleaseGroupID })
	var releases []musicbrainz.Release
	if rgID != "" {
		f.From = "MusicBrainz ids in the tags"
		releases, err = s.o.MB.ReleasesOfGroup(ctx, rgID)
		if err != nil {
			f.Verdict, f.Note = "not found", "MusicBrainz: "+err.Error()
			return f
		}
		if len(releases) > 0 && releases[0].ReleaseGroup != nil {
			g := releases[0].ReleaseGroup
			f.ReleaseGroup = &Ref{ID: g.ID, Name: g.Title, Extra: groupExtra(*g)}
		} else {
			f.ReleaseGroup = &Ref{ID: rgID}
		}
	} else {
		if f.Artist == "" || f.Album == "" {
			f.Verdict, f.Note = "not found", "neither the tags nor the folder name say the artist and album"
			return f
		}
		ar, err := s.artist(ctx, f.Artist)
		if err != nil {
			f.Verdict, f.Note = "not found", "MusicBrainz: "+err.Error()
			return f
		}
		if ar == nil {
			f.Verdict, f.Note = "not found", fmt.Sprintf("MusicBrainz has no artist called %q", f.Artist)
			return f
		}
		f.MBArtist = &Ref{ID: ar.ID, Name: ar.Name, Extra: strings.Trim(ar.Type+" · "+ar.Country, " ·")}
		groups, err := s.releaseGroups(ctx, ar.ID, f.Album)
		if err != nil {
			f.Verdict, f.Note = "not found", "MusicBrainz: "+err.Error()
			return f
		}
		g := pickGroup(groups, f.Album, f.Year)
		if g == nil {
			f.Verdict, f.Note = "not found", fmt.Sprintf("none of %s's %d release groups is called %q", ar.Name, len(groups), f.Album)
			return f
		}
		f.ReleaseGroup = &Ref{ID: g.ID, Name: g.Title, Extra: groupExtra(*g)}
		releases, err = s.o.MB.ReleasesOfGroup(ctx, g.ID)
		if err != nil {
			f.Verdict, f.Note = "not found", "MusicBrainz: "+err.Error()
			return f
		}
	}
	dr, ok := af.Match(Candidates(releases))
	if !ok {
		f.Verdict, f.Note = "not found", "MusicBrainz has no track list for this album yet"
		return f
	}
	f.Result, f.match = &dr, &dr.Match
	if dr.WouldImport {
		f.Verdict = "would import"
	} else {
		f.Verdict = "needs you"
	}
	return f
}

func (s *scanner) artist(ctx context.Context, name string) (*musicbrainz.Artist, error) {
	key := Norm(name)
	s.mu.Lock()
	a, ok := s.artists[key]
	s.mu.Unlock()
	if ok {
		return a, nil
	}
	hits, err := s.o.MB.SearchArtists(ctx, name, 5)
	if err != nil {
		return nil, err
	}
	for i := range hits {
		if Norm(hits[i].Name) == key {
			a = &hits[i]
			break
		}
	}
	if a == nil && len(hits) > 0 && hits[0].Score >= 95 {
		a = &hits[0]
	}
	s.mu.Lock()
	s.artists[key] = a
	s.mu.Unlock()
	return a, nil
}

func (s *scanner) releaseGroups(ctx context.Context, artistID, album string) ([]musicbrainz.ReleaseGroup, error) {
	if musicbrainz.IsVariousArtists(artistID, "") {
		// Item 161: never Various Artists' whole catalogue; the compilation
		// by its title.
		return s.o.MB.SearchReleaseGroups(ctx, album, artistID, 10)
	}
	s.mu.Lock()
	g, ok := s.groups[artistID]
	s.mu.Unlock()
	if ok {
		return g, nil
	}
	g, err := s.o.MB.ReleaseGroups(ctx, artistID)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	s.groups[artistID] = g
	s.mu.Unlock()
	return g, nil
}

// Identify says which artist and album the folder holds: the tags'
// majority, else the folder name ("Artist - Album (Year)").
func Identify(infos []audio.Info, folderName string) (artist, album string, year int, from string) {
	artist = vote(infos, func(t audio.Tags) string {
		if t.AlbumArtist != "" {
			return t.AlbumArtist
		}
		return t.Artist
	})
	album = vote(infos, func(t audio.Tags) string { return t.Album })
	if y := vote(infos, func(t audio.Tags) string {
		if len(t.Date) >= 4 {
			return t.Date[:4]
		}
		return ""
	}); y != "" {
		year, _ = strconv.Atoi(y)
	}
	from = "tags"
	if artist == "" || album == "" {
		p := parser.ParseMusic(folderName)
		if artist == "" {
			artist = p.Artist
		}
		if album == "" {
			album = p.Album
		}
		if year == 0 {
			year = p.Year
		}
		from = "folder name"
	}
	return artist, album, year, from
}

// vote returns the most common non-empty value.
func vote(infos []audio.Info, pick func(audio.Tags) string) string {
	counts := map[string]int{}
	best, n := "", 0
	for _, in := range infos {
		v := strings.TrimSpace(pick(in.Tags))
		if v == "" {
			continue
		}
		counts[v]++
		if counts[v] > n {
			best, n = v, counts[v]
		}
	}
	return best
}

// pickGroup finds the release group titled album, preferring albums and EPs
// and the year in the tags.
func pickGroup(groups []musicbrainz.ReleaseGroup, album string, year int) *musicbrainz.ReleaseGroup {
	want := Norm(album)
	var best *musicbrainz.ReleaseGroup
	bestScore := 0
	for i := range groups {
		g := &groups[i]
		score := 0
		switch n := Norm(g.Title); {
		case n == want:
			score = 10
		case strings.HasPrefix(n, want) || strings.HasPrefix(want, n):
			score = 5
		default:
			continue
		}
		if g.PrimaryType == "Album" || g.PrimaryType == "EP" {
			score += 2
		}
		if year > 0 && strings.HasPrefix(g.FirstReleaseDate, strconv.Itoa(year)) {
			score += 3
		}
		if len(g.SecondaryTypes) == 0 {
			score++
		}
		if score > bestScore {
			best, bestScore = g, score
		}
	}
	return best
}

var nonWord = regexp.MustCompile(`[^a-z0-9]+`)

// Norm is a name as the dry run compares names: transliterated, lower case,
// "&" as "and", and only letters and digits.
func Norm(s string) string {
	s = strings.ToLower(parser.Transliterate(s))
	s = strings.ReplaceAll(s, "&", " and ")
	return strings.TrimSpace(nonWord.ReplaceAllString(s, " "))
}

func groupExtra(g musicbrainz.ReleaseGroup) string {
	parts := []string{g.PrimaryType}
	parts = append(parts, g.SecondaryTypes...)
	if g.FirstReleaseDate != "" {
		parts = append(parts, g.FirstReleaseDate)
	}
	return strings.Join(parts, " · ")
}

// Candidates turns MusicBrainz releases into the matcher's editions, the
// way the library saves them (track numbers by position).
func Candidates(releases []musicbrainz.Release) []importer.Candidate {
	var out []importer.Candidate
	var nextTrack int64
	for i, r := range releases {
		rel := dbgen.AlbumRelease{ID: int64(i + 1), Mbid: r.ID, Title: r.Title, Disambiguation: r.Disambiguation, Status: r.Status,
			Country: r.Country, Date: r.Date, Formats: r.Formats(), Label: r.Label(), TrackCount: int64(r.TrackCount()),
			DiscCount: int64(max(len(r.Media), 1)), DurationMs: r.Duration()}
		c := importer.Candidate{Release: rel}
		pos := 0
		for di, md := range r.Media {
			disc := md.Position
			if disc == 0 {
				disc = di + 1
			}
			for ti, t := range md.Tracks {
				pos++
				num := t.Position
				if num == 0 {
					num = ti + 1
				}
				l := t.Length
				if l == 0 {
					l = t.Recording.Length
				}
				title := t.Title
				if title == "" {
					title = t.Recording.Title
				}
				nextTrack++
				c.Tracks = append(c.Tracks, dbgen.Track{ID: nextTrack, ReleaseID: rel.ID, Mbid: t.ID, RecordingMbid: t.Recording.ID,
					Disc: int64(disc), Number: int64(num), Position: int64(pos), Title: title, DurationMs: l})
			}
		}
		out = append(out, c)
	}
	return out
}

// format names the folder's most common quality ("MP3-320", "FLAC 24/96").
func format(infos []audio.Info) string {
	counts := map[string]int{}
	best, n := "", 0
	for _, in := range infos {
		q := quality.MusicFromStream(in.Codec, in.BitRate, in.BitDepth)
		name := q.Name
		if in.SampleRate > 0 && in.BitDepth > 16 {
			name = fmt.Sprintf("%s (%d-bit/%g kHz)", name, in.BitDepth, float64(in.SampleRate)/1000)
		}
		counts[name]++
		if counts[name] > n {
			best, n = name, counts[name]
		}
	}
	return best
}
