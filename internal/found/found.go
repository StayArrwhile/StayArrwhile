// Package found is "Found on disk" (v0.4.1, field notes item 97): folders
// and loose video files in a root folder that no title owns. The disk scan
// lists each root folder (it only reads), records what it finds with a
// suggested TMDB match and a confidence, and the owner adds, matches or
// ignores each. Nothing on disk is written unless the owner asks for a
// loose file to go into a folder of its own. Following the automation
// principle the setting is Off / Ask me (the default) / Automatic, where
// Automatic adds the sure matches by itself and never moves a file. An
// artist folder is added too (item 105, music.go): matched on MusicBrainz
// by its name, its album folders' files linked where they are.
package found

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/audio"
	"github.com/stayarrwhile/stayarrwhile/internal/clock"
	"github.com/stayarrwhile/stayarrwhile/internal/db"
	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/events"
	"github.com/stayarrwhile/stayarrwhile/internal/fsx"
	"github.com/stayarrwhile/stayarrwhile/internal/itemlock"
	"github.com/stayarrwhile/stayarrwhile/internal/jobs"
	"github.com/stayarrwhile/stayarrwhile/internal/library"
	"github.com/stayarrwhile/stayarrwhile/internal/naming"
	"github.com/stayarrwhile/stayarrwhile/internal/parser"
	"github.com/stayarrwhile/stayarrwhile/internal/settings"
	"golang.org/x/text/unicode/norm"
)

// Modes.
const (
	Off       = "off"
	Ask       = "ask"
	Automatic = "automatic"
)

// Sure is the confidence Automatic adds at (the title and year agree).
const Sure = 90

// EventChanged tells the pages the list changed.
const EventChanged = "found.changed"

// Service finds, lists and adds what's on disk.
type Service struct {
	DB       *db.DB
	Clock    clock.Clock
	Log      *slog.Logger
	Bus      *events.Bus
	Settings *settings.Store
	Films    *library.Films
	Series   *library.Series
	// LookupFilm and LookupSeries search TMDB by name (nil: no suggestion).
	LookupFilm   func(ctx context.Context, term string) ([]library.LookupResult, error)
	LookupSeries func(ctx context.Context, term string) ([]library.SeriesLookup, error)
	// Music adds a found artist folder (item 105); LookupArtist searches
	// MusicBrainz by name; Audio reads the tracks (nil: the native reader);
	// RefreshArtist queues the new artist's refresh.
	Music         *library.Music
	LookupArtist  func(ctx context.Context, term string) ([]library.ArtistLookup, error)
	Audio         audio.Reader
	RefreshArtist func(ctx context.Context, artistID int64)
	// Items is the app's one turn per title (App.Items, item 157 D-9's
	// class): recording a title's files takes it, so it waits for the
	// title's import or move, as they wait for it (nil: no turns). Never
	// without bound (item 182.4, 182.5): an owner's Add waits TurnWait (0 =
	// 5 s, as a removal does), then says the title is being moved; an
	// artist refresh's take-in doesn't wait, and leaves a busy album for
	// the next refresh.
	Items    *itemlock.Locks
	TurnWait time.Duration

	jobs *jobs.Queue // Register's: a Various Artists folder's compilations are added in the background
}

// Item is one thing found on disk.
type Item struct {
	ID          int64  `json:"id"`
	Kind        string `json:"kind"` // film | tv | music
	Path        string `json:"path"`
	Loose       bool   `json:"loose"`
	Name        string `json:"name"`
	Title       string `json:"title"`
	Year        int64  `json:"year"`
	Quality     string `json:"quality"`
	Size        int64  `json:"size"`
	Files       int64  `json:"files"`
	Status      string `json:"status"` // new | ignored
	Note        string `json:"note"`
	FoundAt     int64  `json:"foundAt"`
	MatchTMDB   int64  `json:"matchTmdbId"`
	MatchTitle  string `json:"matchTitle"`
	MatchYear   int64  `json:"matchYear"`
	MatchPoster string `json:"matchPoster"`
	Confidence  int64  `json:"confidence"`
	// CanAdd: every kind can be added from here (music since item 105).
	CanAdd bool `json:"canAdd"`
	// AddAll: its section's "Add all sure matches" takes it (addall.go).
	AddAll bool `json:"addAll"`
}

// Summary is what a scan found.
type Summary struct {
	Roots, Found, New, Gone, Added int
}

// Mode reads the setting.
func (s *Service) Mode(ctx context.Context) string {
	mm, err := s.Settings.MediaManagement(ctx)
	if err != nil || mm.FoundOnDisk == "" {
		return Ask
	}
	return mm.FoundOnDisk
}

func itemOf(r dbgen.FoundOnDisk) Item {
	q := ""
	if r.QualityID != 0 {
		q = parser.QualityOf(r.Name).Name
	}
	return Item{ID: r.ID, Kind: r.Kind, Path: r.Path, Loose: r.Loose != 0, Name: r.Name, Title: r.Title, Year: r.Year, Quality: q,
		Size: r.Size, Files: r.Files, Status: r.Status, Note: r.Note, FoundAt: r.FoundAt, MatchTMDB: r.MatchTmdbID, MatchTitle: r.MatchTitle,
		MatchYear: r.MatchYear, MatchPoster: r.MatchPoster, Confidence: r.Confidence, CanAdd: true, AddAll: addAllTakes(r)}
}

// List is everything found, new first.
func (s *Service) List(ctx context.Context) ([]Item, error) {
	rows, err := s.DB.Q.ListFound(ctx)
	if err != nil {
		return nil, fmt.Errorf("list found on disk: %w", err)
	}
	out := make([]Item, 0, len(rows))
	for _, r := range rows {
		out = append(out, itemOf(r))
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Status == "new" && out[j].Status != "new" })
	return out, nil
}

// ForTitle is what's on disk for a TMDB title not in the library (the
// title page's "◐ On disk, not in the library").
func (s *Service) ForTitle(ctx context.Context, kind string, tmdbID int64) (Item, bool) {
	rows, err := s.DB.Q.FoundForTitle(ctx, dbgen.FoundForTitleParams{Kind: kind, TmdbID: tmdbID})
	if err != nil || len(rows) == 0 {
		return Item{}, false
	}
	return itemOf(rows[0]), true
}

// CountNew is how many wait for the owner (Needs you).
func (s *Service) CountNew(ctx context.Context) int {
	n, _ := s.DB.Q.CountFoundNew(ctx)
	return int(n)
}

// skipName: folders a NAS, the OS or StayArrwhile keep in a root folder.
func skipName(name string) bool {
	low := strings.ToLower(name)
	switch {
	case strings.HasPrefix(name, "."), strings.HasPrefix(name, "@"), strings.HasPrefix(name, "#"), strings.HasPrefix(name, "$"):
		return true
	case low == "system volume information", low == "_recycle", low == "lost+found", low == "downloads", low == "_inbox":
		return true
	}
	return false
}

func slash(p string) string { return strings.ReplaceAll(p, `\`, "/") }

// key compares paths as a share does: slashes, no trailing slash, any case,
// and one Unicode form (a NAS may spell "Amélie" the other way from the
// database).
func key(p string) string {
	return strings.ToLower(norm.NFC.String(strings.TrimRight(slash(p), "/")))
}

// contents walks a folder (three levels at most) for its video or audio
// files: their count, size and the largest one.
func contents(dir string, music bool) (files int64, size int64, biggest string) {
	var big int64
	root := filepath.FromSlash(dir)
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil //nolint:nilerr // a folder we can't read is skipped
		}
		rel, _ := filepath.Rel(root, p)
		if d.IsDir() {
			if p != root && (strings.Count(rel, string(filepath.Separator)) >= 3 || skipName(d.Name())) {
				return filepath.SkipDir
			}
			return nil
		}
		ext := filepath.Ext(d.Name())
		if (music && !parser.IsAudioExtension(ext)) || (!music && !parser.IsVideoExtension(ext)) {
			return nil
		}
		if !music && parser.SampleRe().MatchString(d.Name()) {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil //nolint:nilerr // vanished meanwhile
		}
		files++
		size += info.Size()
		if info.Size() > big {
			big, biggest = info.Size(), slash(p)
		}
		return nil
	})
	return files, size, biggest
}

// Scan lists every root folder for what no title owns. It only reads.
func (s *Service) Scan(ctx context.Context) (Summary, error) {
	var sum Summary
	mode := s.Mode(ctx)
	if mode == Off {
		return sum, nil
	}
	roots, err := s.DB.Q.ListRootFolders(ctx)
	if err != nil {
		return sum, fmt.Errorf("list root folders: %w", err)
	}
	owned, err := s.DB.Q.ListOwnedPaths(ctx)
	if err != nil {
		return sum, fmt.Errorf("list library paths: %w", err)
	}
	have := make(map[string]bool, len(owned))
	for _, p := range owned {
		have[key(p)] = true
	}
	mm, _ := s.Settings.MediaManagement(ctx)
	recycle := key(mm.RecycleBin)
	start := s.Clock.Now().UnixMilli()
	for _, root := range roots {
		if ctx.Err() != nil {
			return sum, ctx.Err()
		}
		entries, err := os.ReadDir(filepath.FromSlash(root.Path))
		if err != nil {
			continue // unreachable: keep what was found there
		}
		sum.Roots++
		music := root.Kind == "music"
		for _, e := range entries {
			name := e.Name()
			if skipName(name) {
				continue
			}
			p := strings.TrimRight(slash(root.Path), "/") + "/" + name
			low := key(p)
			// Item 161: a Various Artists folder stays listed while any of its
			// compilations isn't in the library, though the library's Various
			// Artists may live in it and know some of its files.
			va := music && e.IsDir() && isCompilationsFolder(name)
			if low == recycle || (have[low] && !va) {
				continue
			}
			var files, size int64
			video := ""
			loose := false
			switch {
			case e.IsDir():
				if files, size, video = contents(p, music); files == 0 {
					continue
				}
			case !music && parser.IsVideoExtension(filepath.Ext(name)) && !parser.SampleRe().MatchString(name):
				info, err := e.Info()
				if err != nil {
					continue
				}
				files, size, video, loose = 1, info.Size(), p, true
			default:
				continue
			}
			if video != "" && have[key(video)] && !va {
				continue // the library knows the file (a film's folder named otherwise)
			}
			if va {
				if units, stray := compilationsIn(filepath.FromSlash(p)); len(left(units, have)) == 0 && stray == 0 {
					continue
				}
			}
			sum.Found++
			title, year := guess(name, root.Kind, loose)
			qid := int64(0)
			if !music {
				qid = int64(parser.QualityOf(name).ID)
			}
			row, err := s.DB.Q.UpsertFound(ctx, dbgen.UpsertFoundParams{Kind: root.Kind, RootFolderID: root.ID, Path: p, Loose: b2i(loose), Name: name,
				Title: title, Year: int64(year), QualityID: qid, Size: size, Files: files, VideoPath: video, Now: s.Clock.Now().UnixMilli()})
			if err != nil {
				return sum, fmt.Errorf("record %s: %w", p, err)
			}
			if row.FoundAt == row.SeenAt {
				sum.New++
			}
			if music {
				s.readMusicRow(ctx, row, have)
				continue
			}
			// No suggestion yet and no reason why (TMDB didn't answer last time): try.
			if row.MatchTmdbID == 0 && row.Note == "" && row.Status == "new" {
				s.suggest(ctx, row)
			}
		}
		if n, err := s.DB.Q.DeleteFoundNotSeen(ctx, dbgen.DeleteFoundNotSeenParams{RootFolderID: root.ID, Before: start}); err == nil {
			sum.Gone += int(n)
		}
	}
	if mode == Automatic {
		sum.Added = s.addSure(ctx)
		s.queueMusic(ctx)
	}
	if s.Bus != nil && (sum.New > 0 || sum.Gone > 0 || sum.Added > 0) {
		s.Bus.Publish(EventChanged, events.Admins, map[string]any{"new": sum.New, "gone": sum.Gone, "added": sum.Added})
	}
	return sum, nil
}

func b2i(b bool) int64 {
	if b {
		return 1
	}
	return 0
}

// guess reads a title and year from a folder or file name.
func guess(name, kind string, loose bool) (string, int) {
	n := name
	if loose {
		n = parser.RemoveFileExtension(n)
	}
	switch kind {
	case "tv":
		r := parser.ParseEpisode(n + " S01E01")
		if r.Title != "" {
			return r.Title, r.Year
		}
	case "music":
		return strings.TrimSpace(n), 0
	}
	r := parser.ParseFilm(n)
	if r.Title == "" {
		return strings.TrimSpace(n), 0
	}
	return r.Title, r.Year
}

// confidence compares a found title with a TMDB result: the same cleaned
// title and year is sure.
func confidence(title string, year int, cand string, candYear int) int64 {
	same := parser.CleanTitle(title) == parser.CleanTitle(cand)
	switch {
	case same && year > 0 && year == candYear:
		return 95
	case same && year > 0 && (year == candYear+1 || year == candYear-1):
		return 75
	case same && year == 0:
		return 70
	case same:
		return 50
	}
	return 30
}

// suggest looks the title up on TMDB and keeps the best match.
func (s *Service) suggest(ctx context.Context, r dbgen.FoundOnDisk) {
	if r.Title == "" {
		_ = s.DB.Q.SetFoundMatch(ctx, dbgen.SetFoundMatchParams{ID: r.ID, Note: "The name doesn't read as a title: pick the match yourself."})
		return
	}
	type cand struct {
		id          int
		title, post string
		year        int
	}
	var cs []cand
	switch {
	case r.Kind == "film" && s.LookupFilm != nil:
		res, err := s.LookupFilm(ctx, r.Title)
		if err != nil {
			s.Log.Warn("found on disk: look the film up", "name", r.Name, "err", err)
			return
		}
		for _, x := range res {
			cs = append(cs, cand{x.TMDbID, x.Title, x.PosterPath, x.Year})
		}
	case r.Kind == "tv" && s.LookupSeries != nil:
		res, err := s.LookupSeries(ctx, r.Title)
		if err != nil {
			s.Log.Warn("found on disk: look the series up", "name", r.Name, "err", err)
			return
		}
		for _, x := range res {
			cs = append(cs, cand{x.TMDbID, x.Title, x.PosterPath, x.Year})
		}
	default:
		return
	}
	var best *cand
	bestConf := int64(-1)
	for i := range cs {
		if c := confidence(r.Title, int(r.Year), cs[i].title, cs[i].year); c > bestConf {
			best, bestConf = &cs[i], c
		}
	}
	if best == nil {
		_ = s.DB.Q.SetFoundMatch(ctx, dbgen.SetFoundMatchParams{ID: r.ID, Note: "TMDB has nothing by that name: pick the match yourself."})
		return
	}
	_ = s.DB.Q.SetFoundMatch(ctx, dbgen.SetFoundMatchParams{ID: r.ID, TmdbID: int64(best.id), Title: best.title, Year: int64(best.year),
		Poster: best.post, Confidence: bestConf})
}

// addSure adds the films and series whose match is sure (Automatic); the
// artist folders go to Add all's job (queueMusic).
func (s *Service) addSure(ctx context.Context) int {
	rows, err := s.DB.Q.ListFound(ctx)
	if err != nil {
		return 0
	}
	n := 0
	for _, r := range rows {
		if r.Status != "new" || r.Kind == "music" || r.MatchTmdbID == 0 || r.Confidence < Sure {
			continue
		}
		if _, err := s.Add(ctx, r.ID, AddInput{}); err != nil {
			s.Log.Warn("found on disk: add a sure match", "name", r.Name, "err", err)
			continue
		}
		n++
	}
	return n
}

// Ignore keeps a found item out of the list (and Needs you); Restore
// brings it back.
func (s *Service) Ignore(ctx context.Context, id int64, ignore bool) (Item, error) {
	r, err := s.DB.Q.GetFound(ctx, id)
	if err != nil {
		return Item{}, notFound(err)
	}
	st := "new"
	if ignore {
		st = "ignored"
	}
	if err := s.DB.Q.SetFoundStatus(ctx, dbgen.SetFoundStatusParams{ID: id, Status: st}); err != nil {
		return Item{}, err
	}
	r.Status = st
	s.changed()
	return itemOf(r), nil
}

func (s *Service) changed() {
	if s.Bus != nil {
		s.Bus.Publish(EventChanged, events.Admins, map[string]any{})
	}
}

func notFound(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return library.ErrNotFound
	}
	return err
}

// AddInput says how to add a found item. TMDbID 0 takes the suggested
// match ("Match to…" sends another); MBID is a music folder's artist
// (empty: the one MusicBrainz has by exactly that name).
type AddInput struct {
	TMDbID    int64
	MBID      string
	ProfileID int64
	// MoveIntoFolder puts a loose film file into a folder of its own, named
	// by the naming rules (the only write to disk here).
	MoveIntoFolder bool
	// Monitor for a series: which episodes are monitored ("" = existing, so
	// nothing missing is searched for until the owner says). For an artist:
	// existing (the albums with files), all or none.
	Monitor string
}

// AddResult is what was added.
type AddResult struct {
	Kind     string `json:"kind"`
	ID       int64  `json:"id"`
	Title    string `json:"title"`
	Path     string `json:"path"`
	Linked   int    `json:"linked"`
	Unlinked int    `json:"unlinked"`
	Moved    bool   `json:"moved"`
	Summary  string `json:"summary"`
	// keep leaves the folder listed: its compilations are still being
	// added (item 161), and any not added stay listed with why.
	keep bool
}

// Add puts a found folder or file into the library as the title it
// matches, linking its files where they are.
func (s *Service) Add(ctx context.Context, id int64, in AddInput) (AddResult, error) {
	r, err := s.DB.Q.GetFound(ctx, id)
	if err != nil {
		return AddResult{}, notFound(err)
	}
	var res AddResult
	if r.Kind == "music" {
		res, err = s.addMusic(ctx, r, in)
	} else {
		tmdbID := in.TMDbID
		if tmdbID == 0 {
			tmdbID = r.MatchTmdbID
		}
		if tmdbID == 0 {
			return AddResult{}, &library.Problem{Status: 422, Title: "Pick the title", Detail: "There's no match to add it as.", Fix: "Use Match to… and pick the title.", Field: "tmdbId"}
		}
		if r.Kind == "film" {
			res, err = s.addFilm(ctx, r, tmdbID, in)
		} else {
			res, err = s.addSeries(ctx, r, tmdbID, in)
		}
	}
	if err != nil {
		return res, err
	}
	if !res.keep {
		if err := s.DB.Q.DeleteFound(ctx, r.ID); err != nil {
			s.Log.Warn("found on disk: added, but still listed; the next look tidies it", "path", r.Path, "err", err)
		}
	}
	s.Log.Info("found on disk: added", "kind", r.Kind, "name", r.Name, "title", res.Title, "linked", res.Linked, "moved", res.Moved)
	s.changed()
	// Films.Add and Series.Add announced the title before its files were
	// linked, so a title page that refetched then still offered Add (138
	// W2-7). Now that they are, say it changed.
	if s.Bus != nil {
		s.Bus.Publish(library.EventItemUpdated, events.Everyone, library.ItemEvent{Kind: res.Kind, ID: res.ID, Title: res.Title})
	}
	return res, nil
}

func (s *Service) addFilm(ctx context.Context, r dbgen.FoundOnDisk, tmdbID int64, in AddInput) (AddResult, error) {
	folder := r.Path
	if r.Loose != 0 {
		folder = "" // named by the rules below
	}
	film, err := s.Films.Add(ctx, library.AddFilm{TMDbID: int(tmdbID), ProfileID: in.ProfileID, RootFolderID: r.RootFolderID, Monitored: true, Path: folder})
	if err != nil {
		return AddResult{}, err
	}
	res := AddResult{Kind: "film", ID: film.ID, Title: film.Title, Path: film.Path}
	video := r.VideoPath
	if r.Loose != 0 && in.MoveIntoFolder {
		mm, _ := s.Settings.MediaManagement(ctx)
		ext := strings.ToLower(path.Ext(r.Name))
		name := r.Name
		if mm.RenameFilms {
			parsed := parser.ParseFilm(parser.RemoveFileExtension(r.Name))
			vals := naming.FilmValues(naming.Film{Title: film.Title, Year: int(film.Year), Quality: parser.QualityOf(r.Name).Name,
				Edition: parsed.Edition, ReleaseGroup: parsed.ReleaseGroup, VideoCodec: parsed.VideoCodec, AudioCodec: parsed.AudioCodec,
				HDR: strings.Join(parsed.HDR, " "), IMDbID: film.ImdbID, TMDbID: int(film.TmdbID)})
			name = naming.FilmFile(mm.FilmPattern, vals, naming.PathOptions{Colon: mm.ColonReplacement, Dots: mm.FilmDots}) + ext
		}
		dest := strings.TrimRight(film.Path, "/") + "/" + name
		if err := os.MkdirAll(filepath.FromSlash(film.Path), 0o755); err != nil { //nolint:gosec // the library's own folder mode
			return res, s.undoFilm(ctx, film.ID, fmt.Errorf("create the folder %s: %w", film.Path, err))
		}
		if err := fsx.RenameNoReplace(filepath.FromSlash(video), filepath.FromSlash(dest)); errors.Is(err, fs.ErrExist) { // never over a file
			return res, s.undoFilm(ctx, film.ID, &library.Problem{Status: 409, Title: "A file is in the way", Detail: dest + " exists already.", Fix: "Move it aside, or add the film without moving."})
		} else if err != nil {
			return res, s.undoFilm(ctx, film.ID, fmt.Errorf("move %s into its folder: %w", path.Base(video), err))
		}
		video, res.Moved = dest, true
	}
	if video != "" {
		if err := s.linkFilm(ctx, film.ID, video); err != nil {
			return res, err
		}
		res.Linked = 1
	}
	res.Path = film.Path
	res.Summary = fmt.Sprintf("Added %s (%d) from disk", film.Title, film.Year)
	if res.Moved {
		res.Summary += ", moved into " + path.Base(film.Path)
	}
	s.history(ctx, "film", film.ID, film.Title, r)
	return res, nil
}

// undoFilm takes a just-added film out again when its file couldn't follow.
func (s *Service) undoFilm(ctx context.Context, id int64, cause error) error {
	_, _ = s.Films.Delete(ctx, id)
	return cause
}

func (s *Service) linkFilm(ctx context.Context, filmID int64, video string) error {
	unlock, ok := s.turn(ctx, "film", filmID, s.addWait())
	if !ok {
		return beingMoved(ctx, "The film")
	}
	defer unlock()
	st, err := os.Stat(filepath.FromSlash(video))
	if err != nil {
		return fmt.Errorf("read %s: %w", video, err)
	}
	name := path.Base(video)
	// A name that only guesses its source takes its folder's, when that
	// names one (v0.4.4, Q-2's class: "Northlight (2024) [Bluray-1080p]/
	// Northlight.2024.1080p.mkv" is Bluray-1080p).
	q := parser.FileQuality(parser.ParseQuality(name), parser.ParseQuality(path.Base(path.Dir(slash(video)))))
	langs, _ := json.Marshal(parser.ParseLanguages(name))
	return s.DB.Tx(ctx, func(qq *dbgen.Queries) error {
		mf, err := qq.CreateMediaFile(ctx, dbgen.CreateMediaFileParams{Kind: "film", ItemID: filmID, Path: slash(video), Size: st.Size(),
			QualityID: int64(q.Quality.ID), RevisionVersion: int64(max(q.Revision.Version, 1)), RevisionReal: int64(q.Revision.Real),
			IsRepack: b2i(q.Revision.IsRepack), ReleaseGroup: parser.ParseReleaseGroup(name), SceneName: parser.RemoveFileExtension(name),
			Edition: parser.ParseEdition(name), LanguagesJson: string(langs), MediainfoJson: "{}", DateAdded: s.Clock.Now().UnixMilli()})
		if err != nil {
			return fmt.Errorf("record the file: %w", err)
		}
		return qq.SetFilmFile(ctx, dbgen.SetFilmFileParams{ID: filmID, FileID: &mf.ID})
	})
}

func (s *Service) addSeries(ctx context.Context, r dbgen.FoundOnDisk, tmdbID int64, in AddInput) (AddResult, error) {
	monitor := in.Monitor
	if monitor == "" {
		monitor = "existing"
	}
	sr, err := s.Series.Add(ctx, library.AddSeries{TMDbID: int(tmdbID), ProfileID: in.ProfileID, RootFolderID: r.RootFolderID, Monitored: true,
		Monitor: "none", Path: r.Path})
	if err != nil {
		return AddResult{}, err
	}
	res := AddResult{Kind: "series", ID: sr.ID, Title: sr.Title, Path: sr.Path}
	linked, unlinked, err := s.linkEpisodes(ctx, sr)
	if err != nil {
		return res, err
	}
	res.Linked, res.Unlinked = linked, unlinked
	if err := s.Series.ApplyMonitor(ctx, sr.ID, monitor); err != nil {
		return res, err
	}
	res.Summary = fmt.Sprintf("Added %s from disk · %d episode files matched", sr.Title, linked)
	if unlinked > 0 {
		res.Summary += fmt.Sprintf(" · %d didn't match an episode", unlinked)
	}
	s.history(ctx, "series", sr.ID, sr.Title, r)
	return res, nil
}

// linkEpisodes matches the video files in a series folder to its episodes
// by their names, where they are.
func (s *Service) linkEpisodes(ctx context.Context, sr dbgen.Series) (linked, unlinked int, err error) {
	unlock, ok := s.turn(ctx, "series", sr.ID, s.addWait())
	if !ok {
		return 0, 0, beingMoved(ctx, sr.Title)
	}
	defer unlock()
	root := filepath.FromSlash(sr.Path)
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !parser.IsVideoExtension(filepath.Ext(d.Name())) || parser.SampleRe().MatchString(d.Name()) {
			return nil //nolint:nilerr // skipped
		}
		rel := parser.ParseEpisode(parser.RemoveFileExtension(d.Name()))
		eps, _, err := s.Series.Resolve(ctx, sr, rel)
		if err != nil || len(eps) == 0 {
			unlinked++
			return nil //nolint:nilerr // counted
		}
		info, err := d.Info()
		if err != nil {
			unlinked++
			return nil //nolint:nilerr // counted
		}
		// A name that only guesses its source takes its folder's, or the
		// series folder's, when that names one (v0.4.4, Q-2's class).
		q := parser.FileQuality(parser.ParseEpisodeQuality(d.Name()), parser.ParseEpisodeQuality(filepath.Base(filepath.Dir(p))),
			parser.ParseEpisodeQuality(filepath.Base(root)))
		langs, _ := json.Marshal(parser.ParseEpisodeLanguages(d.Name()))
		err = s.DB.Tx(ctx, func(qq *dbgen.Queries) error {
			if _, err := qq.GetMediaFileByPath(ctx, slash(p)); err == nil {
				return errors.New("known already")
			}
			mf, err := qq.CreateMediaFile(ctx, dbgen.CreateMediaFileParams{Kind: "episode", ItemID: sr.ID, Path: slash(p), Size: info.Size(),
				QualityID: int64(q.Quality.ID), RevisionVersion: int64(max(q.Revision.Version, 1)), RevisionReal: int64(q.Revision.Real),
				IsRepack: b2i(q.Revision.IsRepack), ReleaseGroup: parser.ParseEpisodeReleaseGroup(d.Name()),
				SceneName: parser.RemoveFileExtension(d.Name()), LanguagesJson: string(langs), MediainfoJson: "{}", DateAdded: s.Clock.Now().UnixMilli()})
			if err != nil {
				return err
			}
			for _, e := range eps {
				if e.FileID != nil {
					continue
				}
				if err := qq.SetEpisodeFile(ctx, dbgen.SetEpisodeFileParams{ID: e.ID, FileID: &mf.ID}); err != nil {
					return err
				}
			}
			return nil
		})
		if err != nil {
			unlinked++
			return nil //nolint:nilerr // counted
		}
		linked++
		return nil
	})
	return linked, unlinked, nil
}

func (s *Service) history(ctx context.Context, kind string, id int64, title string, r dbgen.FoundOnDisk) {
	data, _ := json.Marshal(map[string]any{"what": "found", "from": r.Path, "to": title})
	h := dbgen.AddHistoryParams{At: s.Clock.Now().UnixMilli(), ItemKind: kind, ItemID: id, Event: "changed", SourceTitle: r.Name, QualityID: r.QualityID, DataJson: string(data)}
	switch kind {
	case "series":
		h.SeriesID = id
	case "artist":
		h.ArtistID = id
	}
	_, _ = s.DB.Q.AddHistory(ctx, h)
}

// JobKind is "Look now" on the Found on disk page: the root folders only,
// none of the disk scan's other checks.
const JobKind = "found_scan"

// turn takes a title's turn while its files are recorded (see Items),
// waiting at most wait (0: not at all), and no longer than ctx lasts; ok is
// false, and nothing is held, when it didn't come.
func (s *Service) turn(ctx context.Context, kind string, id int64, wait time.Duration) (func(), bool) {
	if s.Items == nil {
		return func() {}, true
	}
	if wait <= 0 {
		return s.Items.TryLock(kind, id)
	}
	return s.Items.LockWithin(ctx, kind, id, wait)
}

// addWait is how long an owner's Add waits for a title's turn.
func (s *Service) addWait() time.Duration {
	if s.TurnWait > 0 {
		return s.TurnWait
	}
	return 5 * time.Second
}

// beingMoved is an Add's answer when the title's turn didn't come: ctx's
// end, or a 409 saying its files are being moved or imported.
func beingMoved(ctx context.Context, what string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return &library.Problem{Status: 409, Title: "Being moved", Detail: what + "'s files are being moved or imported right now, so none were linked.",
		Fix: "Add it again once that has finished."}
}

// Register adds the found_scan job, found_compilations (item 161) and
// found_add_all. Add all runs with the metadata work it waits on (TMDB,
// MusicBrainz), not in the import pool: a long one would hold back
// downloads' imports.
func (s *Service) Register(q *jobs.Queue) {
	s.jobs = q
	q.Register(jobs.Kind{Name: CompilationsJob, Label: "Add compilations from disk", Pool: "import", Handler: s.runCompilations})
	q.Register(jobs.Kind{Name: AddAllJob, Label: "Add all sure matches from disk", Pool: "metadata", Handler: s.runAddAll})
	q.Register(jobs.Kind{Name: JobKind, Label: "Look for files on disk", Pool: "import", Handler: func(ctx context.Context, r *jobs.Run) error {
		if s.Mode(ctx) == Off {
			r.Progress(ctx, 1, "Found on disk is off (Files and naming)")
			return nil
		}
		r.Progress(ctx, 0.1, "Reading the root folders")
		sum, err := s.Scan(ctx)
		if err != nil {
			return err
		}
		msg := fmt.Sprintf("%d root folders read · %d not in the library · %d new", sum.Roots, sum.Found, sum.New)
		if sum.Added > 0 {
			msg += fmt.Sprintf(" · %d added", sum.Added)
		}
		r.Progress(ctx, 1, msg)
		return nil
	}})
}
