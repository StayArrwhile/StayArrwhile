// Package filefacts reads what film and episode files are (resolution,
// codec, HDR, audio and subtitle tracks) from the files themselves and
// keeps it in media_files (v0.3.2, "the file facts").
//
// It is strictly read-only on the media: it stats a file and runs ffprobe
// on it, and writes only to the database. It never creates, changes,
// moves, renames or deletes anything in a media folder.
//
// Three things read through it, one file at a time:
//
//   - the import, just after a file is in place (the "file_facts_files"
//     job, off the import's critical path);
//   - the subtitle service, when it needs a file's embedded tracks;
//   - "Read file details" (the "file_facts" job and schedule), which works
//     through the library a few files a minute, can be paused, waits while
//     an import runs, and carries on where it stopped after a restart.
package filefacts

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/clock"
	"github.com/stayarrwhile/stayarrwhile/internal/db"
	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/events"
	"github.com/stayarrwhile/stayarrwhile/internal/jobs"
	"github.com/stayarrwhile/stayarrwhile/internal/mediainfo"
	"github.com/stayarrwhile/stayarrwhile/internal/settings"
)

// Job kinds, the pool they run in, and the event.
const (
	// JobBackfill is "Read file details": the schedule, and Resume.
	JobBackfill = "file_facts"
	// JobFiles reads the files an import has just placed.
	JobFiles = "file_facts_files"
	// Pool has two workers: the backfill keeps one for hours, and an
	// import's files mustn't wait behind it.
	Pool = "filefacts"
	// EventRead is published when a file's facts were read or re-read.
	EventRead = "file.facts"
)

// Pacing of "Read file details" (Background work on System, field notes
// item 58). One file at a time either way.
const (
	// GentleEvery is the gap between two reads when Background work is
	// Gentle: three files a minute.
	GentleEvery = 20 * time.Second
	// NormalEvery is the gap when it is Normal: thirty files a minute.
	NormalEvery = 2 * time.Second
)

// A file that couldn't be read is tried again when its size or modified
// time changes; unchanged, after RetryBrokenAfter, and MaxTries times in
// all.
const (
	RetryBrokenAfter = 30 * 24 * time.Hour
	MaxTries         = 3
)

// settingsKey is where the pause is kept, so it survives a restart.
const settingsKey = "file_facts"

type stored struct {
	Paused   bool  `json:"paused"`
	PausedAt int64 `json:"pausedAt,omitempty"`
}

// ErrNotOnDisk means the library file isn't there to read (deleted outside
// StayArrwhile, or its share isn't mounted).
var ErrNotOnDisk = errors.New("the file isn't on disk")

// Service reads and keeps the file facts.
type Service struct {
	DB       *db.DB
	Clock    clock.Clock
	Settings *settings.Store
	Jobs     *jobs.Queue
	Bus      *events.Bus
	Log      *slog.Logger
	// Prober is ffprobe (or a fake).
	Prober mediainfo.Prober
	// Importing reports whether an import is placing files now; "Read file
	// details" waits while it is (nil = never).
	Importing func() bool
	// Poll is how often a waiting job looks at the clock, the pause and the
	// imports (0 = a second). Tests shorten it.
	Poll time.Duration

	slot     chan struct{} // one read at a time
	slotOnce sync.Once

	paused atomic.Bool

	mu       sync.Mutex
	lastRead time.Time // when the backfill last started a read (the injected clock)
	live     liveState
	tool     *toolState
}

type liveState struct {
	running bool
	waiting bool // for an import
	jobID   int64
}

type toolState struct {
	version, problem string
	checked          time.Time
}

func (s *Service) now() time.Time { return s.Clock.Now() }

func (s *Service) poll() time.Duration {
	if s.Poll > 0 {
		return s.Poll
	}
	return time.Second
}

// Register adds the jobs.
func (s *Service) Register(q *jobs.Queue) {
	q.Register(jobs.Kind{Name: JobBackfill, Label: "Read file details", Pool: Pool, Handler: s.backfill})
	q.Register(jobs.Kind{Name: JobFiles, Label: "Read file details", Pool: Pool, Handler: s.readFiles})
}

// --- the one reader and writer ---

func (s *Service) acquire(ctx context.Context) error {
	s.slotOnce.Do(func() { s.slot = make(chan struct{}, 1) })
	select {
	case s.slot <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (s *Service) release() { <-s.slot }

// Read makes sure a library file's stored facts are the file's own: it
// reads the file with ffprobe unless it was already read as it is now (same
// size and modified time), stores what it found, and returns it. A file
// ffprobe can't read is stored with why (Facts.ProbeError) and is not an
// error here.
//
// The errors are: mediainfo.ErrToolMissing (nothing was stored), ErrNotOnDisk
// and the context's. The file is only ever stat-ed and read by ffprobe.
func (s *Service) Read(ctx context.Context, mediaFileID int64) (mediainfo.Facts, error) {
	facts, _, err := s.read(ctx, mediaFileID, false)
	return facts, err
}

// read is Read. With retry, a file that couldn't be read last time is read
// again once it is due another try (see due), though it hasn't changed.
// probed says whether ffprobe ran: false when the stored facts were
// already the file's.
func (s *Service) read(ctx context.Context, id int64, retry bool) (facts mediainfo.Facts, probed bool, err error) {
	if s.Prober == nil {
		return mediainfo.Facts{}, false, fmt.Errorf("ffprobe: %w", mediainfo.ErrToolMissing)
	}
	if err := s.acquire(ctx); err != nil {
		return mediainfo.Facts{}, false, err
	}
	defer s.release()
	// The row as it is now, under the lock: whoever got here first (the
	// import's read, a subtitle search, "Read file details") has stored the
	// facts, and the others use them.
	mf, err := s.DB.Q.GetMediaFile(ctx, id)
	if err != nil {
		return mediainfo.Facts{}, false, fmt.Errorf("library file %d: %w", id, err)
	}
	prev := mediainfo.Decode(mf.MediainfoJson)
	path := filepath.FromSlash(mf.Path)
	st, err := os.Stat(path)
	if err != nil || st.IsDir() {
		return prev, false, ErrNotOnDisk
	}
	size, mtime := st.Size(), st.ModTime().UnixMilli()
	unchanged := mf.ProbedAt > 0 && mf.ProbeSize == size && mf.ProbeMtime == mtime
	if unchanged {
		again := retry && due(dbgen.ListVideoFilesAfterRow{ProbedAt: mf.ProbedAt, ProbeSize: mf.ProbeSize, ProbeMtime: mf.ProbeMtime,
			ProbeError: mf.ProbeError, ProbeTries: mf.ProbeTries}, size, mtime, s.now())
		if !again {
			return prev, false, nil
		}
	}
	facts, perr := s.Prober.Probe(ctx, path)
	if errors.Is(perr, mediainfo.ErrToolMissing) {
		return prev, false, perr
	}
	if ctx.Err() != nil {
		return prev, false, ctx.Err() // stopped half-way: not the file's fault
	}
	now := s.now().UnixMilli()
	tries := int64(0)
	if perr != nil {
		tries = 1
		if unchanged {
			tries = mf.ProbeTries + 1
		}
		facts = mediainfo.Failed(prev, size, mtime, now, perr.Error())
		s.Log.Info("couldn't read a library file's details", "path", mf.Path, "err", perr, "tries", tries)
	} else {
		facts.Size, facts.Mtime, facts.ProbedAt = size, mtime, now
	}
	if err := s.DB.Q.SetFileFacts(ctx, dbgen.SetFileFactsParams{ID: id, MediainfoJson: mediainfo.Encode(facts), ProbedAt: now,
		ProbeSize: size, ProbeMtime: mtime, ProbeError: facts.ProbeError, ProbeTries: tries}); err != nil {
		return facts, true, fmt.Errorf("store file details: %w", err)
	}
	if s.Bus != nil {
		s.Bus.Publish(EventRead, events.Everyone, map[string]any{"mediaFileId": id, "kind": mf.Kind, "itemId": mf.ItemID, "ok": perr == nil})
	}
	return facts, true, nil
}

// due reports whether the backfill should read a file whose size and
// modified time on disk are given: never read, changed since, or broken
// and due another try.
func due(f dbgen.ListVideoFilesAfterRow, size, mtime int64, now time.Time) bool {
	if f.ProbedAt == 0 || f.ProbeSize != size || f.ProbeMtime != mtime {
		return true
	}
	if f.ProbeError == "" {
		return false
	}
	return f.ProbeTries < MaxTries && now.Sub(time.UnixMilli(f.ProbedAt)) >= RetryBrokenAfter
}

// --- right after an import ---

// Known stores facts an import read from a file just before placing it
// (item 174's audio check), as this reader would have: with the placed
// file's size and modified time, so the read queued after the import
// finds them current and a file is still read once per version. Nothing
// stored, the queued read reads it.
func (s *Service) Known(ctx context.Context, id int64, facts mediainfo.Facts) {
	mf, err := s.DB.Q.GetMediaFile(ctx, id)
	if err != nil {
		return
	}
	st, err := os.Stat(filepath.FromSlash(mf.Path))
	if err != nil || st.IsDir() {
		return
	}
	now := s.now().UnixMilli()
	size, mtime := st.Size(), st.ModTime().UnixMilli()
	facts.Size, facts.Mtime, facts.ProbedAt = size, mtime, now
	if err := s.DB.Q.SetFileFacts(ctx, dbgen.SetFileFactsParams{ID: id, MediainfoJson: mediainfo.Encode(facts), ProbedAt: now,
		ProbeSize: size, ProbeMtime: mtime, ProbeError: facts.ProbeError}); err != nil {
		s.Log.Warn("an import's file details weren't stored; the file is read again", "path", mf.Path, "err", err)
		return
	}
	if s.Bus != nil {
		s.Bus.Publish(EventRead, events.Everyone, map[string]any{"mediaFileId": id, "kind": mf.Kind, "itemId": mf.ItemID, "ok": true})
	}
}

// Queue asks for files an import has just placed to be read, without
// waiting for it: a missing or failing ffprobe never holds an import up.
func (s *Service) Queue(ctx context.Context, mediaFileIDs []int64) {
	if len(mediaFileIDs) == 0 || s.Jobs == nil {
		return
	}
	if _, _, err := s.Jobs.Enqueue(ctx, JobFiles, map[string]any{"mediaFileIds": mediaFileIDs},
		jobs.EnqueueOptions{Trigger: jobs.TriggerSystem, Priority: 5}); err != nil && ctx.Err() == nil {
		s.Log.Warn("reading the new files' details not queued; the scheduled read will get to them", "err", err)
	}
}

func (s *Service) readFiles(ctx context.Context, r *jobs.Run) error {
	var args struct {
		MediaFileIDs []int64 `json:"mediaFileIds"`
	}
	if err := r.Args(&args); err != nil {
		return err
	}
	read, failed := 0, 0
	for i, id := range args.MediaFileIDs {
		facts, err := s.Read(ctx, id)
		switch {
		case errors.Is(err, mediainfo.ErrToolMissing):
			r.Progress(ctx, 1, "ffprobe isn't installed, so the new files weren't read; their details come from the release name")
			return nil
		case ctx.Err() != nil:
			return ctx.Err()
		case err != nil:
			// Gone again already (an upgrade replaced it), or not on disk: nothing to read.
			s.Log.Debug("a new file's details weren't read", "media_file_id", id, "err", err)
		case facts.ProbeError != "":
			failed++
		default:
			read++
		}
		r.Progress(ctx, float64(i+1)/float64(len(args.MediaFileIDs)), fmt.Sprintf("Read %s of %s new %s",
			commas(int64(i+1)), commas(int64(len(args.MediaFileIDs))), files(len(args.MediaFileIDs))))
	}
	msg := fmt.Sprintf("Read %s new %s", commas(int64(read)), files(read))
	if failed > 0 {
		msg += fmt.Sprintf(" · %s couldn't be read", commas(int64(failed)))
	}
	r.Progress(ctx, 1, msg)
	return nil
}

func files(n int) string {
	if n == 1 {
		return "file"
	}
	return "files"
}

// commas writes 4180 as "4,180".
func commas(n int64) string {
	s := fmt.Sprintf("%d", n)
	neg := ""
	if n < 0 {
		neg, s = "-", s[1:]
	}
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return neg + s
}
