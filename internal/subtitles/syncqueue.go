package subtitles

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/mediainfo"
)

// Field notes item 58: nine syncs started by hand ran two at a time beside
// Plex, each reading a whole film from the NAS at full speed. Now every
// sync, whether "Try the sync again" (its own one-worker job pool) or the
// one after a download, goes through one gate, so only one runs at a time.
// Activity shows the one running and the ones queued, each with how long
// it is likely to take, and Cancel all stops them.

// syncOverhead is alass's own work after the audio is read.
const syncOverhead = 20 * time.Second

// assumedReadBps is how fast a film is assumed to be read before any sync
// has been timed: about 25 MB/s, a busy NAS over gigabit.
const assumedReadBps = 25 << 20

// SyncItem is one sync running or waiting, for Activity.
type SyncItem struct {
	JobID       int64  `json:"jobId,omitempty"`
	MediaFileID int64  `json:"mediaFileId"`
	Title       string `json:"title"`
	Lang        string `json:"lang"`
	ExpectedS   int64  `json:"expectedS"`
	StartedAt   int64  `json:"startedAt,omitempty"` // running only
}

// SyncQueue is the Activity panel's syncs.
type SyncQueue struct {
	Running *SyncItem  `json:"running,omitempty"`
	Queued  []SyncItem `json:"queued"` // the first 20
	// QueuedCount and QueuedExpectedS cover every queued sync.
	QueuedCount     int   `json:"queuedCount"`
	QueuedExpectedS int64 `json:"queuedExpectedS"`
}

type syncGate struct {
	once sync.Once
	slot chan struct{}

	mu  sync.Mutex
	now *SyncItem
	// ratio is how long syncs took against their estimate, smoothed.
	ratio float64
}

func (g *syncGate) init() { g.once.Do(func() { g.slot = make(chan struct{}, 1) }) }

// expected is how long a sync of r is likely to take: reading the file
// (paced to GentleReadRate times real time when gentle), then alass.
func (s *Service) expected(r FileRef, gentle bool) time.Duration {
	mi := mediainfo.Decode(r.MediaInfo)
	read := time.Duration(float64(r.Size) / assumedReadBps * float64(time.Second))
	if gentle && mi.Duration > 0 {
		read = max(read, time.Duration(mi.Duration/GentleReadRate*float64(time.Second)))
	}
	est := read + syncOverhead
	s.gate.mu.Lock()
	ratio := s.gate.ratio
	s.gate.mu.Unlock()
	if ratio > 0 {
		est = time.Duration(float64(est) * ratio)
	}
	return est.Round(time.Second)
}

func (s *Service) gentle(ctx context.Context) bool {
	return s.Settings == nil || s.Settings.Gentle(ctx)
}

// gated runs one sync through the gate: it waits for any sync before it,
// then shows as running in Activity, and learns how long it took.
func (s *Service) gated(ctx context.Context, r FileRef, lang string, sync func() error) error {
	s.gate.init()
	select {
	case s.gate.slot <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	}
	defer func() { <-s.gate.slot }()
	est := s.expected(r, s.gentle(ctx))
	start := time.Now()
	s.gate.mu.Lock()
	s.gate.now = &SyncItem{MediaFileID: r.MediaFileID, Title: r.Label(), Lang: lang, ExpectedS: int64(est / time.Second), StartedAt: s.now().UnixMilli()}
	s.gate.mu.Unlock()
	err := sync()
	took := time.Since(start)
	s.gate.mu.Lock()
	s.gate.now = nil
	if err == nil && est > 0 {
		r := float64(took) / float64(est)
		r = min(max(r, 0.05), 20)
		if s.gate.ratio == 0 {
			s.gate.ratio = r
		} else {
			s.gate.ratio = s.gate.ratio*0.7 + r*0.3
		}
	}
	s.gate.mu.Unlock()
	if err == nil {
		s.Log.Info("subtitle synced", "file", r.Label(), "lang", lang, "took_s", int(took.Seconds()), "expected_s", int(est.Seconds()))
	}
	return err
}

// Syncs lists the sync running now and the "Try the sync again" jobs
// waiting, with how long each is likely to take.
func (s *Service) Syncs(ctx context.Context) (SyncQueue, error) {
	q := SyncQueue{Queued: []SyncItem{}}
	s.gate.mu.Lock()
	if s.gate.now != nil {
		cur := *s.gate.now
		q.Running = &cur
	}
	s.gate.mu.Unlock()
	list, err := s.resyncJobs(ctx, false)
	if err != nil {
		return q, fmt.Errorf("list queued syncs: %w", err)
	}
	gentle := s.gentle(ctx)
	for _, j := range list {
		var a struct {
			SubtitleID int64 `json:"subtitleId"`
		}
		_ = json.Unmarshal([]byte(j.args), &a)
		item := SyncItem{JobID: j.id}
		if row, err := s.DB.Q.GetSubtitleFile(ctx, a.SubtitleID); err == nil {
			item.Lang, item.MediaFileID = row.Lang, row.MediaFileID
			if r, err := s.Ref(ctx, row.MediaFileID); err == nil {
				item.Title = r.Label()
				item.ExpectedS = int64(s.expected(r, gentle) / time.Second)
			}
		}
		q.QueuedCount++
		q.QueuedExpectedS += item.ExpectedS
		if len(q.Queued) < 20 {
			q.Queued = append(q.Queued, item)
		}
	}
	return q, nil
}

// CancelSyncs cancels every "Try the sync again" job, queued or running,
// and returns how many (Activity's Cancel all).
func (s *Service) CancelSyncs(ctx context.Context) (int, error) {
	if s.Jobs == nil {
		return 0, nil
	}
	list, err := s.resyncJobs(ctx, true)
	if err != nil {
		return 0, fmt.Errorf("list syncs: %w", err)
	}
	n := 0
	for _, j := range list {
		if err := s.Jobs.Cancel(ctx, j.id); err == nil {
			n++
		}
	}
	if n > 0 {
		s.Log.Info("subtitle syncs cancelled", "count", n)
	}
	return n, nil
}

type resyncJob struct {
	id   int64
	args string
}

// resyncJobs lists the queued "Try the sync again" jobs, oldest first, and
// the running one too when running is set.
func (s *Service) resyncJobs(ctx context.Context, running bool) ([]resyncJob, error) {
	q := `SELECT id, args_json FROM jobs WHERE kind = ? AND status = 'queued' ORDER BY id`
	if running {
		q = `SELECT id, args_json FROM jobs WHERE kind = ? AND status IN ('queued', 'running') ORDER BY id`
	}
	rows, err := s.DB.SQL.QueryContext(ctx, q, JobResync)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []resyncJob
	for rows.Next() {
		var j resyncJob
		if err := rows.Scan(&j.id, &j.args); err != nil {
			return nil, err
		}
		out = append(out, j)
	}
	return out, rows.Err()
}
