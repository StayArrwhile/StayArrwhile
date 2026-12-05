// Package scheduler turns schedules into jobs. Each schedule has an interval
// (editable on Settings · General) and optionally an anchor time of day for
// daily-or-longer schedules (backup at 03:00).
package scheduler

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/clock"
	"github.com/stayarrwhile/stayarrwhile/internal/db"
	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/events"
	"github.com/stayarrwhile/stayarrwhile/internal/jobs"
)

// Def describes a built-in schedule.
type Def struct {
	Kind     string          // job kind it enqueues
	Help     string          // one line for the General screen
	Default  time.Duration   // default interval
	Options  []time.Duration // the stepper's allowed intervals
	AtMinute int             // anchor (minutes after local midnight) or -1
	Hidden   bool            // internal housekeeping, not shown in the UI
	Manual   bool            // never runs on its own; "Run now" only
	// Spread makes the anchor a minute chosen at random, once per install,
	// in the Spread minutes after AtMinute, never on a quarter hour (item
	// 114: at 04:00 sharp MusicBrainz is busy with everyone's schedules).
	Spread int
	// WasAt is the anchor an install made before Spread may still have; it
	// moves to a spread minute once.
	WasAt int
}

// Defaults are the built-in schedules (ARCHITECTURE §5), in display order.
var Defaults = []Def{
	{Kind: "rss_sync", Help: "Checks every indexer feed for new releases", Default: 15 * time.Minute,
		Options: mins(5, 10, 15, 30, 60), AtMinute: -1},
	{Kind: "missing_search", Help: "Searches for wanted titles, 20 at a time", Default: 6 * time.Hour,
		Options: hours(1, 2, 3, 6, 12, 24), AtMinute: -1},
	{Kind: "upgrade_search", Help: "Looks for better releases until cutoff is met", Default: 12 * time.Hour,
		Options: hours(6, 12, 24, 48), AtMinute: -1},
	{Kind: "refresh_metadata", Help: "TMDB and MusicBrainz, then artwork, at a quiet minute of the night", Default: 24 * time.Hour,
		Options: hours(12, 24, 48, 168), AtMinute: 2 * 60, Spread: 3 * 60, WasAt: 4 * 60},
	{Kind: "disk_scan", Help: "Finds files added or removed outside StayArrwhile", Default: 12 * time.Hour,
		Options: hours(6, 12, 24), AtMinute: -1},
	// v0.3.2, the file facts: read-only on the media (stat and ffprobe).
	{Kind: "file_facts", Help: "Reads each film and episode file's details (resolution, HDR, audio, subtitles), a few files a minute; never changes a file", Default: 24 * time.Hour,
		Options: hours(6, 12, 24, 168), AtMinute: -1},
	{Kind: "indexer_health", Help: "Re-tests indexers resting after errors once their back-off ends", Default: 15 * time.Minute,
		Options: mins(15, 30, 60), AtMinute: -1},
	{Kind: "storm_warnings", Help: "Looks ahead for problems in the Forecast and offers one-click fixes", Default: time.Hour,
		Options: hours(1, 3, 6), AtMinute: -1},
	{Kind: "request_sync", Help: "Turns Plex watchlist titles into requests and moves open requests along", Default: 15 * time.Minute,
		Options: mins(5, 10, 15, 30, 60), AtMinute: -1},
	{Kind: "subtitle_missing", Help: "Fetches wanted subtitles that are still missing and better matches for recent ones", Default: 6 * time.Hour,
		Options: hours(1, 3, 6, 12, 24), AtMinute: -1},
	{Kind: "health_checks", Help: "Checks download clients, media servers, folders and metadata sources for the System screen", Default: 5 * time.Minute,
		Options: mins(5, 15, 30, 60), AtMinute: -1},
	{Kind: "update_check", Help: "Looks for a newer release, only when you turn the update check on; never installs anything", Default: 24 * time.Hour,
		Options: hours(24, 168), AtMinute: 6 * 60},
	{Kind: "backup", Help: "Database, secrets key and settings to /config/backups; how many are kept is set on System", Default: 24 * time.Hour,
		Options: hours(24, 48, 168), AtMinute: 3 * 60},
	{Kind: "selftest", Help: "Runs a short test job to check live updates reach this browser", Default: 168 * time.Hour,
		Options: hours(168), AtMinute: -1, Manual: true},
	{Kind: "housekeeping", Help: "Removes expired sessions and old job records", Default: time.Hour,
		Options: hours(1), AtMinute: -1, Hidden: true},
}

func mins(v ...int) []time.Duration {
	out := make([]time.Duration, len(v))
	for i, m := range v {
		out[i] = time.Duration(m) * time.Minute
	}
	return out
}

func hours(v ...int) []time.Duration {
	out := make([]time.Duration, len(v))
	for i, h := range v {
		out[i] = time.Duration(h) * time.Hour
	}
	return out
}

// Next computes the next run after from. Anchored schedules land on the
// anchor time of day (local time) at least interval−24h after from.
func Next(from time.Time, interval time.Duration, atMinute int) time.Time {
	if atMinute < 0 || interval < 24*time.Hour {
		return from.Add(interval)
	}
	base := from.Add(interval - 24*time.Hour)
	y, m, d := base.Date()
	cand := time.Date(y, m, d, atMinute/60, atMinute%60, 0, 0, base.Location())
	if !cand.After(base) {
		cand = cand.AddDate(0, 0, 1)
	}
	return cand
}

// Scheduler enqueues due schedules.
type Scheduler struct {
	db    *db.DB
	q     *jobs.Queue
	bus   *events.Bus
	clock clock.Clock
	log   *slog.Logger
	defs  map[string]Def
	order []string
	// Tick is how often due schedules are checked.
	Tick time.Duration
	// FirstRun is how long after the first start the schedules without a
	// set time of day first run (0 = a minute). Set it before Ensure.
	FirstRun time.Duration
	// Rand returns a number in [0, n) (Spread's minute; tests set it).
	Rand func(n int) int
}

// New returns a scheduler for defs (use Defaults).
func New(d *db.DB, q *jobs.Queue, bus *events.Bus, c clock.Clock, log *slog.Logger, defs []Def) *Scheduler {
	s := &Scheduler{db: d, q: q, bus: bus, clock: c, log: log, defs: map[string]Def{}, Tick: 5 * time.Second}
	for _, def := range defs {
		s.defs[def.Kind] = def
		s.order = append(s.order, def.Kind)
	}
	return s
}

// Ensure creates missing schedule rows with their defaults.
func (s *Scheduler) Ensure(ctx context.Context) error {
	now := s.clock.Now().In(time.Local)
	for _, kind := range s.order {
		def := s.defs[kind]
		if def.Spread > 0 {
			def.AtMinute = s.spread(def)
			if def.WasAt > 0 {
				if _, err := s.db.Q.MoveScheduleAnchor(ctx, dbgen.MoveScheduleAnchorParams{Kind: kind, AtMinute: int64(def.AtMinute),
					NextRun: Next(now, def.Default, def.AtMinute).UnixMilli(), OldAtMinute: int64(def.WasAt)}); err != nil {
					return fmt.Errorf("move schedule %s: %w", kind, err)
				}
			}
		}
		next := Next(now, def.Default, def.AtMinute)
		if def.AtMinute < 0 && !def.Manual {
			// First run soon after install rather than a full interval later.
			first := s.FirstRun
			if first <= 0 {
				first = time.Minute
			}
			next = now.Add(first)
		}
		if def.Manual {
			next = time.Date(9999, 1, 1, 0, 0, 0, 0, time.UTC)
		}
		err := s.db.Q.InsertScheduleIfMissing(ctx, dbgen.InsertScheduleIfMissingParams{
			Kind: kind, IntervalS: int64(def.Default / time.Second), AtMinute: int64(def.AtMinute), NextRun: next.UnixMilli(),
		})
		if err != nil {
			return fmt.Errorf("create schedule %s: %w", kind, err)
		}
	}
	return nil
}

// spread picks a Spread schedule's minute: never on a quarter hour, when
// other tools' schedules start.
func (s *Scheduler) spread(def Def) int {
	pick := rand.IntN
	if s.Rand != nil {
		pick = s.Rand
	}
	for range 100 {
		if m := def.AtMinute + pick(def.Spread); m%15 != 0 {
			return m
		}
	}
	return def.AtMinute + 7
}

// Run checks for due schedules until ctx is cancelled.
func (s *Scheduler) Run(ctx context.Context) {
	t := time.NewTicker(s.Tick)
	defer t.Stop()
	for {
		s.RunDue(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// RunDue enqueues every due schedule once.
func (s *Scheduler) RunDue(ctx context.Context) {
	now := s.clock.Now().In(time.Local)
	due, err := s.db.Q.DueSchedules(ctx, now.UnixMilli())
	if err != nil {
		if ctx.Err() == nil {
			s.log.Error("check schedules failed", "err", err)
		}
		return
	}
	for _, sc := range due {
		def, known := s.defs[sc.Kind]
		if !known || def.Manual {
			continue
		}
		v, _, err := s.q.Enqueue(ctx, sc.Kind, nil, jobs.EnqueueOptions{Trigger: jobs.TriggerSchedule})
		if err != nil {
			s.log.Error("scheduled job not queued", "kind", sc.Kind, "err", err)
			continue
		}
		id := v.ID
		// The next run comes from the schedule as it is now, read and written
		// in one transaction: the owner may have saved another interval since
		// the list of due schedules was read (v0.2.3, hardening S2).
		if err := s.db.Tx(ctx, func(q *dbgen.Queries) error {
			cur, err := q.GetSchedule(ctx, sc.Kind)
			if err != nil {
				return err
			}
			next := Next(now, time.Duration(cur.IntervalS)*time.Second, int(cur.AtMinute))
			return q.MarkScheduleRun(ctx, dbgen.MarkScheduleRunParams{LastRun: now.UnixMilli(), NextRun: next.UnixMilli(), LastJobID: &id, Kind: sc.Kind})
		}); err != nil {
			s.log.Error("schedule not advanced", "kind", sc.Kind, "err", err)
			continue
		}
		s.bus.Publish(events.ScheduleChanged, events.Admins, map[string]any{"kind": sc.Kind})
	}
}

// View is a schedule as shown on Settings · General.
type View struct {
	Kind           string  `json:"kind"`
	Label          string  `json:"label"`
	Help           string  `json:"help"`
	IntervalS      int64   `json:"intervalS"`
	OptionsS       []int64 `json:"optionsS"`
	AtMinute       int64   `json:"atMinute"`
	Enabled        bool    `json:"enabled"`
	Manual         bool    `json:"manual"`
	LastRun        int64   `json:"lastRun"`
	NextRun        int64   `json:"nextRun"`
	LastJobID      int64   `json:"lastJobId"`
	LastStatus     string  `json:"lastStatus"`
	LastMessage    string  `json:"lastMessage"`
	LastFinishedAt int64   `json:"lastFinishedAt"`
}

// List returns the visible schedules in display order.
func (s *Scheduler) List(ctx context.Context) ([]View, error) {
	rows, err := s.db.Q.ListSchedules(ctx)
	if err != nil {
		return nil, fmt.Errorf("list schedules: %w", err)
	}
	byKind := map[string]dbgen.ListSchedulesRow{}
	for _, r := range rows {
		byKind[r.Schedule.Kind] = r
	}
	out := []View{}
	for _, kind := range s.order {
		def := s.defs[kind]
		r, ok := byKind[kind]
		if !ok || def.Hidden {
			continue
		}
		out = append(out, s.view(def, r))
	}
	return out, nil
}

func (s *Scheduler) view(def Def, r dbgen.ListSchedulesRow) View {
	v := View{
		Kind: def.Kind, Label: s.q.Label(def.Kind), Help: def.Help,
		IntervalS: r.Schedule.IntervalS, AtMinute: r.Schedule.AtMinute, Enabled: r.Schedule.Enabled == 1,
		Manual: def.Manual, LastRun: r.Schedule.LastRun, NextRun: r.Schedule.NextRun,
		LastStatus: r.LastStatus, LastMessage: r.LastMessage, LastFinishedAt: r.LastFinishedAt,
	}
	if def.Manual {
		v.NextRun = 0
	}
	if r.Schedule.LastJobID != nil {
		v.LastJobID = *r.Schedule.LastJobID
	}
	for _, o := range def.Options {
		v.OptionsS = append(v.OptionsS, int64(o/time.Second))
	}
	return v
}

// Get returns one visible schedule.
func (s *Scheduler) Get(ctx context.Context, kind string) (View, error) {
	all, err := s.List(ctx)
	if err != nil {
		return View{}, err
	}
	for _, v := range all {
		if v.Kind == kind {
			return v, nil
		}
	}
	return View{}, ErrUnknown
}

// ErrUnknown is returned for a schedule kind that doesn't exist or is hidden.
var ErrUnknown = errors.New("unknown schedule")

// ErrInterval is returned when an interval isn't one of the allowed options.
var ErrInterval = errors.New("interval not allowed")

// Update changes a schedule's interval and enabled flag and recomputes its
// next run.
func (s *Scheduler) Update(ctx context.Context, kind string, interval time.Duration, enabled bool) (View, error) {
	def, ok := s.defs[kind]
	if !ok || def.Hidden || def.Manual {
		return View{}, ErrUnknown
	}
	allowed := false
	for _, o := range def.Options {
		allowed = allowed || o == interval
	}
	if !allowed {
		return View{}, ErrInterval
	}
	en := int64(0)
	if enabled {
		en = 1
	}
	// Read and written in one transaction, so the next run is worked out
	// from the last run as it is now, not as it was before a run that
	// started meanwhile (v0.2.3, hardening S2).
	err := s.db.Tx(ctx, func(q *dbgen.Queries) error {
		cur, err := q.GetSchedule(ctx, kind)
		if err != nil {
			return err
		}
		now := s.clock.Now().In(time.Local)
		base := now
		if cur.LastRun > 0 {
			base = time.UnixMilli(cur.LastRun).In(time.Local)
		}
		next := Next(base, interval, int(cur.AtMinute))
		if !next.After(now) {
			next = Next(now, interval, int(cur.AtMinute))
		}
		_, err = q.UpdateScheduleInterval(ctx, dbgen.UpdateScheduleIntervalParams{
			IntervalS: int64(interval / time.Second), Enabled: en, NextRun: next.UnixMilli(), Kind: kind,
		})
		return err
	})
	if errors.Is(err, sql.ErrNoRows) {
		return View{}, ErrUnknown
	}
	if err != nil {
		return View{}, fmt.Errorf("update schedule: %w", err)
	}
	s.bus.Publish(events.ScheduleChanged, events.Admins, map[string]any{"kind": kind})
	return s.Get(ctx, kind)
}

// RunNow enqueues the schedule's job immediately without moving its next
// scheduled run.
func (s *Scheduler) RunNow(ctx context.Context, kind string) (jobs.View, error) {
	def, ok := s.defs[kind]
	if !ok || def.Hidden {
		return jobs.View{}, ErrUnknown
	}
	if _, err := s.db.Q.GetSchedule(ctx, kind); err != nil {
		return jobs.View{}, fmt.Errorf("load schedule: %w", err)
	}
	v, _, err := s.q.Enqueue(ctx, kind, nil, jobs.EnqueueOptions{Trigger: jobs.TriggerManual, Priority: 10})
	if err != nil {
		return jobs.View{}, err
	}
	id := v.ID
	// Only the last run and its job: next_run is the scheduler's, and it
	// may have moved since this request began (v0.2.3, hardening S1).
	if err := s.db.Q.MarkScheduleRunNow(ctx, dbgen.MarkScheduleRunNowParams{
		LastRun: s.clock.Now().UnixMilli(), LastJobID: &id, Kind: kind,
	}); err != nil {
		return v, fmt.Errorf("record run: %w", err)
	}
	s.bus.Publish(events.ScheduleChanged, events.Admins, map[string]any{"kind": kind})
	return v, nil
}
