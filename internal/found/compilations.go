package found

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/stayarrwhile/stayarrwhile/internal/audio"
	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/jobs"
	"github.com/stayarrwhile/stayarrwhile/internal/library"
	"github.com/stayarrwhile/stayarrwhile/internal/metadata/musicbrainz"
	"github.com/stayarrwhile/stayarrwhile/internal/parser"
)

// Compilations (item 161). A music root's "Various Artists" folder (or
// "VA", "Various") holds compilations, each in a folder of its own. It was
// listed as an artist, and Add took MusicBrainz's Various Artists whole:
// thousands of near-random compilations, and almost none of the owner's
// linked. Now each compilation is looked up on its own, by its title, its
// track count and its tracks' lengths, and only a sure match is added,
// under a Various Artists entry that holds just those; disc folders ("…
// Disc 1", "… CD2") are one album's discs; a folder that matches nothing,
// or more than one compilation, is listed with why, never guessed.

// CompilationsJob adds a Various Artists folder's compilations, one at a
// time: MusicBrainz allows one request a second, so a folder of them takes
// longer than a request may.
const CompilationsJob = "found_compilations"

// discSuffix is a disc folder's ending: "Tidal Hits Vol. 7 Disc 1", "… (CD2)", "… [Disk 3]".
var discSuffix = regexp.MustCompile(`(?i)[\s._-]*[\(\[]?\b(?:cd|dis[ck])[\s._-]*\d+[\)\]]?\s*$`)

// vaPrefix is a compilation folder's "Various Artists - " or "VA - ".
var vaPrefix = regexp.MustCompile(`(?i)^(?:various(?:\s+artists)?|v\.?\s*/?\s*a\.?)\s*[-–]\s+`)

// isCompilationsFolder says whether a music root's folder is Various Artists'.
func isCompilationsFolder(name string) bool { return musicbrainz.IsVariousArtists("", name) }

// compilation is one album in a Various Artists folder: a folder, or disc
// folders of one name.
type compilation struct {
	name  string // the folder's name, or its disc folders' shared name
	dirs  []string
	files []audioFile
}

// compilationsIn lists a Various Artists folder's compilations, by name;
// loose counts the audio files sitting in the folder itself, which no
// folder names.
func compilationsIn(dir string) (units []compilation, loose int) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, 0
	}
	at := map[string]int{}
	for _, e := range entries {
		if skipName(e.Name()) {
			continue
		}
		p := filepath.Join(dir, e.Name())
		if !e.IsDir() {
			if parser.IsAudioExtension(filepath.Ext(e.Name())) {
				loose++
			}
			continue
		}
		files := audioFiles(p)
		if len(files) == 0 {
			continue
		}
		name, k := e.Name(), "folder:"+parser.CleanTitle(e.Name())
		if base := strings.TrimSpace(discSuffix.ReplaceAllString(name, "")); base != name && base != "" {
			name, k = base, "discs:"+parser.CleanTitle(base)
		}
		if i, ok := at[k]; ok {
			units[i].dirs = append(units[i].dirs, p)
			units[i].files = append(units[i].files, files...)
			continue
		}
		at[k] = len(units)
		units = append(units, compilation{name: name, dirs: []string{p}, files: files})
	}
	sort.Slice(units, func(i, j int) bool { return strings.ToLower(units[i].name) < strings.ToLower(units[j].name) })
	return units, loose
}

// known says whether the library has a compilation already: any of its
// files is one it knows.
func (u compilation) known(have map[string]bool) bool {
	for _, f := range u.files {
		if have[key(f.path)] {
			return true
		}
	}
	return false
}

// left is the compilations the library doesn't have yet.
func left(units []compilation, have map[string]bool) []compilation {
	var out []compilation
	for _, u := range units {
		if !u.known(have) {
			out = append(out, u)
		}
	}
	return out
}

// owned is every path the library knows (key form).
func (s *Service) owned(ctx context.Context) (map[string]bool, error) {
	paths, err := s.DB.Q.ListOwnedPaths(ctx)
	if err != nil {
		return nil, fmt.Errorf("list library paths: %w", err)
	}
	have := make(map[string]bool, len(paths))
	for _, p := range paths {
		have[key(p)] = true
	}
	return have, nil
}

// readCompilation reads a compilation's title (its tracks' album tag, else
// its folder's name) and year.
func (s *Service) readCompilation(ctx context.Context, u compilation) albumFolder {
	af := s.readAlbum(ctx, u.dirs[0], append([]audioFile(nil), u.files...))
	af.name = u.name
	if !af.fromTags {
		title, _, year := albumOfFolder("", vaPrefix.ReplaceAllString(u.name, ""))
		af.title = title
		if af.year == 0 {
			af.year = year
		}
	}
	return af
}

// lengths reads each file's length (0 when the reader can't tell).
func (s *Service) lengths(ctx context.Context, files []audioFile) []int64 {
	reader := s.Audio
	if reader == nil {
		reader = audio.Native{}
	}
	out := make([]int64, len(files))
	for i, f := range files {
		if info, err := reader.Read(ctx, f.path); err == nil {
			out[i] = info.DurationMs
		}
	}
	return out
}

// fitsRelease says whether files of these lengths are this release: as
// many tracks, and each length within 5 seconds of one of its tracks'
// (where both are known), whatever order the files are in.
func fitsRelease(r musicbrainz.Release, lengths []int64) bool {
	var want []int64
	for _, md := range r.Media {
		for _, t := range md.Tracks {
			want = append(want, t.Length)
		}
	}
	if r.TrackCount() != len(lengths) || len(want) != len(lengths) {
		return false
	}
	// Each known length takes the shortest track left that it is within 5
	// seconds of; a file of unknown length may be any track, so as many
	// tracks may go untaken.
	var have []int64
	for _, l := range lengths {
		if l > 0 {
			have = append(have, l)
		}
	}
	sort.Slice(have, func(i, j int) bool { return have[i] < have[j] })
	sort.Slice(want, func(i, j int) bool { return want[i] < want[j] })
	spare, j := len(lengths)-len(have), 0
	for _, h := range have {
		for j < len(want) && want[j] > 0 && want[j] < h-5000 {
			if spare == 0 {
				return false
			}
			spare--
			j++
		}
		if j == len(want) || (want[j] > 0 && want[j] > h+5000) {
			return false
		}
		j++
	}
	return true
}

// lookUpCompilation finds the compilation on MusicBrainz: the release
// group its tracks' tags name, else the one Various Artists compilation of
// its title whose tracks the files are. why says, when there is none or
// more than one, what was found instead.
func (s *Service) lookUpCompilation(ctx context.Context, af albumFolder) (g musicbrainz.ReleaseGroup, why string, err error) {
	mb := s.Music.MB
	if af.groupMBID != "" {
		rels, err := mb.ReleasesOfGroup(ctx, af.groupMBID)
		if err != nil {
			return g, "", err
		}
		if len(rels) > 0 && rels[0].ReleaseGroup != nil {
			return *rels[0].ReleaseGroup, "", nil
		}
	}
	title := strings.TrimSpace(af.title)
	if title == "" {
		return g, "its tracks don't name the album, nor does its folder", nil
	}
	bare := strings.TrimSpace(aside.ReplaceAllString(title, ""))
	same := func(t string) bool {
		c := parser.CleanTitle(t)
		return c == parser.CleanTitle(title) || (bare != "" && c == parser.CleanTitle(bare))
	}
	var named []musicbrainz.ReleaseGroup
	for _, q := range []string{title, bare} {
		if q == "" || len(named) > 0 {
			continue
		}
		found, err := mb.SearchReleaseGroups(ctx, q, musicbrainz.VariousArtistsMBID, 10)
		if err != nil {
			return g, "", err
		}
		for _, c := range found {
			if same(c.Title) {
				named = append(named, c)
			}
		}
	}
	if len(named) == 0 {
		return g, fmt.Sprintf("MusicBrainz has no compilation called “%s”", title), nil
	}
	lengths := s.lengths(ctx, af.files)
	var fit []musicbrainz.ReleaseGroup
	for _, c := range named[:min(len(named), 5)] {
		rels, err := mb.ReleasesOfGroup(ctx, c.ID)
		if err != nil {
			return g, "", err
		}
		for _, r := range rels {
			if fitsRelease(r, lengths) {
				fit = append(fit, c)
				break
			}
		}
	}
	switch {
	case len(fit) == 1:
		return fit[0], "", nil
	case len(fit) > 1:
		return g, fmt.Sprintf("%d compilations called “%s” on MusicBrainz have these %d tracks, so which one isn't sure", len(fit), title, len(af.files)), nil
	case len(named) == 1:
		return g, fmt.Sprintf("MusicBrainz's “%s” doesn't have these %d tracks", title, len(af.files)), nil
	}
	return g, fmt.Sprintf("none of the %d compilations called “%s” on MusicBrainz has these %d tracks", len(named), title, len(af.files)), nil
}

// leftover is a compilation not added, and why.
type leftover struct{ name, why string }

// compilationsDone is what adding a folder's compilations did.
type compilationsDone struct {
	artist  dbgen.Artist
	added   []string
	files   int
	left    []leftover
	stopped error // MusicBrainz stopped answering: the rest wait for another Add
}

// addCompilations looks each compilation up and adds the sure ones under
// Various Artists, their files recorded where they are.
func (s *Service) addCompilations(ctx context.Context, r dbgen.FoundOnDisk, units []compilation, in AddInput, monitor string,
	progress func(i, n int, name string)) (compilationsDone, error) {
	var done compilationsDone
	va, err := s.Music.EnsureVariousArtists(ctx, r.RootFolderID, in.ProfileID)
	if err != nil {
		return done, err
	}
	done.artist = va
	for i, u := range units {
		if progress != nil {
			progress(i, len(units), u.name)
		}
		if done.stopped != nil {
			done.left = append(done.left, leftover{u.name, "not looked up yet: MusicBrainz stopped answering"})
			continue
		}
		af := s.readCompilation(ctx, u)
		g, why, err := s.lookUpCompilation(ctx, af)
		if err != nil {
			if ctx.Err() != nil {
				return done, ctx.Err()
			}
			s.Log.Warn("found on disk: look a compilation up", "folder", u.name, "err", err)
			done.stopped = err
			done.left = append(done.left, leftover{u.name, "not looked up yet: MusicBrainz stopped answering"})
			continue
		}
		if why != "" {
			done.left = append(done.left, leftover{u.name, why})
			continue
		}
		al, _, err := s.Music.AddCompilation(ctx, va.ID, g, monitor != "none")
		if err != nil {
			return done, err
		}
		if monitor != "none" && al.Monitored == 0 {
			if err := s.DB.Q.SetAlbumMonitored(ctx, dbgen.SetAlbumMonitoredParams{ID: al.ID, Monitored: 1}); err != nil {
				s.Log.Warn("found on disk: monitor a compilation with files", "album_id", al.ID, "err", err)
			}
		}
		n, _ := s.recordAlbumFiles(ctx, al.ID, u.files, 0) // a busy compilation waits for the next look (182.4)
		done.files += n
		done.added = append(done.added, al.Title)
	}
	if len(done.added) > 0 {
		if s.RefreshArtist != nil {
			s.RefreshArtist(ctx, va.ID)
		}
		s.history(ctx, "artist", va.ID, va.Name, r)
	}
	return done, nil
}

// summary says what an add of compilations did, in a line.
func (d compilationsDone) summary() string {
	out := fmt.Sprintf("Added %d %s to %s (%d %s, kept where they are)", len(d.added), plural(len(d.added), "compilation", "compilations"),
		d.artist.Name, d.files, plural(d.files, "file", "files"))
	if len(d.left) > 0 {
		out += fmt.Sprintf(" · %d not added, listed on Found on disk", len(d.left))
	}
	return out
}

// compilationsNote is a Various Artists folder's line on Found on disk.
func compilationsNote(left []leftover, loose int) string {
	out := "Compilations: each album is added on its own, never Various Artists' whole catalogue."
	if len(left) > 0 {
		parts := make([]string, len(left))
		for i, l := range left {
			parts[i] = l.name
			if l.why != "" {
				parts[i] += " (" + l.why + ")"
			}
		}
		out += fmt.Sprintf(" Not in the library yet: %s.", strings.Join(parts, "; "))
	}
	if loose > 0 {
		out += fmt.Sprintf(" %d %s sit in the folder itself: put each compilation's tracks in a folder named for it.", loose, plural(loose, "track", "tracks"))
	}
	if len(left) > 0 {
		out += " A compilation that isn't added can be tagged with its MusicBrainz release (Picard does it), then added again, or Ignore the folder."
	}
	return out
}

// compilationsArgs are the job's.
type compilationsArgs struct {
	ID        int64  `json:"id"`
	ProfileID int64  `json:"profileId,omitempty"`
	Monitor   string `json:"monitor"`
}

// startCompilations adds a Various Artists folder: its Various Artists
// entry now, its compilations in the background.
func (s *Service) startCompilations(ctx context.Context, r dbgen.FoundOnDisk, in AddInput, monitor string) (AddResult, error) {
	have, err := s.owned(ctx)
	if err != nil {
		return AddResult{}, err
	}
	units, _ := compilationsIn(filepath.FromSlash(r.Path))
	todo := left(units, have)
	if len(todo) == 0 {
		return AddResult{}, &library.Problem{Status: 409, Title: "Nothing to add",
			Detail: fmt.Sprintf("Every compilation in %s is in the library, or the folder holds none in folders of their own.", r.Name),
			Fix:    "Put each compilation's tracks in a folder named for it, then Look now."}
	}
	if s.jobs == nil {
		return AddResult{}, &library.Problem{Status: 503, Title: "Can't add compilations here", Detail: "This server has no background jobs.", Fix: "Restart StayArrwhile."}
	}
	va, err := s.Music.EnsureVariousArtists(ctx, r.RootFolderID, in.ProfileID)
	if err != nil {
		return AddResult{}, err
	}
	if _, _, err := s.jobs.Enqueue(ctx, CompilationsJob, compilationsArgs{ID: r.ID, ProfileID: in.ProfileID, Monitor: monitor},
		jobs.EnqueueOptions{Trigger: jobs.TriggerManual, Priority: 10}); err != nil {
		return AddResult{}, fmt.Errorf("queue the compilations: %w", err)
	}
	note := fmt.Sprintf("Adding: looking up %d %s on MusicBrainz, one a second.", len(todo), plural(len(todo), "compilation", "compilations"))
	if err := s.DB.Q.SetFoundGuess(ctx, dbgen.SetFoundGuessParams{ID: r.ID, Title: va.Name, Year: 0, Note: note}); err != nil {
		s.Log.Warn("found on disk: note the compilations", "path", r.Path, "err", err)
	}
	return AddResult{Kind: "artist", ID: va.ID, Title: va.Name, Path: va.Path, keep: true,
		Summary: fmt.Sprintf("Looking up %d %s on MusicBrainz, one at a time: each is added to %s as it matches, and any that don't stay listed here with why",
			len(todo), plural(len(todo), "compilation", "compilations"), va.Name)}, nil
}

// runCompilations is the job: the folder's compilations the library
// doesn't have, then the folder's row says what is left, or goes.
func (s *Service) runCompilations(ctx context.Context, run *jobs.Run) error {
	var a compilationsArgs
	if err := run.Args(&a); err != nil {
		return err
	}
	r, err := s.DB.Q.GetFound(ctx, a.ID)
	if err != nil {
		run.Progress(ctx, 1, "The folder is no longer listed")
		return nil
	}
	have, err := s.owned(ctx)
	if err != nil {
		return err
	}
	units, loose := compilationsIn(filepath.FromSlash(r.Path))
	done, err := s.addCompilations(ctx, r, left(units, have), AddInput{ProfileID: a.ProfileID}, a.Monitor, func(i, n int, name string) {
		run.Progress(ctx, float64(i)/float64(max(n, 1)), fmt.Sprintf("Looking up %s on MusicBrainz (%d of %d)", name, i+1, n))
	})
	if err != nil {
		return err
	}
	if len(done.left) == 0 && loose == 0 {
		if err := s.DB.Q.DeleteFound(ctx, r.ID); err != nil {
			s.Log.Warn("found on disk: the compilations were added, but the folder is still listed", "path", r.Path, "err", err)
		}
	} else if err := s.DB.Q.SetFoundGuess(ctx, dbgen.SetFoundGuessParams{ID: r.ID, Title: done.artist.Name, Note: compilationsNote(done.left, loose)}); err != nil {
		s.Log.Warn("found on disk: note the compilations left", "path", r.Path, "err", err)
	}
	s.Log.Info("found on disk: compilations added", "folder", r.Name, "added", len(done.added), "files", done.files, "left", len(done.left))
	s.changed()
	run.Progress(ctx, 1, done.summary())
	if done.stopped != nil {
		return fmt.Errorf("MusicBrainz stopped answering after %d compilations: %w", len(done.added), done.stopped)
	}
	return nil
}

// addOneCompilation adds an album folder whose tracks say Various Artists
// (item 155's album folder, a compilation): looked up and added now.
func (s *Service) addOneCompilation(ctx context.Context, r dbgen.FoundOnDisk, af albumFolder, in AddInput, monitor string) (AddResult, error) {
	u := compilation{name: r.Name, dirs: []string{filepath.FromSlash(r.Path)}, files: af.files}
	done, err := s.addCompilations(ctx, r, []compilation{u}, in, monitor, nil)
	if err != nil {
		return AddResult{}, err
	}
	if done.stopped != nil {
		return AddResult{}, &library.Problem{Status: 502, Title: "MusicBrainz didn't answer", Detail: done.stopped.Error(), Fix: "Try again in a minute."}
	}
	if len(done.left) > 0 {
		return AddResult{}, &library.Problem{Status: 422, Title: "No sure match on MusicBrainz",
			Detail: fmt.Sprintf("%s looks like a compilation, but %s.", r.Name, done.left[0].why),
			Fix:    "Tag its tracks with their MusicBrainz release (Picard does it), then Look now; or Ignore it."}
	}
	return AddResult{Kind: "artist", ID: done.artist.ID, Title: done.artist.Name, Path: done.artist.Path, Linked: done.files,
		Summary: fmt.Sprintf("Added %s to %s (%d %s, kept where they are)", done.added[0], done.artist.Name, done.files, plural(done.files, "file", "files"))}, nil
}
