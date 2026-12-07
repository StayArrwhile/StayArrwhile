package importer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/stayarrwhile/stayarrwhile/internal/audio"
	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/decision"
	"github.com/stayarrwhile/stayarrwhile/internal/events"
	"github.com/stayarrwhile/stayarrwhile/internal/library"
	"github.com/stayarrwhile/stayarrwhile/internal/parser"
	"github.com/stayarrwhile/stayarrwhile/internal/quality"
	"github.com/stayarrwhile/stayarrwhile/internal/settings"
)

// Music import (phase 8). Each audio file's tags and length are read
// (never written), matched to the tracks of the album's releases by
// number, duration and a fuzzy title, and every match gets a confidence
// score. A clear match is linked or copied into place under the track
// pattern; a doubtful one waits in Needs you with the files and tracks
// side by side.

// TrackCompare is one row of the side-by-side comparison.
type TrackCompare struct {
	Disc           int    `json:"disc"`
	Number         int    `json:"number"`
	Title          string `json:"title"`
	DurationMs     int64  `json:"durationMs"`
	File           string `json:"file,omitempty"`
	FileNumber     int    `json:"fileNumber,omitempty"`
	FileTitle      string `json:"fileTitle,omitempty"`
	FileDurationMs int64  `json:"fileDurationMs,omitempty"`
	// Score is this pairing's confidence (0–100); 0 with no file.
	Score int `json:"score"`
	// Why names what didn't line up ("2:41 longer", "title differs").
	Why string `json:"why,omitempty"`
}

// AlbumMatch is the comparison a low-confidence import shows.
type AlbumMatch struct {
	Release    string         `json:"release"`
	Confidence int            `json:"confidence"`
	Threshold  int            `json:"threshold"`
	Matched    int            `json:"matched"`
	Tracks     int            `json:"tracks"`
	Rows       []TrackCompare `json:"rows"`
	// Extra lists files that matched no track.
	Extra []string `json:"extra,omitempty"`
}

// MatchThreshold is the confidence (0–100) an import needs to go ahead
// on its own; each track must also reach TrackThreshold.
const (
	MatchThreshold = 80
	TrackThreshold = 60
)

type audioFile struct {
	path string
	size int64
	info audio.Info
	disc int // from tags or a "CD2" folder
	num  int // from tags or the file name
	name string
	err  error
}

var (
	leadingNumberRe = regexp.MustCompile(`^\s*(?:(\d{1,2})[-._ ])?(\d{1,3})(?:\s*[-._)]\s*|\s+)`)
	discFolderRe    = regexp.MustCompile(`(?i)^(?:cd|dis[ck]|disk|vinyl|side)[\s._-]*(\d{1,2})$`)
)

func (im *Importer) audioFiles(ctx context.Context, root string) ([]audioFile, []FileInfo, error) {
	st, err := os.Stat(root)
	if err != nil {
		return nil, nil, err
	}
	var paths []string
	var all []FileInfo
	if !st.IsDir() {
		paths = append(paths, root)
		all = append(all, FileInfo{Name: filepath.Base(root), Size: st.Size()})
	} else {
		err = filepath.WalkDir(root, func(p string, de fs.DirEntry, err error) error {
			if err != nil || de.IsDir() {
				return err
			}
			info, err := de.Info()
			if err != nil {
				return err
			}
			all = append(all, FileInfo{Name: rel(root, p), Size: info.Size()})
			if parser.IsAudioExtension(filepath.Ext(p)) {
				paths = append(paths, p)
			}
			return nil
		})
		if err != nil {
			return nil, nil, err
		}
	}
	sort.Strings(paths)
	return im.readAudio(ctx, paths), all, nil
}

// readAudio reads each file's tags and length, and its disc and track
// numbers from the tags, else its name or a "CD2" folder.
func (im *Importer) readAudio(ctx context.Context, paths []string) []audioFile {
	reader := im.Audio
	if reader == nil {
		reader = audio.Native{}
	}
	out := make([]audioFile, 0, len(paths))
	for _, p := range paths {
		info, rerr := reader.Read(ctx, p)
		fi, _ := os.Stat(p)
		f := audioFile{path: p, info: info, err: rerr, disc: info.Tags.Disc, num: info.Tags.Track}
		if fi != nil {
			f.size = fi.Size()
		}
		base := strings.TrimSuffix(filepath.Base(p), filepath.Ext(p))
		f.name = base
		if m := leadingNumberRe.FindStringSubmatch(base); m != nil {
			if f.num == 0 {
				f.num, _ = strconv.Atoi(m[2])
			}
			if f.disc == 0 && m[1] != "" {
				f.disc, _ = strconv.Atoi(m[1])
			}
			f.name = strings.TrimSpace(strings.TrimLeft(base[len(m[0]):], "-._ "))
		}
		if f.disc == 0 {
			if m := discFolderRe.FindStringSubmatch(filepath.Base(filepath.Dir(p))); m != nil {
				f.disc, _ = strconv.Atoi(m[1])
			}
		}
		out = append(out, f)
	}
	return out
}

func (f audioFile) title() string {
	if f.info.Tags.Title != "" {
		return f.info.Tags.Title
	}
	return f.name
}

// similarity compares two titles (0–1): edit distance on clean titles, or
// shared words, whichever says more.
func similarity(a, b string) float64 {
	ca, cb := parser.CleanTitle(stripBrackets(a)), parser.CleanTitle(stripBrackets(b))
	if ca == "" || cb == "" {
		return 0
	}
	if ca == cb {
		return 1
	}
	ra, rb := []rune(ca), []rune(cb)
	d := levenshtein(ra, rb)
	lev := 1 - float64(d)/float64(max(len(ra), len(rb)))
	wa, wb := words(a), words(b)
	shared := 0
	for w := range wa {
		if wb[w] {
			shared++
		}
	}
	tok := 0.0
	if n := max(len(wa), len(wb)); n > 0 {
		tok = float64(shared) / float64(n)
	}
	return max(lev, tok)
}

func stripBrackets(s string) string {
	// "Isobar (live)" and "Isobar" are the same track for matching.
	if i := strings.IndexAny(s, "(["); i > 0 {
		return s[:i]
	}
	return s
}

func words(s string) map[string]bool {
	out := map[string]bool{}
	for _, w := range strings.FieldsFunc(strings.ToLower(parser.Transliterate(s)), func(r rune) bool {
		return (r < 'a' || r > 'z') && (r < '0' || r > '9')
	}) {
		if len(w) > 1 && w != "the" && w != "and" {
			out[w] = true
		}
	}
	return out
}

func levenshtein(a, b []rune) int {
	prev := make([]int, len(b)+1)
	cur := make([]int, len(b)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(a); i++ {
		cur[0] = i
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
		}
		prev, cur = cur, prev
	}
	return prev[len(b)]
}

// pairScore rates a file as a track (0–1) and says what didn't line up.
func pairScore(f audioFile, t dbgen.Track, discs int) (float64, string) {
	if (f.info.Tags.MBTrackID != "" && f.info.Tags.MBTrackID == t.Mbid) || (f.info.Tags.MBRecordingID != "" && f.info.Tags.MBRecordingID == t.RecordingMbid) {
		return 1, ""
	}
	var why []string
	num := 0.0
	discOK := f.disc == 0 || int64(f.disc) == t.Disc || discs == 1
	switch {
	case f.num == int(t.Number) && discOK:
		num = 1
	case f.num == int(t.Position) && f.disc == 0 && discs > 1:
		num = 0.9 // numbered straight through a multi-disc set
	default:
		if f.num > 0 {
			why = append(why, fmt.Sprintf("numbered %d", f.num))
		} else {
			why = append(why, "no track number")
		}
	}
	dur := 0.5
	if t.DurationMs > 0 && f.info.DurationMs > 0 {
		diff := f.info.DurationMs - t.DurationMs
		ad := diff
		if ad < 0 {
			ad = -ad
		}
		switch {
		case ad <= 3_000:
			dur = 1
		case ad <= 10_000:
			dur = 0.7
		case ad <= 30_000:
			dur = 0.3
		default:
			dur = 0
		}
		if ad > 3_000 {
			word := "longer"
			if diff < 0 {
				word = "shorter"
			}
			s := ad / 1000
			why = append(why, fmt.Sprintf("%d:%02d %s", s/60, s%60, word))
		}
	}
	ttl := similarity(f.title(), t.Title)
	if ttl < 0.75 {
		why = append(why, "title differs")
	}
	return 0.35*num + 0.35*dur + 0.30*ttl, strings.Join(why, ", ")
}

type releaseMatch struct {
	release dbgen.AlbumRelease
	tracks  []dbgen.Track
	pairs   map[int64]int // track id → file index
	scores  map[int64]float64
	whys    map[int64]string
	conf    int
	weakest int
}

func matchRelease(files []audioFile, rel dbgen.AlbumRelease, tracks []dbgen.Track) releaseMatch {
	m := releaseMatch{release: rel, tracks: tracks, pairs: map[int64]int{}, scores: map[int64]float64{}, whys: map[int64]string{}, weakest: 100}
	discs := int(max(rel.DiscCount, 1))
	type cand struct {
		ti, fi int
		s      float64
		why    string
	}
	var cs []cand
	for ti, t := range tracks {
		for fi, f := range files {
			s, why := pairScore(f, t, discs)
			cs = append(cs, cand{ti, fi, s, why})
		}
	}
	sort.SliceStable(cs, func(i, j int) bool { return cs[i].s > cs[j].s })
	usedT, usedF := map[int]bool{}, map[int]bool{}
	for _, c := range cs {
		if usedT[c.ti] || usedF[c.fi] || c.s < 0.2 {
			continue
		}
		usedT[c.ti], usedF[c.fi] = true, true
		id := tracks[c.ti].ID
		m.pairs[id], m.scores[id], m.whys[id] = c.fi, c.s, c.why
	}
	total := 0.0
	for _, t := range tracks {
		s := m.scores[t.ID]
		total += s
		if pct := int(s*100 + 0.5); pct < m.weakest {
			m.weakest = pct
		}
	}
	n := max(len(tracks), len(files))
	if n > 0 {
		m.conf = int(total/float64(n)*100 + 0.5)
	}
	return m
}

func (m releaseMatch) compare(files []audioFile, src string) AlbumMatch {
	am := AlbumMatch{Release: library.ReleaseLabel(m.release), Confidence: m.conf, Threshold: MatchThreshold, Tracks: len(m.tracks), Rows: []TrackCompare{}}
	used := map[int]bool{}
	for _, t := range m.tracks {
		row := TrackCompare{Disc: int(t.Disc), Number: int(t.Number), Title: t.Title, DurationMs: t.DurationMs}
		if fi, ok := m.pairs[t.ID]; ok {
			f := files[fi]
			used[fi] = true
			row.File, row.FileNumber, row.FileTitle, row.FileDurationMs = rel(src, f.path), f.num, f.title(), f.info.DurationMs
			row.Score = int(m.scores[t.ID]*100 + 0.5)
			row.Why = m.whys[t.ID]
			if row.Score >= TrackThreshold {
				am.Matched++
			}
		} else {
			row.Why = "no file"
		}
		am.Rows = append(am.Rows, row)
	}
	for i, f := range files {
		if !used[i] {
			am.Extra = append(am.Extra, rel(src, f.path))
		}
	}
	return am
}

// importAlbum imports a finished album download.
func (im *Importer) importAlbum(ctx context.Context, d dbgen.Download, o Options) error {
	if im.Music == nil {
		return fmt.Errorf("music import isn't wired")
	}
	al, err := im.Music.Album(ctx, d.ItemID)
	if err != nil {
		return &Blocked{Code: "path_missing", Title: "Album no longer in the library", Detail: "The album this download was for has been removed.",
			Choices: []Choice{{Action: "remove", Label: "Remove download", Primary: true}}}
	}
	ar, err := im.Music.Artist(ctx, al.ArtistID)
	if err != nil {
		return err
	}
	mm, err := im.Settings.MediaManagement(ctx)
	if err != nil {
		return err
	}
	src := im.Downloads.LocalPath(ctx, d.ClientID, d.OutputPath)
	if src == "" {
		return &Blocked{Code: "path_missing", Title: "No download path", Detail: "The client didn't say where it saved the files.",
			Choices: []Choice{{Action: "retry", Label: "Try again", Primary: true}, {Action: "blocklist_search", Label: "Block and search again"}}}
	}
	files, all, err := im.audioFiles(ctx, src)
	if err != nil {
		return im.folderMissing(ctx, d, src)
	}
	var readable []audioFile
	var unreadable []string
	for _, f := range files {
		if f.err != nil {
			unreadable = append(unreadable, fmt.Sprintf("%s (%v)", filepath.Base(f.path), f.err))
			continue
		}
		readable = append(readable, f)
	}
	if len(readable) == 0 {
		detail := "The download finished but holds no audio file StayArrwhile can read."
		if len(unreadable) > 0 {
			detail += " " + strings.Join(unreadable, "; ") + "."
		}
		return &Blocked{Code: "no_audio", Title: "Import blocked: no audio files", Detail: detail, Files: all,
			Choices: []Choice{{Action: "blocklist_search", Label: "Block and search again", Primary: true}, {Action: "inspect", Label: "Inspect files"}}}
	}

	// Match against every release; keep the chosen one unless another
	// fits clearly better (and the owner hasn't pinned it).
	rels, err := im.DB.Q.ListAlbumReleases(ctx, al.ID)
	if err != nil {
		return err
	}
	if len(rels) == 0 {
		return &Blocked{Code: "no_tracks", Title: "Import waiting: no track list yet",
			Detail:  fmt.Sprintf("MusicBrainz's track list for %s hasn't been fetched yet, so the files can't be matched.", al.Title),
			Choices: []Choice{{Action: "retry", Label: "Try again", Primary: true}}}
	}
	var best *releaseMatch
	var selected *releaseMatch
	for _, r := range rels {
		tracks, err := im.DB.Q.ListReleaseTracks(ctx, r.ID)
		if err != nil || len(tracks) == 0 {
			continue
		}
		m := matchRelease(readable, r, tracks)
		if al.SelectedReleaseID != nil && *al.SelectedReleaseID == r.ID {
			mc := m
			selected = &mc
		}
		if best == nil || m.conf > best.conf {
			mc := m
			best = &mc
		}
	}
	if best == nil {
		return &Blocked{Code: "no_tracks", Title: "Import waiting: no track list yet", Detail: "None of the album's releases has tracks yet.",
			Choices: []Choice{{Action: "retry", Label: "Try again", Primary: true}}}
	}
	chosen := best
	if selected != nil && (al.ReleaseLocked != 0 || selected.conf+2 >= best.conf) {
		chosen = selected
	}
	cmp := chosen.compare(readable, src)
	low := chosen.conf < MatchThreshold || chosen.weakest < TrackThreshold || len(chosen.pairs) == 0
	if low && !o.settled(CodeLowConfidence) {
		why := []string{}
		if n := len(chosen.tracks) - cmp.Matched; n > 0 {
			why = append(why, fmt.Sprintf("%d of %d tracks don't line up", n, len(chosen.tracks)))
		}
		if len(cmp.Extra) > 0 {
			why = append(why, fmt.Sprintf("%d files match no track", len(cmp.Extra)))
		}
		detail := fmt.Sprintf("%d files against %s (%s): %d%% confident, below the %d%% an import needs on its own.",
			len(readable), al.Title, cmp.Release, chosen.conf, MatchThreshold)
		if len(why) > 0 {
			detail += " " + strings.Join(why, "; ") + "."
		}
		return &Blocked{Code: "low_confidence", Title: "Import needs you: the tracks don't clearly match", Detail: detail, Files: all,
			Match: &cmp,
			Choices: []Choice{{Action: "import_anyway", Label: "Import the matches anyway", Primary: true},
				{Action: "blocklist_search", Label: "Block and search again"}, {Action: "inspect", Label: "Inspect files"}}}
	}
	var grabbed decision.Decision
	_ = json.Unmarshal([]byte(d.ReleaseJson), &grabbed)
	type todo struct {
		track dbgen.Track
		file  audioFile
		q     quality.Quality
		score int
	}
	var work []todo
	for _, t := range chosen.tracks {
		fi, ok := chosen.pairs[t.ID]
		if !ok {
			continue
		}
		if o.settled(CodeLowConfidence) && chosen.scores[t.ID] < 0.2 {
			continue
		}
		f := readable[fi]
		q := quality.MusicFromStream(f.info.Codec, f.info.BitRate, f.info.BitDepth)
		if q.ID == quality.Unknown.ID && grabbed.Quality.ID != 0 {
			q = grabbed.Quality
		}
		work = append(work, todo{track: t, file: f, q: q, score: int(chosen.scores[t.ID]*100 + 0.5)})
	}

	// Nothing to place: "Import the matches anyway" on files that match no
	// track at all crashed the import (audit R4-8).
	if len(work) == 0 {
		return &Blocked{Code: "no_match", Title: "Nothing to import: no file matches a track",
			Detail: fmt.Sprintf("None of the %d files matches a track of %s (%s), so there is nothing to import.", len(readable), al.Title, cmp.Release),
			Files:  all,
			Choices: []Choice{{Action: "blocklist_search", Label: "Block and search again", Primary: true}, {Action: "remove", Label: "Remove download"},
				{Action: "inspect", Label: "Inspect files"}}}
	}

	// Upgrade check: the album's weakest file now against the new files.
	prof, err := im.Profiles.Get(ctx, ar.ProfileID)
	if err != nil {
		return err
	}
	if existing := im.Music.ExistingFor(ctx, al); existing != nil && !o.settled(CodeNotUpgrade) {
		newRank := 1 << 30
		for _, w := range work {
			if r, _ := prof.Rank(w.q.ID); r < newRank {
				newRank = r
			}
		}
		if !decision.IsUpgrade(prof, existing, newRank, int(d.CfScore), grabbed.Revision, grabbed.Parsed.ReleaseGroup, false, library.EngineSettings(mm).PropersAndRepacks) {
			have, _ := quality.ByID(existing.QualityID)
			return &Blocked{Code: "not_upgrade", Title: "Import blocked: not an upgrade any more",
				Detail: fmt.Sprintf("You already have %s as %s.", al.Title, have.Name), Files: all,
				Choices: []Choice{{Action: "remove", Label: "Remove download", Primary: true}, {Action: "import_anyway", Label: "Replace anyway"}}}
		}
	}

	var need int64
	for _, w := range work {
		need += w.file.size
	}
	floor := int64(mm.FreeSpaceFloorGB) << 30
	if im.FreeSpace != nil && floor > 0 {
		probe := filepath.Dir(filepath.FromSlash(ar.Path))
		if free, err := im.FreeSpace(probe); err == nil && free-need < floor {
			return &Blocked{Code: "disk_full", Title: "Import paused: disk nearly full",
				Detail: fmt.Sprintf("Importing %s would leave %s free on %s; the floor is %s.", decision.FormatBytes(need),
					decision.FormatBytes(max(free-need, 0)), probe, decision.FormatBytes(floor)),
				Choices: []Choice{{Action: "retry", Label: "Try again", Primary: true}, {Action: "remove", Label: "Remove download"}}}
		}
	}

	// Switch the album to the edition the files fit only now, once the
	// checks above have passed, and read its tracks again: the switch moved
	// the files on disk onto them, and work held the rows from before, so the
	// old files were neither replaced nor forgotten and both versions stayed
	// in the folder (audit R4-4).
	if chosen.release.ID != ptrOr(al.SelectedReleaseID) && al.ReleaseLocked == 0 {
		if err := im.Music.UseRelease(ctx, al.ID, chosen.release.ID, false); err != nil {
			return err
		}
		im.Log.Info("album release switched to fit the files", "album_id", al.ID, "release", cmp.Release, "confidence", chosen.conf)
		fresh, err := im.DB.Q.ListReleaseTracks(ctx, chosen.release.ID)
		if err != nil {
			return err
		}
		byID := map[int64]dbgen.Track{}
		for _, t := range fresh {
			byID[t.ID] = t
		}
		for i := range work {
			if t, ok := byID[work[i].track.ID]; ok {
				work[i].track = t
			}
		}
	}

	folder := filepath.FromSlash(ar.Path)
	discs := int(max(chosen.release.DiscCount, 1))
	pattern := mm.TrackPattern()
	type placed struct {
		todo
		dest, method string
		recycled     []string
		old          *dbgen.MediaFile
	}
	var done []placed
	var total int64
	sizes := make([]int64, len(work))
	for i, w := range work {
		if st, err := os.Stat(w.file.path); err == nil {
			sizes[i] = st.Size()
			total += st.Size()
		}
	}
	// Files are about to move, and a move can't stop halfway: from here the
	// import runs to the end and is recorded even when its job is cancelled
	// (Shutdown, Restart), so the library never holds files it doesn't know
	// about (audit R3-2). A job already cancelled places nothing.
	if err := ctx.Err(); err != nil {
		return err
	}
	ctx = context.WithoutCancel(ctx)
	m := im.meter(ctx, d, total, len(work))
	defer m.end()
	// A failure part-way stops the loop; the tracks already placed are
	// recorded before it is returned (below).
	var stop error
	// The tracks' old files are this import's to replace, wherever a new
	// name lands; any other title's file is not (nameTaken, item 150's
	// neighbour).
	theirs := map[int64]bool{}
	for _, w := range work {
		if w.track.FileID != nil {
			theirs[*w.track.FileID] = true
		}
	}
	// gone: old files a new file has already landed on (item 182.3). After
	// an edition switch renumbers tracks, track 1's new name can be track
	// 2's old file; by track 2's step that path is the new track 1, which
	// it must not move aside.
	gone := map[int64]bool{}
	for i, w := range work {
		relPath := library.TrackPath(pattern, library.TrackNaming{Artist: ar.Name, Album: al.Title, Year: int(al.Year), Disc: int(w.track.Disc),
			Discs: discs, Track: int(w.track.Number), Title: w.track.Title, Quality: w.q.Name}, mm.ColonReplacement)
		dest := filepath.Join(folder, filepath.FromSlash(relPath)) + strings.ToLower(filepath.Ext(w.file.path))
		if err := os.MkdirAll(filepath.Dir(dest), im.folderMode(mm)); err != nil {
			stop = &Blocked{Code: "transfer_failed", Title: "Can't create the album folder", Detail: err.Error(),
				Choices: []Choice{{Action: "retry", Label: "Try again", Primary: true}}}
			break
		}
		p := placed{todo: w, dest: dest, recycled: []string{}}
		// The track's old file goes to the recycle bin once the new one is ready.
		var replace []string
		if w.track.FileID != nil {
			if mf, err := im.DB.Q.GetMediaFile(ctx, *w.track.FileID); err == nil {
				p.old = &mf
				if !gone[mf.ID] {
					replace = append(replace, filepath.FromSlash(mf.Path))
				}
			}
		}
		if b := im.nameTaken(ctx, dest, func(id int64) bool { return theirs[id] }, nil,
			"Change the music pattern in Settings · Files and naming so the names differ, then try again."); b != nil {
			stop = b
			break
		}
		if mf, err := im.DB.Q.GetMediaFileByPath(ctx, filepath.ToSlash(dest)); err == nil && theirs[mf.ID] {
			gone[mf.ID] = true // the old file there goes with this one, now
		}
		if !o.DeleteOld {
			if b := im.binProblem(ctx, d, &mm, folder, append(replace, dest)...); b != nil {
				stop = b
				break
			}
		}
		m.file(w.file.path, i+1)
		st, err := im.stage(w.file.path, dest, d.Protocol, mm, m.copied)
		if err != nil {
			stop = transferBlocked(err)
			break
		}
		recycled, err := im.commit(st, dest, folder, replace, mm, o.DeleteOld)
		if err != nil {
			var b *Blocked
			if !errors.As(err, &b) {
				b = transferBlocked(err)
			}
			stop = b
			break
		}
		p.recycled = recycled
		p.method = st.method
		m.placed(sizes[i], st.method)
		im.applyPermissions(mm, dest, filepath.Dir(dest))
		done = append(done, p)
	}
	now := im.Clock.Now().UnixMilli()
	parsed := parser.ParseMusic(d.Title)
	var paths []string
	replaced := false
	var size int64
	// record writes the placed tracks' file records and links.
	record := func(q *dbgen.Queries) error {
		for _, p := range done {
			if p.old != nil {
				replaced = true
				if err := q.DeleteMediaFile(ctx, p.old.ID); err != nil {
					return fmt.Errorf("remove old file record: %w", err)
				}
			}
			if existing, err := q.GetMediaFileByPath(ctx, filepath.ToSlash(p.dest)); err == nil {
				if err := q.DeleteMediaFile(ctx, existing.ID); err != nil {
					return fmt.Errorf("remove the file record at the destination: %w", err)
				}
			}
			st, err := os.Stat(p.dest)
			if err != nil {
				return fmt.Errorf("check placed file: %w", err)
			}
			size += st.Size()
			info, _ := json.Marshal(library.TrackInfo{Codec: p.file.info.Codec, DurationMs: p.file.info.DurationMs, SampleRate: p.file.info.SampleRate,
				BitDepth: p.file.info.BitDepth, BitRate: p.file.info.BitRate, Reader: p.file.info.Reader, Confidence: p.score})
			mf, err := q.CreateMediaFile(ctx, dbgen.CreateMediaFileParams{
				Kind: "track", ItemID: al.ID, Path: filepath.ToSlash(p.dest), Size: st.Size(), QualityID: int64(p.q.ID),
				RevisionVersion: int64(max(grabbed.Revision.Version, 1)), RevisionReal: int64(grabbed.Revision.Real), IsRepack: b2i(grabbed.Revision.IsRepack),
				CfScore: d.CfScore, ReleaseGroup: parsed.ReleaseGroup, SceneName: d.Title, LanguagesJson: "[]", MediainfoJson: string(info), DateAdded: now,
			})
			if err != nil {
				return fmt.Errorf("record imported file: %w", err)
			}
			if err := q.SetTrackFile(ctx, dbgen.SetTrackFileParams{ID: p.track.ID, FileID: &mf.ID}); err != nil {
				return fmt.Errorf("link file to track: %w", err)
			}
			paths = append(paths, filepath.ToSlash(p.dest))
		}
		return nil
	}
	// Stopped part-way: the tracks already placed are in the library (a
	// usenet download's are gone from the download folder), so they are
	// recorded and linked now; kept unrecorded they were never adopted, and
	// the album was grabbed again (audit R4-6). The download isn't marked
	// imported: what's left of it is retried or decided in Needs you.
	if stop != nil {
		if len(done) > 0 {
			if err := im.DB.Tx(ctx, record); err != nil {
				im.Log.Error("record the tracks an interrupted album import placed", "download_id", d.ID, "tracks", len(done), "err", err)
			} else {
				im.Log.Warn("album import stopped part-way; the tracks it placed are recorded", "download_id", d.ID, "tracks", len(done), "of", len(work))
			}
		}
		return stop
	}
	if mm.ImportExtras && len(done) > 0 {
		importCover(im, src, filepath.Dir(done[0].dest), d.Protocol, mm)
	}

	tx, err := im.DB.SQL.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	q := im.DB.Q.WithTx(tx)
	if err := record(q); err != nil {
		return err
	}
	event := "imported"
	if replaced {
		event = "upgraded"
	}
	qName := ""
	if len(done) > 0 {
		qName = decision.MusicFormatLabel(done[0].q, done[0].file.info.BitDepth, done[0].file.info.SampleRate)
	}
	data, _ := json.Marshal(map[string]any{"tracks": len(done), "of": len(chosen.tracks), "confidence": chosen.conf, "release": cmp.Release,
		"size": size, "format": qName, "path": filepath.ToSlash(filepath.Dir(paths[0])), "method": done[0].method, "forced": o.settled(CodeLowConfidence),
		"label": fmt.Sprintf("%d of %d tracks", len(done), len(chosen.tracks))})
	qid := int64(0)
	if len(done) > 0 {
		qid = int64(done[0].q.ID)
	}
	if _, err := q.AddHistory(ctx, dbgen.AddHistoryParams{At: now, ItemKind: "album", ItemID: al.ID, ArtistID: ar.ID, Event: event,
		SourceTitle: d.Title, QualityID: qid, DataJson: string(data), DownloadID: &d.ID}); err != nil {
		return fmt.Errorf("write history: %w", err)
	}
	if err := markImported(ctx, q, d.ID, now); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit import: %w", err)
	}
	im.Log.Info("album imported", "album_id", al.ID, "artist", ar.Name, "title", al.Title, "tracks", len(done), "of", len(chosen.tracks),
		"confidence", chosen.conf, "release", cmp.Release, "forced", o.settled(CodeLowConfidence))
	ev := EventDone
	if replaced {
		ev = EventUpgrade
	}
	im.Bus.Publish(ev, events.Everyone, map[string]any{
		"downloadId": d.ID, "itemKind": "album", "itemId": al.ID, "artistId": ar.ID, "title": ar.Name + " · " + al.Title,
		"path": filepath.ToSlash(filepath.Dir(paths[0])), "paths": paths, "files": len(done), "method": done[0].method, "confidence": chosen.conf,
	})
	im.Bus.Publish(library.EventMusicChanged, events.Everyone, map[string]any{"artistId": ar.ID, "albumId": al.ID})
	// "Remove after import": now if the client is done with it, else once
	// seeding stops (the poller looks again).
	it, found, err := im.Downloads.ClientItem(ctx, d)
	im.Downloads.AfterImport(ctx, d, err == nil && found && it.SeedingDone)
	return nil
}

func ptrOr(p *int64) int64 {
	if p == nil {
		return 0
	}
	return *p
}

// importCover brings a front cover image (cover.jpg, folder.jpg…) along.
func importCover(im *Importer, src, destDir, protocol string, mm settings.MediaManagement) {
	st, err := os.Stat(src)
	if err != nil || !st.IsDir() {
		return
	}
	entries, err := os.ReadDir(src)
	if err != nil {
		return
	}
	for _, e := range entries {
		name := strings.ToLower(e.Name())
		ext := filepath.Ext(name)
		base := strings.TrimSuffix(name, ext)
		if e.IsDir() || (ext != ".jpg" && ext != ".jpeg" && ext != ".png") {
			continue
		}
		if base != "cover" && base != "folder" && base != "front" {
			continue
		}
		to := filepath.Join(destDir, "cover"+ext)
		if _, err := os.Lstat(to); err == nil {
			return
		}
		_ = im.transfer(filepath.Join(src, e.Name()), to, protocolForExtra(protocol), mm)
		return
	}
}
