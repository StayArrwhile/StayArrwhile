package api

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	apigen "github.com/stayarrwhile/stayarrwhile/internal/api/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/auth"
	"github.com/stayarrwhile/stayarrwhile/internal/backup"
	"github.com/stayarrwhile/stayarrwhile/internal/jobs"
	"github.com/stayarrwhile/stayarrwhile/internal/settings"
	"github.com/stayarrwhile/stayarrwhile/internal/update"
)

// MaxBackupUpload caps an uploaded backup.
const MaxBackupUpload = 4 << 30

func toAPIBackup(b backup.Info) apigen.Backup {
	out := apigen.Backup{Name: b.Name, Size: b.Size, Kind: apigen.BackupKind(b.Kind), TakenAt: b.TakenAt, Version: b.Version,
		Schema: b.Schema, Contents: b.Contents, Rows: b.Rows()}
	if out.Contents == nil {
		out.Contents = []string{}
	}
	if b.Note != "" {
		out.Note = &b.Note
	}
	return out
}

// requireOwner allows the owner's own session only: the API key acts as an
// admin (item 130, R6-1), and admins can reveal it. During first-run
// setup, while no owner exists yet, it lets anyone through when setupOK:
// whoever reaches setup could create the owner anyway, and restoring a
// backup is how a wiped install comes back.
func (s *Server) requireOwner(w http.ResponseWriter, r *http.Request, setupOK bool) bool {
	if setupOK {
		if need, err := s.Auth.NeedsOwner(r.Context()); err == nil && need {
			return true
		}
	}
	p, ok := requireUser(w, r)
	if !ok {
		return false
	}
	if p.Role != auth.RoleOwner || p.Via == "apikey" {
		problem(w, http.StatusForbidden, "Only the owner can do this",
			"Backups hold every password and key, so only the owner downloads, restores or deletes them.", "Ask the owner.")
		return false
	}
	return true
}

func (s *Server) backupProblem(w http.ResponseWriter, r *http.Request, what string, err error) {
	switch {
	case errors.Is(err, backup.ErrNotFound):
		problem(w, http.StatusNotFound, "Backup not found", "There is no backup with that name in the backup folder.", "Refresh the list.")
	case errors.Is(err, backup.ErrBusy):
		problem(w, http.StatusConflict, "A backup is already running", err.Error()+".", "")
	case errors.Is(err, backup.ErrNotBackup):
		problem(w, http.StatusUnprocessableEntity, "That isn't a StayArrwhile backup", err.Error()+".",
			"Pick a .zip file from the backups folder, or one downloaded from System.")
	case err != nil && (strings.Contains(err.Error(), "doesn't match") || strings.Contains(err.Error(), "damaged") ||
		strings.Contains(err.Error(), "integrity") || strings.Contains(err.Error(), "newer") || strings.Contains(err.Error(), "larger than")):
		problem(w, http.StatusUnprocessableEntity, "This backup can't be restored", firstUpper(err.Error())+".",
			"Nothing was changed. Try another backup.")
	default:
		s.serverError(w, r, what, err)
	}
}

func firstUpper(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

// ListBackups implements GET /system/backups.
func (s *Server) ListBackups(w http.ResponseWriter, r *http.Request) {
	p, ok := requireAdmin(w, r)
	if !ok {
		return
	}
	list, err := s.Backups.List(r.Context())
	if err != nil {
		s.serverError(w, r, "list backups", err)
		return
	}
	st, err := s.Settings.System(r.Context())
	if err != nil {
		s.serverError(w, r, "load settings", err)
		return
	}
	out := apigen.BackupList{Dir: s.Backups.Dir, Keep: st.BackupKeep, KeepAutomatic: backup.KeepAutomatic,
		Items: make([]apigen.Backup, len(list)), CanRestore: p.Role == auth.RoleOwner}
	for i, b := range list {
		out.Items[i] = toAPIBackup(b)
	}
	if sc, err := s.Scheduler.Get(r.Context(), "backup"); err == nil {
		v := toAPISchedule(sc)
		out.Schedule = &v
	}
	out.Offsite = s.offsiteBackups(r, st)
	writeJSON(w, http.StatusOK, out)
}

// CreateBackup implements POST /system/backups ("Back up now").
func (s *Server) CreateBackup(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	v, _, err := s.Jobs.Enqueue(r.Context(), "backup", nil, jobs.EnqueueOptions{Trigger: jobs.TriggerManual, Priority: 10})
	if err != nil {
		s.serverError(w, r, "queue the backup", err)
		return
	}
	writeJSON(w, http.StatusAccepted, toAPIJob(v))
}

// UploadBackup implements POST /system/backups/upload.
func (s *Server) UploadBackup(w http.ResponseWriter, r *http.Request) {
	if !s.requireOwner(w, r, true) {
		return
	}
	if r.ContentLength > MaxBackupUpload {
		problem(w, http.StatusRequestEntityTooLarge, "That file is too large", "A backup upload can be at most 4 GB.", "")
		return
	}
	info, err := s.Backups.Upload(r.Context(), http.MaxBytesReader(w, r.Body, MaxBackupUpload+1), MaxBackupUpload)
	if err != nil {
		s.backupProblem(w, r, "store the uploaded backup", err)
		return
	}
	writeJSON(w, http.StatusCreated, toAPIBackup(info))
}

// DeleteBackup implements DELETE /system/backups/{name}.
func (s *Server) DeleteBackup(w http.ResponseWriter, r *http.Request, name string) {
	if !s.requireOwner(w, r, false) {
		return
	}
	if err := s.Backups.Delete(name); err != nil {
		s.backupProblem(w, r, "delete the backup", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// DownloadBackup implements GET /system/backups/{name}/download.
func (s *Server) DownloadBackup(w http.ResponseWriter, r *http.Request, name string) {
	if !s.requireOwner(w, r, false) {
		return
	}
	p, err := s.Backups.Path(name)
	if err != nil {
		s.backupProblem(w, r, "find the backup", err)
		return
	}
	f, err := os.Open(p) //nolint:gosec // a validated name inside the backup folder
	if err != nil {
		s.backupProblem(w, r, "open the backup", backup.ErrNotFound)
		return
	}
	defer func() { _ = f.Close() }()
	st, _ := f.Stat()
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	w.Header().Set("Cache-Control", "no-store")
	s.log.Info("backup downloaded", "name", name)
	http.ServeContent(w, r, name, st.ModTime(), f)
}

// RestoreBackup implements POST /system/backups/{name}/restore.
func (s *Server) RestoreBackup(w http.ResponseWriter, r *http.Request, name string) {
	if !s.requireOwner(w, r, true) {
		return
	}
	var in apigen.RestoreBackupJSONBody
	if !decode(w, r, &in) {
		return
	}
	if in.Confirm != name {
		problem(w, http.StatusUnprocessableEntity, "Confirm the restore", "Restoring replaces everything with the backup's contents, so it needs the backup's name again.",
			"Confirm in the dialog.")
		return
	}
	res, err := s.Backups.Restore(r.Context(), name)
	if err != nil {
		s.backupProblem(w, r, "restore the backup", err)
		return
	}
	writeJSON(w, http.StatusAccepted, apigen.RestoreResult{Restoring: toAPIBackup(res.Restoring), Safety: toAPIBackup(res.Safety)})
}

func toAPISystemSettings(v settings.System) apigen.SystemSettings {
	mode := apigen.SystemSettingsOffsiteMode(v.OffsiteMode)
	bg := apigen.SystemSettingsBackgroundWork(v.BackgroundWork)
	return apigen.SystemSettings{BackupKeep: v.BackupKeep, UpdateCheck: v.UpdateCheck, UpdateUrl: v.UpdateURL,
		OffsiteMode: &mode, OffsiteDir: &v.OffsiteDir, OffsiteKeep: &v.OffsiteKeep, BackgroundWork: &bg}
}

// GetSystemSettings implements GET /system/settings.
func (s *Server) GetSystemSettings(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	v, err := s.Settings.System(r.Context())
	if err != nil {
		s.serverError(w, r, "load settings", err)
		return
	}
	writeJSON(w, http.StatusOK, toAPISystemSettings(v))
}

// PutSystemSettings implements PUT /system/settings.
func (s *Server) PutSystemSettings(w http.ResponseWriter, r *http.Request) {
	p, ok := requireAdmin(w, r)
	if !ok {
		return
	}
	var in apigen.SystemSettings
	if !decode(w, r, &in) {
		return
	}
	v, err := s.Settings.System(r.Context())
	if err != nil {
		s.serverError(w, r, "load settings", err)
		return
	}
	// How many backups are kept, and where the off-site copies go, are the
	// owner's: a lower count deletes backups, and a copy holds every password
	// and key (item 130, R6-5). Admins send them unchanged.
	if p.Role != auth.RoleOwner || p.Via == "apikey" {
		if in.BackupKeep != v.BackupKeep || (in.OffsiteMode != nil && string(*in.OffsiteMode) != v.OffsiteMode) ||
			(in.OffsiteDir != nil && *in.OffsiteDir != v.OffsiteDir) || (in.OffsiteKeep != nil && *in.OffsiteKeep != v.OffsiteKeep) {
			problem(w, http.StatusForbidden, "Only the owner can do this",
				"Backups hold every password and key, so only the owner changes how many are kept and where copies go.", "Ask the owner.")
			return
		}
	}
	v.BackupKeep, v.UpdateCheck, v.UpdateURL = in.BackupKeep, in.UpdateCheck, in.UpdateUrl
	// Off-site copies (F21): fields left out keep their values.
	if in.OffsiteMode != nil {
		v.OffsiteMode = string(*in.OffsiteMode)
	}
	if in.OffsiteDir != nil {
		v.OffsiteDir = *in.OffsiteDir
	}
	if in.OffsiteKeep != nil {
		v.OffsiteKeep = *in.OffsiteKeep
	}
	if in.BackgroundWork != nil {
		v.BackgroundWork = string(*in.BackgroundWork)
	}
	if v.OffsiteDir != "" && insideDir(v.OffsiteDir, s.Backups.Dir) {
		fieldsProblem(w, []apigen.FieldError{{Field: "offsiteDir", Message: "That is the backup folder itself (" + s.Backups.Dir +
			"). Pick a folder on another disk or share, for example /media/_backups/stayarrwhile."}})
		return
	}
	if err := v.Validate(); err == nil && v.OffsiteMode == settings.OffsiteAutomatic {
		if err := backup.CheckOffsiteDir(v.OffsiteDir); err != nil {
			fieldsProblem(w, []apigen.FieldError{{Field: "offsiteDir", Message: firstUpper(err.Error()) +
				". Check the path is inside a folder StayArrwhile can write to (a mounted share), then save again."}})
			return
		}
	}
	if err := s.Settings.SaveSystem(r.Context(), v); err != nil {
		if !errorFor(w, err, s.zone()) {
			s.serverError(w, r, "save the system settings", err)
		}
		return
	}
	if !v.UpdateCheck && s.Updates != nil {
		s.Updates.Off()
	}
	s.log.Info("system settings saved", "backup_keep", v.BackupKeep, "update_check", v.UpdateCheck, "offsite", v.OffsiteMode, "offsite_dir", v.OffsiteDir)
	v, _ = s.Settings.System(r.Context())
	writeJSON(w, http.StatusOK, toAPISystemSettings(v))
}

// RestartServer implements POST /system/restart.
func (s *Server) RestartServer(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	if s.Restart == nil {
		problem(w, http.StatusConflict, "Can't restart from here", "This copy of StayArrwhile wasn't started in a way that can restart itself.",
			"Restart the container instead.")
		return
	}
	s.log.Warn("restart asked for from System")
	w.WriteHeader(http.StatusAccepted)
	// Let the response go out before the server stops.
	go func() {
		time.Sleep(200 * time.Millisecond)
		s.Restart()
	}()
}

// ListLogs implements GET /system/logs.
func (s *Server) ListLogs(w http.ResponseWriter, r *http.Request, params apigen.ListLogsParams) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	limit := 300
	if params.Limit != nil {
		limit = min(max(*params.Limit, 1), 2000)
	}
	level, q := "", ""
	if params.Level != nil {
		level = string(*params.Level)
		if level == "warn" {
			level = "WARN"
		}
	}
	if params.Q != nil {
		q = *params.Q
	}
	entries, matched, counts := s.Logs.Ring.Query(level, q, limit)
	out := apigen.LogPage{Entries: make([]apigen.LogEntry, len(entries)), Matched: matched, Counts: map[string]int{},
		Capacity: s.Logs.Ring.Cap(), Level: strings.ToLower(s.Logs.Level.Level().String())}
	for k, v := range counts {
		out.Counts[strings.ToLower(k)] = v
	}
	for i, e := range entries {
		le := apigen.LogEntry{Seq: int64(e.Seq), Time: e.Time, Level: e.Level, Message: e.Message} //nolint:gosec // a counter
		if e.Source != "" {
			src := e.Source
			le.Source = &src
		}
		if len(e.Attrs) > 0 {
			attrs := e.Attrs
			le.Attrs = &attrs
		}
		out.Entries[i] = le
	}
	writeJSON(w, http.StatusOK, out)
}

// DownloadLogs implements GET /system/logs/download: the rolling log files,
// oldest first (written through the redactor, so no secrets), or the lines
// in memory when there are no files.
func (s *Server) DownloadLogs(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	name := "stayarrwhile-logs-" + s.Clock.Now().UTC().Format("20060102-150405") + ".log"
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	w.Header().Set("Cache-Control", "no-store")
	files := s.Logs.Files()
	if len(files) == 0 {
		entries, _, _ := s.Logs.Ring.Query("", "", s.Logs.Ring.Cap())
		for i := len(entries) - 1; i >= 0; i-- {
			e := entries[i]
			_, _ = fmt.Fprintf(w, "%s %-5s %s %s\n", e.Time.UTC().Format(time.RFC3339), e.Level, e.Source, e.Message)
		}
		return
	}
	for _, p := range files {
		f, err := os.Open(p) //nolint:gosec // our own log files
		if err != nil {
			continue
		}
		_, _ = io.Copy(w, f)
		_ = f.Close()
	}
}

type updateResult = update.Result

func toAPIUpdate(enabled, hasURL bool, cur string, u updateResult) apigen.UpdateStatus {
	out := apigen.UpdateStatus{Enabled: enabled, HasUrl: hasURL, Current: cur, Newer: u.Newer}
	if u.Latest != "" {
		out.Latest = &u.Latest
	}
	if u.URL != "" {
		out.Url = &u.URL
	}
	if u.Notes != "" {
		out.Notes = &u.Notes
	}
	if u.Published > 0 {
		out.Published = &u.Published
	}
	if u.CheckedAt > 0 {
		out.CheckedAt = &u.CheckedAt
	}
	if u.Problem != "" {
		out.Problem = &u.Problem
	}
	return out
}

// GetUpdateStatus implements GET /system/update.
func (s *Server) GetUpdateStatus(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	st, err := s.Settings.System(r.Context())
	if err != nil {
		s.serverError(w, r, "load settings", err)
		return
	}
	writeJSON(w, http.StatusOK, toAPIUpdate(st.UpdateCheck, st.UpdateURL != "", s.Version, s.Updates.Last()))
}

// CheckForUpdate implements POST /system/update: one GET to the owner's
// releases address, only when the check is on.
func (s *Server) CheckForUpdate(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	st, err := s.Settings.System(r.Context())
	if err != nil {
		s.serverError(w, r, "load settings", err)
		return
	}
	if !st.UpdateCheck || st.UpdateURL == "" {
		problem(w, http.StatusConflict, "The update check is off", "Nothing is checked until you turn it on and give a releases address.",
			"Turn it on under Settings · General · Updates.")
		return
	}
	res := s.Updates.Check(r.Context(), st.UpdateURL)
	writeJSON(w, http.StatusOK, toAPIUpdate(true, true, s.Version, res))
}

// RunHealthChecks implements POST /system/health/run.
func (s *Server) RunHealthChecks(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	writeJSON(w, http.StatusOK, toAPIHealth(s.Health.RunProbes(r.Context())))
}

// offsiteBackups is the System screen's off-site section (F21): the
// setting, the last copy and the copies there.
func (s *Server) offsiteBackups(r *http.Request, st settings.System) *apigen.OffsiteBackups {
	out := &apigen.OffsiteBackups{Mode: apigen.OffsiteBackupsMode(st.OffsiteMode), Dir: st.OffsiteDir, Keep: st.OffsiteKeep,
		Items: []apigen.Backup{}}
	if last, ok := s.Backups.OffsiteStatus(r.Context()); ok {
		out.Last = &apigen.OffsiteCopy{At: last.At, Dir: last.Dir, Name: last.Name, Ok: last.OK}
		if last.Error != "" {
			out.Last.Error = &last.Error
		}
	}
	if st.OffsiteDir == "" {
		return out
	}
	list, err := s.Backups.ListOffsite(r.Context())
	if err != nil {
		msg := firstUpper(err.Error())
		out.Problem = &msg
		return out
	}
	for _, b := range list {
		out.Items = append(out.Items, toAPIBackup(b))
	}
	return out
}

// FetchOffsiteBackup implements POST /system/backups/offsite/{name}/fetch:
// a backup in the off-site folder is checked and copied into the backup
// folder, where it restores like any other (F21).
func (s *Server) FetchOffsiteBackup(w http.ResponseWriter, r *http.Request, name string) {
	if !s.requireOwner(w, r, false) {
		return
	}
	b, err := s.Backups.FetchOffsite(r.Context(), name)
	if err != nil {
		s.backupProblem(w, r, "bring back the off-site backup", err)
		return
	}
	writeJSON(w, http.StatusCreated, toAPIBackup(b))
}

// insideDir reports whether p is dir or a folder inside it.
func insideDir(p, dir string) bool {
	rel, err := filepath.Rel(filepath.Clean(dir), filepath.Clean(p))
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}
