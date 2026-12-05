// Package subtitles is StayArrwhile's Bazarr replacement: subtitle
// profiles (languages, forced, hearing-impaired), what every library file
// already has (embedded tracks seen by ffprobe, sidecars on disk), searches
// at providers (OpenSubtitles.com first) scored hash > release group >
// source/resolution > title, downloads within the provider's quota, a sync
// to the audio (alass) after each download, sidecars named "Name.en.srt",
// ".forced" and ".hi", and upgrades when a better match appears.
package subtitles

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/clock"
	"github.com/stayarrwhile/stayarrwhile/internal/db"
	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/events"
	"github.com/stayarrwhile/stayarrwhile/internal/itemlock"
	"github.com/stayarrwhile/stayarrwhile/internal/jobs"
	"github.com/stayarrwhile/stayarrwhile/internal/mediainfo"
	"github.com/stayarrwhile/stayarrwhile/internal/secrets"
	"github.com/stayarrwhile/stayarrwhile/internal/settings"
)

// Job kinds and events.
const (
	JobSearch  = "subtitle_search"  // one or more files, now (import, manual)
	JobMissing = "subtitle_missing" // the schedule: every file missing a wanted subtitle, plus upgrades
	JobResync  = "subtitle_resync"  // "Try the sync again" from Needs you

	EventDone   = "subtitle.done"
	EventFailed = "subtitle.failed"
)

// Service runs subtitles.
type Service struct {
	DB       *db.DB
	Secrets  *secrets.Store
	Settings *settings.Store
	Clock    clock.Clock
	Bus      *events.Bus
	Jobs     *jobs.Queue
	Log      *slog.Logger
	Zone     *time.Location

	Prober Prober
	// Facts reads a library file and stores what it found: the one reader
	// and writer of the file facts (v0.3.2). Embedded tracks come through it.
	Facts  FactsReader
	Syncer Syncer
	// Recycle moves a file into the recycle bin (never deletes); folder is
	// the film or series folder.
	Recycle func(ctx context.Context, folder, path string) (string, error)

	// HTTP is the client for providers; OpenSubtitlesURL overrides the API
	// root (tests, the e2e fakes).
	HTTP             *http.Client
	OpenSubtitlesURL string
	Version          string

	// WorkDir is a local folder for a subtitle's work files (the download,
	// the sync's output) before the finished sidecar is copied beside the
	// video; "" uses the system's temp folder. v0.4.0, item 64: they were
	// written beside the video, so on a NAS share every clean-up landed in
	// its recycle bin.
	WorkDir string

	// Items is the app's one turn per title (item 157 D-9), shared with
	// searches, imports and moves. A subtitle is written, replaced or
	// recycled only in its title's turn (item 156 M-2: one written while
	// the title's folder was copied to another disk stayed in the old
	// folder, its row pointing at a file that wasn't there). TurnWait is how
	// long a write waits for it (0 = 30 s): a move holds it for its whole
	// copy, and then the write is left for the next run.
	Items    *itemlock.Locks
	TurnWait time.Duration

	// Refused is told a subtitle search a provider refused twice in a row
	// with the same words (v0.4.0, item 68: OpenSubtitles' "Invalid
	// domain" for one title, retried every few hours). It returns true when
	// the autopilot takes it over: the search then stops until the owner
	// says Try again. False keeps the old way (searched again every run).
	Refused func(ctx context.Context, r FileRef, lang, detail string) bool

	mu     sync.Mutex
	active map[int64]string        // media file → what's happening ("fetching en")
	files  map[int64]chan struct{} // one job at a time per media file (item 129, R5-7)
	// fileWaits is told when a job waits for another on the same file (tests).
	fileWaits func(mediaFileID int64)
	clients   map[string]cachedClient
	tools     *ToolStatus
	gate      syncGate // one sync at a time (item 58)
}

type cachedClient struct {
	key string
	p   Provider
}

func (s *Service) now() time.Time { return s.Clock.Now() }

func (s *Service) zone() *time.Location {
	if s.Zone != nil {
		return s.Zone
	}
	return time.Local
}

func (s *Service) clock(t time.Time) string { return t.In(s.zone()).Format("15:04") }

// Register adds the subtitle jobs.
func (s *Service) Register(q *jobs.Queue) {
	q.Register(jobs.Kind{Name: JobSearch, Label: "Subtitle search", Pool: "subtitles", Handler: s.jobSearch})
	q.Register(jobs.Kind{Name: JobMissing, Label: "Subtitle search", Pool: "subtitles", Handler: s.jobMissing})
	// One at a time, in a pool of its own, so Activity's queue is honest (item 58).
	q.Register(jobs.Kind{Name: JobResync, Label: "Subtitle sync", Pool: "subsync", Handler: s.jobResync})
}

func (s *Service) setActive(id int64, step string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.active == nil {
		s.active = map[int64]string{}
	}
	if step == "" {
		delete(s.active, id)
	} else {
		s.active[id] = step
	}
}

// ErrTitleBusy: the title's files are being moved (or imported) and its
// turn didn't come in time, so nothing was written; the next run tries
// again.
var ErrTitleBusy = errors.New("its files are being moved or imported right now: tried again later")

// titleTurn takes the turn of r's title (a film, or an episode's series)
// for a write beside its files: ErrTitleBusy when it didn't come within
// TurnWait.
func (s *Service) titleTurn(ctx context.Context, r FileRef) (func(), error) {
	if s.Items == nil {
		return func() {}, nil
	}
	wait := s.TurnWait
	if wait <= 0 {
		wait = 30 * time.Second
	}
	kind, id := r.itemKind()
	unlock, ok := s.Items.LockWithin(ctx, kind, id, wait)
	if !ok {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		return nil, ErrTitleBusy
	}
	return unlock, nil
}

// lockFile holds a media file for one subtitle job at a time: two at once
// (the schedule and an import's search, say) both downloaded and synced
// the same subtitle, and the second recycled the first (field notes item
// 129, R5-7). The second waits, then sees what the first placed.
func (s *Service) lockFile(ctx context.Context, id int64) (func(), error) {
	s.mu.Lock()
	if s.files == nil {
		s.files = map[int64]chan struct{}{}
	}
	ch, ok := s.files[id]
	if !ok {
		ch = make(chan struct{}, 1)
		s.files[id] = ch
	}
	wait := s.fileWaits
	s.mu.Unlock()
	select {
	case ch <- struct{}{}:
		return func() { <-ch }, nil
	default:
	}
	if wait != nil {
		wait(id)
	}
	select {
	case ch <- struct{}{}:
		return func() { <-ch }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// Active lists what's being worked on now (media file → step).
func (s *Service) Active() map[int64]string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make(map[int64]string, len(s.active))
	for k, v := range s.active {
		out[k] = v
	}
	return out
}

// Run queues a subtitle search after every import and upgrade, and stops
// when ctx ends.
func (s *Service) Run(ctx context.Context) {
	// Queued: a dropped import means no subtitle search for that file until
	// the scheduled one (v0.2.3, hardening E4).
	sub := s.Bus.SubscribeQueued(func(e events.Event) bool {
		return e.Type == "import.done" || e.Type == "upgrade.done"
	})
	defer sub.Close()
	for {
		select {
		case <-ctx.Done():
			return
		case e, ok := <-sub.C:
			if !ok {
				return
			}
			s.onImport(ctx, e)
		}
	}
}

func (s *Service) onImport(ctx context.Context, e events.Event) {
	st, err := s.LoadSettings(ctx)
	if err != nil || !st.SearchOnImport {
		return
	}
	d, _ := e.Data.(map[string]any)
	var paths []string
	if ps, ok := d["paths"].([]string); ok {
		paths = ps
	} else if p, ok := d["path"].(string); ok && p != "" {
		paths = []string{p}
	}
	var ids []int64
	for _, p := range paths {
		// Films and episodes only: an album's import names its track files
		// too, and they have no subtitles to find (field notes item 91).
		if mf, err := s.DB.Q.GetMediaFileByPath(ctx, p); err == nil && (mf.Kind == "film" || mf.Kind == "episode") {
			ids = append(ids, mf.ID)
		}
	}
	if len(ids) == 0 {
		return
	}
	if _, _, err := s.Jobs.Enqueue(ctx, JobSearch, map[string]any{"mediaFileIds": ids, "reason": "import"},
		jobs.EnqueueOptions{Trigger: jobs.TriggerSystem, Priority: 5}); err != nil && ctx.Err() == nil {
		s.Log.Warn("subtitle search after import not queued", "err", err)
	}
}

// SearchItem queues a search for every file of a film or series (the
// item page's "Search subtitles").
func (s *Service) SearchItem(ctx context.Context, kind string, id int64) (jobs.View, error) {
	ids, err := s.itemFiles(ctx, kind, id)
	if err != nil {
		return jobs.View{}, err
	}
	if len(ids) == 0 {
		return jobs.View{}, errors.New("there's no file on disk to find subtitles for yet")
	}
	v, _, err := s.Jobs.Enqueue(ctx, JobSearch, map[string]any{"mediaFileIds": ids, "reason": "manual"},
		jobs.EnqueueOptions{Trigger: jobs.TriggerManual, Priority: 10})
	return v, err
}

func (s *Service) itemFiles(ctx context.Context, kind string, id int64) ([]int64, error) {
	switch kind {
	case "film":
		f, err := s.DB.Q.GetFilm(ctx, id)
		if err != nil {
			return nil, err
		}
		if f.FileID == nil {
			return nil, nil
		}
		return []int64{*f.FileID}, nil
	case "series":
		rows, err := s.DB.Q.ListSeriesMediaFileIDs(ctx, id)
		if err != nil {
			return nil, err
		}
		out := make([]int64, 0, len(rows))
		for _, r := range rows {
			if r != nil {
				out = append(out, *r)
			}
		}
		return out, nil
	}
	return nil, fmt.Errorf("unknown kind %q", kind)
}

// FileRef is a library file with what a search needs to know about it.
type FileRef struct {
	MediaFileID      int64
	Path             string
	Size             int64
	Kind             string // film | episode
	FilmID           int64
	SeriesID         int64
	EpisodeID        int64
	Title            string
	Year             int
	Season, Episode  int
	TMDbID           int64
	IMDbID           string
	SceneName        string
	ReleaseGroup     string
	QualityProfileID int64
	MediaInfo        string
	ItemFolder       string
	// OriginalLang is TMDB's original language for the film or series
	// (ISO 639-1, "" unknown): what "Only what I can't understand" falls
	// back on when the file's audio says nothing (item 115).
	OriginalLang string
}

// Label is "Northlight" or "Undertow · S02E03".
func (r FileRef) Label() string {
	if r.Kind == "episode" {
		return fmt.Sprintf("%s · S%02dE%02d", r.Title, r.Season, r.Episode)
	}
	return r.Title
}

func (r FileRef) itemKind() (string, int64) {
	if r.Kind == "episode" {
		return "series", r.SeriesID
	}
	return "film", r.FilmID
}

// Ref loads one library file.
func (s *Service) Ref(ctx context.Context, mediaFileID int64) (FileRef, error) {
	mf, err := s.DB.Q.GetMediaFile(ctx, mediaFileID)
	if err != nil {
		return FileRef{}, fmt.Errorf("library file %d: %w", mediaFileID, err)
	}
	switch mf.Kind {
	case "film", "episode":
	default:
		return FileRef{}, &SkipError{Reason: SkipNotVideo, Path: mf.Path}
	}
	if mf.Kind == "film" {
		r, err := s.DB.Q.GetFilmFileRef(ctx, mediaFileID)
		if err != nil {
			return FileRef{}, fmt.Errorf("film for file %d: %w", mediaFileID, err)
		}
		return FileRef{MediaFileID: r.MediaFileID, Path: filepath.FromSlash(r.Path), Size: r.Size, Kind: "film", FilmID: r.FilmID,
			Title: r.Title, Year: int(r.Year), TMDbID: r.TmdbID, IMDbID: r.ImdbID, SceneName: r.SceneName, ReleaseGroup: r.ReleaseGroup,
			QualityProfileID: r.ProfileID, MediaInfo: r.MediainfoJson, ItemFolder: filepath.FromSlash(r.ItemPath), OriginalLang: r.OriginalLanguage}, nil
	}
	r, err := s.DB.Q.GetEpisodeFileRef(ctx, mediaFileID)
	if errors.Is(err, sql.ErrNoRows) {
		return FileRef{}, &SkipError{Reason: SkipNoEpisode, Path: mf.Path}
	}
	if err != nil {
		return FileRef{}, fmt.Errorf("episode for file %d: %w", mediaFileID, err)
	}
	return FileRef{MediaFileID: r.MediaFileID, Path: filepath.FromSlash(r.Path), Size: r.Size, Kind: "episode", SeriesID: r.SeriesID,
		EpisodeID: r.EpisodeID, Title: r.Title, Year: int(r.Year), Season: int(r.SeasonNumber), Episode: int(r.EpisodeNumber),
		TMDbID: r.TmdbID, IMDbID: r.ImdbID, SceneName: r.SceneName, ReleaseGroup: r.ReleaseGroup, QualityProfileID: r.ProfileID,
		MediaInfo: r.MediainfoJson, ItemFolder: filepath.FromSlash(r.ItemPath), OriginalLang: r.OriginalLanguage}, nil
}

// Why a library file has no subtitles to look for (field notes item 91).
const (
	SkipNotVideo  = "not_video"  // a music track
	SkipNoEpisode = "no_episode" // an episode file no episode holds
)

// SkipError is a file a subtitle search passes over, in plain words.
type SkipError struct {
	Reason string
	Path   string
}

func (e *SkipError) Error() string {
	name := filepath.Base(filepath.FromSlash(e.Path))
	if e.Reason == SkipNotVideo {
		return name + " is a music file, which has no subtitles"
	}
	return name + " isn't matched to an episode yet, so there's nothing to search for"
}

// skipSummary is the job summary's line for the files it passed over.
func skipSummary(n map[string]int) []string {
	var out []string
	if c := n[SkipNoEpisode]; c > 0 {
		out = append(out, fmt.Sprintf("%s matched to an episode yet, skipped", countOf(c, "file isn't", "files aren't")))
	}
	if c := n[SkipNotVideo]; c > 0 {
		out = append(out, fmt.Sprintf("%s skipped (no subtitles for music)", countOf(c, "music file", "music files")))
	}
	return out
}

func countOf(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}

// ProfileOf resolves the subtitle profile for a file's film or series.
func (s *Service) ProfileOf(ctx context.Context, r FileRef) Assignment {
	kind, id := r.itemKind()
	return s.Resolve(ctx, kind, id, r.QualityProfileID)
}

// --- what a file has ---

// refresh brings a file's subtitle rows up to date: embedded tracks (read
// once per version of the file) and sidecars on disk. Rows whose file has
// gone are removed.
func (s *Service) refresh(ctx context.Context, r FileRef, st Settings) ([]dbgen.SubtitleFile, error) {
	now := s.now().UnixMilli()
	rows, err := s.DB.Q.ListSubtitleFiles(ctx, r.MediaFileID)
	if err != nil {
		return nil, fmt.Errorf("read subtitles: %w", err)
	}
	vst, err := os.Stat(r.Path)
	if err != nil {
		return rows, fmt.Errorf("the video isn't on disk: %w", err)
	}
	// Embedded tracks. The file is read once per version, through the one
	// reader and writer of the file facts (v0.3.2): whoever reads it first
	// (the import, "Read file details" or this search) stores the lot, video
	// and audio facts included, and the others use that.
	if st.Embedded && s.Facts != nil {
		mi := mediainfo.Decode(r.MediaInfo)
		known := mi.ProbedAt > 0 && mi.Size == vst.Size()
		if !known {
			got, rerr := s.Facts.Read(ctx, r.MediaFileID)
			switch {
			case errors.Is(rerr, ErrToolMissing):
				// No ffprobe: Health says so; tried again once it's installed.
				s.Log.Debug("ffprobe missing; embedded subtitles not checked", "path", r.Path)
			case rerr != nil:
				s.Log.Debug("embedded subtitles not checked", "path", r.Path, "err", rerr)
			default:
				mi, known = got, true
				if mi.ProbeError != "" {
					s.Log.Info("couldn't probe a library file", "path", r.Path, "err", mi.ProbeError)
				}
			}
		}
		if known {
			if err := s.syncEmbedded(ctx, r.MediaFileID, rows, mi, now); err != nil {
				return rows, err
			}
		}
	}
	// Sidecars, recorded in the title's turn without waiting for it (F35):
	// while its folder is being moved, the paths here are about to change,
	// so nothing is recorded until the next run; what the file has is still
	// reported in full.
	if s.Items != nil {
		kind, id := r.itemKind()
		unlock, ok := s.Items.TryLock(kind, id)
		if !ok {
			return s.asItStands(ctx, r)
		}
		defer unlock()
		if !s.stillThere(ctx, r) {
			return s.asItStands(ctx, r)
		}
	}
	cars, err := ScanSidecars(r.Path)
	if err != nil {
		return rows, fmt.Errorf("list the folder: %w", err)
	}
	rows, _ = s.DB.Q.ListSubtitleFiles(ctx, r.MediaFileID)
	known := map[string]bool{}
	for _, row := range rows {
		if row.Path == "" {
			continue
		}
		if _, err := os.Stat(filepath.FromSlash(row.Path)); err != nil {
			_ = s.DB.Q.DeleteSubtitleFile(ctx, row.ID) // removed outside StayArrwhile
			continue
		}
		known[filepath.Clean(filepath.FromSlash(row.Path))] = true
	}
	for _, c := range cars {
		if known[filepath.Clean(c.Path)] {
			continue
		}
		if _, err := s.DB.Q.UpsertSubtitleFile(ctx, dbgen.UpsertSubtitleFileParams{MediaFileID: r.MediaFileID, Lang: c.Lang,
			Forced: b2i(c.Forced), Hi: b2i(c.HI), Source: "sidecar", Path: filepath.ToSlash(c.Path), StreamIndex: -1,
			Codec: strings.TrimPrefix(c.Ext, "."), Sync: "none", Now: now}); err != nil {
			return rows, fmt.Errorf("record sidecar: %w", err)
		}
	}
	return s.DB.Q.ListSubtitleFiles(ctx, r.MediaFileID)
}

// asItStands is what r has when its sidecars can't be recorded now (its
// title is busy, or the file has moved): the rows as recorded, embedded
// tracks just read included, and the sidecars beside it not yet recorded,
// so nothing it has is searched for. Nothing is written.
func (s *Service) asItStands(ctx context.Context, r FileRef) ([]dbgen.SubtitleFile, error) {
	rows, err := s.DB.Q.ListSubtitleFiles(ctx, r.MediaFileID)
	if err != nil {
		return nil, fmt.Errorf("read subtitles: %w", err)
	}
	cars, err := ScanSidecars(r.Path)
	if err != nil {
		return rows, nil //nolint:nilerr // a folder being moved away: what's recorded is all there is
	}
	known := map[string]bool{}
	for _, row := range rows {
		if row.Path != "" {
			known[filepath.Clean(filepath.FromSlash(row.Path))] = true
		}
	}
	for _, c := range cars {
		if !known[filepath.Clean(c.Path)] {
			rows = append(rows, dbgen.SubtitleFile{MediaFileID: r.MediaFileID, Lang: c.Lang, Forced: b2i(c.Forced), Hi: b2i(c.HI),
				Source: "sidecar", Path: filepath.ToSlash(c.Path), StreamIndex: -1, Codec: strings.TrimPrefix(c.Ext, "."), Sync: "none"})
		}
	}
	return rows, nil
}

// syncEmbedded makes the "embedded" subtitle rows match the tracks ffprobe
// found in the file. A file that couldn't be read, or whose facts are an
// import's rather than its own, has none. Nothing is written when the rows
// already match.
func (s *Service) syncEmbedded(ctx context.Context, mediaFileID int64, rows []dbgen.SubtitleFile, mi mediainfo.Facts, now int64) error {
	var tracks []Track
	if mi.Read() {
		tracks = mi.Subtitles
	}
	have := map[int64]dbgen.SubtitleFile{}
	for _, row := range rows {
		if row.Source == "embedded" {
			have[row.StreamIndex] = row
		}
	}
	seen := map[int64]bool{}
	for _, t := range tracks {
		seen[int64(t.Index)] = true
		if row, ok := have[int64(t.Index)]; ok && row.Lang == t.Lang && row.Forced == b2i(t.Forced) && row.Hi == b2i(t.HI) &&
			row.Codec == t.Codec && row.ReleaseName == t.Title {
			continue
		}
		if _, err := s.DB.Q.UpsertSubtitleFile(ctx, dbgen.UpsertSubtitleFileParams{MediaFileID: mediaFileID, Lang: t.Lang,
			Forced: b2i(t.Forced), Hi: b2i(t.HI), Source: "embedded", StreamIndex: int64(t.Index), Codec: t.Codec,
			ReleaseName: t.Title, Sync: "none", Now: now}); err != nil {
			return fmt.Errorf("record embedded subtitle: %w", err)
		}
	}
	for idx, row := range have {
		if !seen[idx] {
			_ = s.DB.Q.DeleteSubtitleFile(ctx, row.ID)
		}
	}
	return nil
}

// satisfies reports whether row covers w under profile p.
func satisfies(row dbgen.SubtitleFile, w Want, p Profile, st Settings) bool {
	if row.Lang != w.Lang || (row.Forced == 1) != w.Forced {
		return false
	}
	if row.Source == "embedded" && !st.Embedded {
		return false
	}
	if p.HearingImpaired == "only" && row.Hi == 0 && !w.Forced {
		return false
	}
	return true
}

// missing lists the wants no row covers.
func missing(rows []dbgen.SubtitleFile, p Profile, st Settings) []Want {
	var out []Want
	for _, w := range p.Wants() {
		ok := false
		for _, row := range rows {
			if satisfies(row, w, p, st) {
				ok = true
				break
			}
		}
		if !ok {
			out = append(out, w)
		}
	}
	return out
}

func b2i(b bool) int64 {
	if b {
		return 1
	}
	return 0
}
