package api

import (
	"errors"
	"net/http"
	"os"
	"runtime"
	"time"

	apigen "github.com/stayarrwhile/stayarrwhile/internal/api/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/db"
	"github.com/stayarrwhile/stayarrwhile/internal/downloads"
	"github.com/stayarrwhile/stayarrwhile/internal/indexers"
	"github.com/stayarrwhile/stayarrwhile/internal/jobs"
	"github.com/stayarrwhile/stayarrwhile/internal/scheduler"
	"github.com/stayarrwhile/stayarrwhile/internal/system"
)

// GetSystemStatus implements GET /system/status: version and uptime, and
// the System screen's dials (CPU, memory, database, job queue) and About.
func (s *Server) GetSystemStatus(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	ctx := r.Context()
	u := system.ReadUsage()
	now := s.Clock.Now()
	st := apigen.SystemStatus{
		Version: s.Version, Commit: s.Commit, StartedAt: s.started.UnixMilli(),
		UptimeS: int64(now.Sub(s.started) / time.Second), Os: runtime.GOOS, Arch: runtime.GOARCH,
		GoVersion: runtime.Version(), DbSizeBytes: db.SizeBytes(s.cfg.DBPath()), MemoryBytes: u.MemoryBytes,
		Goroutines: u.Goroutines, ConfigDir: s.cfg.ConfigDir, TimeZone: s.tz(),
		MediaDir: s.cfg.MediaDir, Listen: s.cfg.Addr(), UrlBase: s.cfg.URLBase, JournalMode: "unknown",
		Compat:      []string{"Sonarr v3", "Radarr v3", "Prowlarr v1", "Torznab/Newznab feeds"},
		InContainer: system.InContainer(),
	}
	if u.MemoryLimitBytes > 0 {
		st.MemoryLimitBytes = &u.MemoryLimitBytes
	}
	if u.CPUUsageUsec > 0 {
		st.CpuUsageUsec = &u.CPUUsageUsec
	}
	if u.AnonBytes > 0 {
		st.MemoryAnonBytes = &u.AnonBytes
	}
	st.GoSysBytes = &u.GoSysBytes
	if s.Sampler != nil {
		c := s.Sampler.Read()
		st.CpuKnown, st.CpuPercent, st.CpuCores, st.CpuPeakPercent = c.Known, float32(c.Percent), float32(c.Cores), float32(c.Peak)
		if !c.PeakAt.IsZero() {
			at := c.PeakAt.UnixMilli()
			st.CpuPeakAt = &at
		}
	}
	if fi, err := os.Stat(s.cfg.DBPath() + "-wal"); err == nil {
		st.DbWalBytes = fi.Size()
	}
	_ = s.DB.SQL.QueryRowContext(ctx, "PRAGMA journal_mode").Scan(&st.JournalMode)
	_ = s.DB.SQL.QueryRowContext(ctx, "SELECT sqlite_version()").Scan(&st.SqliteVersion)
	st.Schema, _ = s.DB.SchemaVersion(ctx)
	if _, free, err := system.DiskUsage(s.cfg.ConfigDir); err == nil {
		st.DiskFreeBytes = int64(free) //nolint:gosec // fits
	}
	if g, err := s.Settings.General(ctx); err == nil {
		st.PublicUrl = g.Server.PublicURL
	}
	st.Queue.Workers = s.Jobs.Workers()
	y, m, d := now.In(s.zone()).Date()
	since := time.Date(y, m, d, 0, 0, 0, 0, s.zone()).UnixMilli()
	if rows, err := s.DB.Q.CountJobsByStatus(ctx, since); err == nil {
		for _, row := range rows {
			switch row.Status {
			case jobs.StatusRunning:
				st.Queue.Running = int(row.N)
			case jobs.StatusQueued:
				st.Queue.Queued = int(row.N)
			case jobs.StatusFailed:
				st.Queue.FailedToday = int(row.N)
			}
		}
	}
	if s.Restored != nil {
		st.RestoredAt = &s.Restored.TakenAt
	}
	if s.Backups != nil {
		if list, err := s.Backups.List(ctx); err == nil && len(list) > 0 {
			st.LastBackupAt = &list[0].TakenAt
		}
	}
	writeJSON(w, http.StatusOK, st)
}

// GetShellSummary implements GET /system/summary.
func (s *Server) GetShellSummary(w http.ResponseWriter, r *http.Request) {
	p, ok := requireUser(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	g, err := s.Settings.General(ctx)
	if err != nil {
		s.serverError(w, r, "load settings", err)
		return
	}
	setup, err := s.Settings.Setup(ctx)
	if err != nil {
		s.serverError(w, r, "load setup state", err)
		return
	}
	out := apigen.ShellSummary{
		Now: s.Clock.Now().UnixMilli(), TimeZone: s.tz(),
		InstanceName: g.Server.InstanceName, SetupCompleted: setup.Completed,
	}
	out.Ui.Accent = apigen.ShellSummaryUiAccent(g.Interface.Accent)
	out.Ui.Animate = g.Interface.Animate
	out.Ui.Clock24 = g.Interface.Clock24
	out.Ui.ViewerDefaultForMembers = g.Interface.ViewerDefaultForMembers

	// Films, the queue and indexers are counted from phase 2; series,
	// music, forecast and requests arrive with their phases.
	var queue []downloads.QueueItem
	if s.Films != nil {
		if n, err := s.DB.Q.CountFilms(ctx); err == nil {
			out.Counts.Films = int(n)
		}
		if n, err := s.DB.Q.CountArtists(ctx); err == nil {
			out.Counts.Artists = int(n)
		}
		if q, err := s.Downloads.Queue(ctx); err == nil {
			queue = q
			// v0.3.3 (design review): "at sea" is what is at sea or unloading,
			// as Activity's At sea says; a delayed one is in Needs you.
			for _, it := range q {
				if it.State == downloads.StateAtSea || it.State == downloads.StateTaxiing {
					out.Counts.Activity++
				}
			}
		}
		out.ThroughputBps = s.Downloads.Speed()
		if ixs, err := s.Indexers.List(ctx); err == nil {
			// Item 165: each switched-on indexer counted once, by
			// indexers.Answering (as System health, the digest and the web
			// count): up, resting (back by itself) and waiting on the owner
			// add up to the total; switched-off ones are said apart.
			t := indexers.Count(ixs)
			resting, failing, off := t.Resting, t.Waiting, t.Off
			out.Counts.IndexersTotal, out.Counts.IndexersUp = t.On(), t.Up
			out.Counts.IndexersResting, out.Counts.IndexersFailing, out.Counts.IndexersOff = &resting, &failing, &off
		}
	}
	if s.Series != nil {
		if n, err := s.DB.Q.CountSeries(ctx); err == nil {
			out.Counts.Series = int(n)
		}
	}
	if s.Forecast != nil {
		from := s.Forecast.Today()
		if items, err := s.Forecast.Items(ctx, from, from.AddDate(0, 0, 7)); err == nil {
			out.Counts.Forecast = len(items)
		}
	}
	out.Disk.Path = s.cfg.MediaDir
	if total, free, err := system.DiskUsage(s.cfg.MediaDir); err == nil {
		out.Disk.Known = true
		out.Disk.TotalBytes, out.Disk.FreeBytes = int64(total), int64(free) //nolint:gosec // fits
	}

	if p.IsAdmin() && s.Health != nil {
		out.Counts.SystemIssues = s.Health.Problems(ctx)
	}
	s.householdCounts(ctx, p, &out)
	if p.IsAdmin() && s.Films != nil {
		// v0.3.3 (design review): one Needs you list, so the chip's number is
		// Home's and the tray's: its total, resting indexers left out.
		out.Counts.NeedsYou = s.needsYou(ctx, queue, out.Counts.Requests, func(string, int64) string { return "" }).Total
	}
	out.Rss.State = apigen.ShellSummaryRssStateOff
	if sc, err := s.Scheduler.Get(ctx, "rss_sync"); err == nil && sc.Enabled {
		out.Rss.State = apigen.ShellSummaryRssStateIdle
		out.Rss.NextRun = sc.NextRun
	}
	if active, err := s.Jobs.Active(ctx); err == nil {
		for _, j := range active {
			if j.Kind == "rss_sync" && j.Status == jobs.StatusRunning {
				out.Rss.State = apigen.ShellSummaryRssStateRunning
			}
		}
	}
	writeJSON(w, http.StatusOK, out)
}

func toAPIJob(v jobs.View) apigen.Job {
	return apigen.Job{
		Id: v.ID, Kind: v.Kind, Label: v.Label, Status: apigen.JobStatus(v.Status), Progress: float32(v.Progress),
		Message: v.Message, Trigger: apigen.JobTrigger(v.Trigger), Attempts: v.Attempts,
		CreatedAt: v.CreatedAt, StartedAt: v.StartedAt, FinishedAt: v.FinishedAt,
	}
}

// ListJobs implements GET /system/jobs.
func (s *Server) ListJobs(w http.ResponseWriter, r *http.Request, params apigen.ListJobsParams) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	limit := int64(50)
	if params.Limit != nil {
		limit = int64(min(max(*params.Limit, 1), 500))
	}
	status := ""
	if params.Status != nil {
		status = string(*params.Status)
	}
	list, err := s.Jobs.List(r.Context(), status, limit)
	if err != nil {
		s.serverError(w, r, "list jobs", err)
		return
	}
	out := make([]apigen.Job, len(list))
	for i, v := range list {
		out[i] = toAPIJob(v)
	}
	writeJSON(w, http.StatusOK, out)
}

// GetJob implements GET /system/jobs/{id}.
func (s *Server) GetJob(w http.ResponseWriter, r *http.Request, id int64) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	v, err := s.Jobs.Get(r.Context(), id)
	if err != nil {
		problem(w, http.StatusNotFound, "Job not found", "There is no job with that number.", "It may have been cleaned up after 30 days.")
		return
	}
	writeJSON(w, http.StatusOK, toAPIJob(v))
}

// CancelJob implements POST /system/jobs/{id}/cancel.
func (s *Server) CancelJob(w http.ResponseWriter, r *http.Request, id int64) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	if err := s.Jobs.Cancel(r.Context(), id); err != nil {
		if errors.Is(err, jobs.ErrNotCancellable) {
			problem(w, http.StatusConflict, "Already finished", "That job has already finished, so there is nothing to cancel.", "")
			return
		}
		s.serverError(w, r, "cancel the job", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func toAPISchedule(v scheduler.View) apigen.Schedule {
	return apigen.Schedule{
		Kind: v.Kind, Label: v.Label, Help: v.Help, IntervalS: v.IntervalS, OptionsS: v.OptionsS,
		AtMinute: v.AtMinute, Enabled: v.Enabled, Manual: v.Manual, LastRun: v.LastRun, NextRun: v.NextRun,
		LastJobId: v.LastJobID, LastStatus: v.LastStatus, LastMessage: v.LastMessage, LastFinishedAt: v.LastFinishedAt,
	}
}

// ListSchedules implements GET /system/schedules.
func (s *Server) ListSchedules(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	list, err := s.Scheduler.List(r.Context())
	if err != nil {
		s.serverError(w, r, "list schedules", err)
		return
	}
	out := make([]apigen.Schedule, len(list))
	for i, v := range list {
		out[i] = toAPISchedule(v)
	}
	writeJSON(w, http.StatusOK, out)
}

// UpdateSchedule implements PATCH /system/schedules/{kind}.
func (s *Server) UpdateSchedule(w http.ResponseWriter, r *http.Request, kind string) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	var in apigen.ScheduleUpdate
	if !decode(w, r, &in) {
		return
	}
	v, err := s.Scheduler.Update(r.Context(), kind, time.Duration(in.IntervalS)*time.Second, in.Enabled)
	switch {
	case errors.Is(err, scheduler.ErrUnknown):
		problem(w, http.StatusNotFound, "No such schedule", "There is no editable schedule called "+kind+".", "")
		return
	case errors.Is(err, scheduler.ErrInterval):
		fieldsProblem(w, []apigen.FieldError{{Field: "intervalS", Message: "Pick one of the intervals the stepper offers."}})
		return
	case err != nil:
		s.serverError(w, r, "update the schedule", err)
		return
	}
	s.log.Info("schedule changed", "kind", kind, "interval_s", in.IntervalS, "enabled", in.Enabled)
	writeJSON(w, http.StatusOK, toAPISchedule(v))
}

// RunSchedule implements POST /system/schedules/{kind}/run.
func (s *Server) RunSchedule(w http.ResponseWriter, r *http.Request, kind string) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	v, err := s.Scheduler.RunNow(r.Context(), kind)
	if errors.Is(err, scheduler.ErrUnknown) {
		problem(w, http.StatusNotFound, "No such schedule", "There is no schedule called "+kind+".", "")
		return
	}
	if err != nil {
		s.serverError(w, r, "queue the job", err)
		return
	}
	writeJSON(w, http.StatusAccepted, toAPIJob(v))
}
