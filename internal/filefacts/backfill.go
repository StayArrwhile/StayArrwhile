package filefacts

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/events"
	"github.com/stayarrwhile/stayarrwhile/internal/jobs"
	"github.com/stayarrwhile/stayarrwhile/internal/mediainfo"
	"github.com/stayarrwhile/stayarrwhile/internal/system"
)

// --- pause (kept in settings, so it survives a restart) ---

// Load reads the saved pause. Call it once at start-up.
func (s *Service) Load(ctx context.Context) error {
	var v stored
	if err := s.Settings.LoadJSON(ctx, settingsKey, &v); err != nil {
		return fmt.Errorf("load the file details pause: %w", err)
	}
	s.paused.Store(v.Paused)
	return nil
}

// Paused reports whether the owner has paused "Read file details".
func (s *Service) Paused() bool { return s.paused.Load() }

// Pause stops "Read file details" after the file it is on, and keeps it
// stopped (across restarts and scheduled runs) until Resume.
func (s *Service) Pause(ctx context.Context) error {
	if err := s.Settings.SaveJSON(ctx, settingsKey, stored{Paused: true, PausedAt: s.now().UnixMilli()}); err != nil {
		return fmt.Errorf("save the pause: %w", err)
	}
	s.paused.Store(true)
	s.changed()
	return nil
}

// Resume lifts the pause and carries on now.
func (s *Service) Resume(ctx context.Context) error {
	if err := s.Settings.SaveJSON(ctx, settingsKey, stored{}); err != nil {
		return fmt.Errorf("save the resume: %w", err)
	}
	s.paused.Store(false)
	s.changed()
	if _, _, err := s.Jobs.Enqueue(ctx, JobBackfill, nil, jobs.EnqueueOptions{Trigger: jobs.TriggerManual}); err != nil {
		return fmt.Errorf("start reading again: %w", err)
	}
	return nil
}

func (s *Service) changed() {
	if s.Bus != nil {
		s.Bus.Publish(EventRead, events.Admins, map[string]any{"status": true})
	}
}

// --- pacing ---

// Every is the gap between two reads now: GentleEvery or NormalEvery, by
// Background work on System.
func (s *Service) Every(ctx context.Context) time.Duration {
	if s.Settings == nil || s.Settings.Gentle(ctx) {
		return GentleEvery
	}
	return NormalEvery
}

// mayRead reports whether the backfill may start its next read at now: no
// import is running, and the pace's gap since the last read began has
// passed (a first read has nothing to wait for).
func mayRead(now, last time.Time, every time.Duration, importing bool) bool {
	return !importing && !now.Before(last.Add(every))
}

var (
	errPaused    = errors.New("paused")
	errNotNeeded = errors.New("read meanwhile")
)

// turn waits until the backfill may read its next file: the pace's gap
// since the last read has passed (by the injected clock), and no import is
// running. It returns errPaused when the owner pauses, errNotNeeded when
// stillDue says the file no longer needs reading (the import's own read,
// or a subtitle search, got to it while this one waited), or the
// context's error.
func (s *Service) turn(ctx context.Context, stillDue func() bool) error {
	every := s.Every(ctx)
	t := time.NewTicker(s.poll())
	defer t.Stop()
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		if s.Paused() {
			return errPaused
		}
		if !stillDue() {
			return errNotNeeded
		}
		importing := s.Importing != nil && s.Importing()
		s.mu.Lock()
		s.live.waiting = importing
		ready := mayRead(s.now(), s.lastRead, every, importing)
		if ready {
			s.lastRead = s.now()
		}
		s.mu.Unlock()
		if ready {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-t.C:
		}
	}
}

// --- the job ---

// pageSize is how many library files are listed at a time.
const pageSize = 200

// backfill is "Read file details": it goes through every film and episode
// file in id order, skips the ones read since they last changed and the
// ones not on disk, and reads the rest one at a time at the pace of
// Background work. Its progress is per file in the database, so a restart
// (the job is queued again) carries on where it stopped.
func (s *Service) backfill(ctx context.Context, r *jobs.Run) error {
	if s.Paused() {
		r.Progress(ctx, 1, s.Status(ctx).Message)
		return nil
	}
	if _, problem := s.Tool(ctx); problem != "" {
		r.Progress(ctx, 1, problem+", so no file was read. File details come from release names until it is.")
		return nil
	}
	s.mu.Lock()
	s.live = liveState{running: true, jobID: r.Job.ID}
	s.mu.Unlock()
	s.changed()
	defer func() {
		s.mu.Lock()
		s.live = liveState{}
		s.mu.Unlock()
		s.changed()
	}()

	c, err := s.DB.Q.CountFileFacts(ctx)
	if err != nil {
		return fmt.Errorf("count library files: %w", err)
	}
	total := c.Total
	var seen, read, failed, missing int64
	report := func(p float64) {
		c, err := s.DB.Q.CountFileFacts(ctx)
		if err != nil {
			return
		}
		if p < 0 {
			p = 0
			if total > 0 {
				p = min(float64(seen)/float64(total), 0.99)
			}
		}
		r.Progress(ctx, p, progressWords(c, missing))
	}
	report(-1)
	// Looking at files that need no read is paced too: Gentle rests as long
	// as the looking took (field notes item 58).
	looking := system.NewPacer(s.Settings == nil || s.Settings.Gentle(ctx))
	after := int64(0)
	for {
		rows, err := s.DB.Q.ListVideoFilesAfter(ctx, dbgen.ListVideoFilesAfterParams{After: after, Lim: pageSize})
		if err != nil {
			return fmt.Errorf("list library files: %w", err)
		}
		if len(rows) == 0 {
			break
		}
		for _, f := range rows {
			after = f.ID
			seen++
			if err := ctx.Err(); err != nil {
				return err
			}
			if s.Paused() {
				r.Progress(ctx, 1, s.Status(ctx).Message)
				return nil
			}
			st, err := os.Stat(filepath.FromSlash(f.Path))
			if err != nil || st.IsDir() {
				missing++ // not on disk (or its share isn't mounted): nothing to read, and not an error
				looking.Step(ctx)
				continue
			}
			size, mtime := st.Size(), st.ModTime().UnixMilli()
			if !due(f, size, mtime, s.now()) {
				looking.Step(ctx)
				continue
			}
			// The list may be minutes old by now, and an import's own read
			// can get to a new file first: look at the row as it is, now and
			// while waiting for this read's turn.
			stillDue := func() bool {
				mf, err := s.DB.Q.GetMediaFile(ctx, f.ID)
				if err != nil {
					return false // replaced or removed meanwhile
				}
				return due(dbgen.ListVideoFilesAfterRow{ID: mf.ID, Kind: mf.Kind, Path: mf.Path, ProbedAt: mf.ProbedAt, ProbeSize: mf.ProbeSize,
					ProbeMtime: mf.ProbeMtime, ProbeError: mf.ProbeError, ProbeTries: mf.ProbeTries}, size, mtime, s.now())
			}
			s.mu.Lock()
			before := s.lastRead
			s.mu.Unlock()
			if err := s.turn(ctx, stillDue); errors.Is(err, errPaused) {
				r.Progress(ctx, 1, s.Status(ctx).Message)
				return nil
			} else if errors.Is(err, errNotNeeded) {
				continue
			} else if err != nil {
				return err
			}
			// At the lowest CPU priority and in the idle I/O class, so Plex
			// and the rest of the box come first.
			facts, probed, err := s.read(mediainfo.LowPriority(ctx), f.ID, true)
			if err == nil && !probed {
				// Someone else read it in the instant before: this turn
				// wasn't used, so the next file needn't wait for it.
				s.mu.Lock()
				s.lastRead = before
				s.mu.Unlock()
				continue
			}
			switch {
			case errors.Is(err, mediainfo.ErrToolMissing):
				s.forgetTool()
				r.Progress(ctx, 1, "ffprobe isn't installed any more, so reading stopped. File details come from release names until it is.")
				return nil
			case ctx.Err() != nil:
				return ctx.Err()
			case errors.Is(err, ErrNotOnDisk):
				missing++
			case err != nil:
				// The database, not the file: let the queue try the job again.
				return err
			case facts.ProbeError != "":
				failed++
			default:
				read++
			}
			report(-1)
		}
	}
	c, err = s.DB.Q.CountFileFacts(ctx)
	if err != nil {
		return fmt.Errorf("count library files: %w", err)
	}
	msg := progressWords(c, missing)
	if read+failed == 0 {
		msg = "Nothing new to read · " + msg
	}
	r.Progress(ctx, 1, msg)
	s.Log.Info("file details read", "read", read, "failed", failed, "not_on_disk", missing, "files", c.Total)
	return nil
}

// progressWords is "Read 120 of 4,180 files", with what couldn't be read
// and what isn't on disk when there is any.
func progressWords(c dbgen.CountFileFactsRow, missing int64) string {
	msg := fmt.Sprintf("Read %s of %s %s", commas(c.ReadOk), commas(c.Total), files(int(c.Total)))
	if c.Failed > 0 {
		msg += fmt.Sprintf(" · %s couldn't be read", commas(c.Failed))
	}
	if missing > 0 {
		msg += fmt.Sprintf(" · %s not on disk", commas(missing))
	}
	return msg
}

// --- ffprobe, and the status the System screen shows ---

// Tool reports ffprobe's version, or why it can't be used ("ffprobe isn't
// installed"). Found, it is asked again after ten minutes; missing, after
// fifteen seconds, so one installed later shows up soon.
func (s *Service) Tool(ctx context.Context) (version, problem string) {
	s.mu.Lock()
	if t := s.tool; t != nil {
		ttl := 10 * time.Minute
		if t.problem != "" {
			ttl = 15 * time.Second
		}
		if time.Since(t.checked) < ttl {
			s.mu.Unlock()
			return t.version, t.problem
		}
	}
	s.mu.Unlock()
	t := &toolState{checked: time.Now()}
	if s.Prober == nil {
		t.problem = "ffprobe isn't set up"
	} else if v, err := s.Prober.Version(ctx); err != nil {
		t.problem = err.Error()
		if errors.Is(err, mediainfo.ErrToolMissing) {
			t.problem = "ffprobe isn't installed"
		}
	} else {
		t.version = v
	}
	s.mu.Lock()
	s.tool = t
	s.mu.Unlock()
	return t.version, t.problem
}

func (s *Service) forgetTool() {
	s.mu.Lock()
	s.tool = nil
	s.mu.Unlock()
}

// States of "Read file details".
const (
	StateReading     = "reading"     // working through the library
	StateWaiting     = "waiting"     // for an import to finish
	StatePaused      = "paused"      // by the owner
	StateIdle        = "idle"        // between runs
	StateUnavailable = "unavailable" // no ffprobe
)

// Status is what System shows of "Read file details".
type Status struct {
	State  string `json:"state"`
	Paused bool   `json:"paused"`
	// Total film and episode files; Read ones whose details are stored;
	// Failed ones ffprobe couldn't read.
	Total  int64 `json:"total"`
	Read   int64 `json:"read"`
	Failed int64 `json:"failed"`
	// Pace is gentle or normal; PerMinute the most files read in a minute.
	Pace      string `json:"pace"`
	PerMinute int    `json:"perMinute"`
	// Message says where it is, in plain words.
	Message string `json:"message"`
	// JobID is the running job (0 when none).
	JobID int64 `json:"jobId"`
	// Ffprobe is its version ("" when missing, with FfprobeError saying why).
	Ffprobe      string `json:"ffprobe"`
	FfprobeError string `json:"ffprobeError"`
}

// Status reports where "Read file details" is.
func (s *Service) Status(ctx context.Context) Status {
	st := Status{Paused: s.Paused(), Pace: "gentle"}
	every := s.Every(ctx)
	if every == NormalEvery {
		st.Pace = "normal"
	}
	st.PerMinute = int(time.Minute / every)
	if c, err := s.DB.Q.CountFileFacts(ctx); err == nil {
		st.Total, st.Read, st.Failed = c.Total, c.ReadOk, c.Failed
	}
	st.Ffprobe, st.FfprobeError = s.Tool(ctx)
	s.mu.Lock()
	live := s.live
	s.mu.Unlock()
	st.JobID = live.jobID
	counts := progressWords(dbgen.CountFileFactsRow{Total: st.Total, ReadOk: st.Read, Failed: st.Failed}, 0)
	left := st.Total - st.Read - st.Failed
	switch {
	case st.Paused:
		st.State, st.Message = StatePaused, "Paused · "+lowerFirst(counts)
	case st.FfprobeError != "":
		st.State = StateUnavailable
		st.Message = st.FfprobeError + ", so files can't be read. Their details come from release names."
	case live.running && live.waiting:
		st.State, st.Message = StateWaiting, "Waiting for an import to finish · "+lowerFirst(counts)
	case live.running:
		st.State, st.Message = StateReading, counts
	case st.Total == 0:
		st.State, st.Message = StateIdle, "No film or episode files yet"
	case left <= 0 && st.Failed == 0:
		st.State, st.Message = StateIdle, fmt.Sprintf("All %s %s read", commas(st.Total), files(int(st.Total)))
	case left <= 0:
		st.State, st.Message = StateIdle, counts
	default:
		st.State, st.Message = StateIdle, counts+" · the next run reads the rest"
	}
	return st
}

func lowerFirst(s string) string {
	if s == "" {
		return s
	}
	return string(s[0]|0x20) + s[1:]
}
