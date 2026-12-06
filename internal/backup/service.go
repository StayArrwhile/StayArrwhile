package backup

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/stayarrwhile/stayarrwhile/internal/clock"
	"github.com/stayarrwhile/stayarrwhile/internal/db"
	"github.com/stayarrwhile/stayarrwhile/internal/fsx"
	"github.com/stayarrwhile/stayarrwhile/internal/jobs"
)

// Retention for the kinds the owner doesn't control directly.
const (
	DefaultKeep   = 14 // scheduled and manual backups, each
	KeepAutomatic = 5  // pre-update, safety and uploaded backups, each
	MaxKeep       = 90
)

// Info is one backup file as the System screen lists it.
type Info struct {
	Name string `json:"name"`
	Size int64  `json:"size"`
	Manifest
}

// Service takes, lists, prunes and restores backups.
type Service struct {
	DB      *db.DB
	Clock   clock.Clock
	Log     *slog.Logger
	Dir     string // /config/backups
	Paths   Paths
	Version string
	Commit  string
	// Keep returns how many scheduled (and, separately, manual) backups to
	// keep; nil means DefaultKeep.
	Keep func(ctx context.Context) int
	// Redact returns ••••last4 for each secret ref (nil: "••••").
	Redact func(ctx context.Context, refs []string) map[string]string
	// Restart asks the process to restart (a staged restore applies then).
	Restart func()
	// Offsite says where scheduled backups are copied (F21); nil = nowhere.
	Offsite func(ctx context.Context) OffsiteConfig

	mu sync.Mutex // one backup or restore at a time
}

// ErrBusy means another backup or restore is running.
var ErrBusy = errors.New("another backup or restore is running; try again in a minute")

// ErrNotFound means there is no backup with that name.
var ErrNotFound = errors.New("there is no backup with that name")

var nameRE = regexp.MustCompile(`^stayarrwhile-\d{8}-\d{6}-(scheduled|manual|pre-update|safety|uploaded)(-\d+)?\.zip$`)

// ValidName reports whether name is a backup file name this service makes
// (so a request can never point outside the backup folder).
func ValidName(name string) bool { return nameRE.MatchString(name) }

// Register adds the backup job.
func (s *Service) Register(q *jobs.Queue) {
	q.Register(jobs.Kind{Name: "backup", Label: "Backup", Pool: "system", Handler: s.job})
}

func (s *Service) job(ctx context.Context, r *jobs.Run) error {
	kind := KindManual
	if r.Job.Trigger == jobs.TriggerSchedule {
		kind = KindScheduled
	}
	r.Progress(ctx, 0.1, "Writing a consistent copy of the database")
	info, removed, err := s.Take(ctx, kind, "")
	if err != nil {
		return err
	}
	msg := fmt.Sprintf("%s · %s · %d rows", formatBytes(info.Size), info.Name, info.Rows())
	if removed > 0 {
		msg += fmt.Sprintf(" · %d old removed", removed)
	}
	// F21: scheduled and manual ("Back up now") backups are copied
	// off-site. A failed copy doesn't fail the backup; Health says so.
	if kind == KindScheduled || kind == KindManual {
		r.Progress(ctx, 0.8, "Copying the backup off-site")
		if res, err := s.CopyOffsite(ctx, info.Name); err != nil {
			msg += " · ▲ the off-site copy failed: " + err.Error()
		} else if res.OK {
			msg += " · copied off-site"
		}
	}
	r.Progress(ctx, 1, msg)
	return nil
}

func (s *Service) keep(ctx context.Context, kind string) int {
	switch kind {
	case KindScheduled, KindManual:
		if s.Keep != nil {
			if n := s.Keep(ctx); n > 0 {
				return min(n, MaxKeep)
			}
		}
		return DefaultKeep
	}
	return KeepAutomatic
}

// Take writes a backup of kind now and prunes old ones of that kind. It
// returns the new backup and how many were removed.
func (s *Service) Take(ctx context.Context, kind, note string) (Info, int, error) {
	if !s.mu.TryLock() {
		return Info{}, 0, ErrBusy
	}
	defer s.mu.Unlock()
	return s.take(ctx, kind, note)
}

func (s *Service) take(ctx context.Context, kind, note string) (Info, int, error) {
	now := s.Clock.Now()
	name := s.freeName(FileName(now, kind))
	m, name, err := Create(ctx, s.DB.SQL, CreateOptions{
		Dir: s.Dir, Name: name, KeyPath: s.Paths.Key, ConfigFile: s.Paths.ConfigFile, Kind: kind, Note: note,
		Version: s.Version, Commit: s.Commit, Now: now, Redact: s.Redact,
	})
	if err != nil {
		s.Log.Error("backup failed", "kind", kind, "err", err)
		return Info{}, 0, err
	}
	st, err := os.Stat(filepath.Join(s.Dir, name))
	if err != nil {
		return Info{}, 0, fmt.Errorf("check the backup: %w", err)
	}
	removed, err := s.prune(ctx, kind)
	if err != nil {
		s.Log.Warn("prune old backups", "err", err)
	}
	s.Log.Info("backup written", "kind", kind, "name", name, "bytes", st.Size(), "rows", m.Rows(), "schema", m.Schema, "removed", removed)
	return Info{Name: name, Size: st.Size(), Manifest: m}, removed, nil
}

// freeName adds -2, -3… when two backups of a kind land in one second,
// always above the highest of that second still there: once pruning had
// removed the first, a newer one took its plain name and sorted as the
// oldest (field notes item 139).
func (s *Service) freeName(name string) string {
	base := strings.TrimSuffix(name, ".zip")
	top := 0
	if entries, err := os.ReadDir(s.Dir); err == nil {
		for _, e := range entries {
			if b, n := nameSeq(e.Name()); b == base && ValidName(e.Name()) {
				top = max(top, n)
			}
		}
	}
	for i := top + 1; ; i++ {
		n := name
		if i > 1 {
			n = fmt.Sprintf("%s-%d.zip", base, i)
		}
		if _, err := os.Stat(filepath.Join(s.Dir, n)); errors.Is(err, os.ErrNotExist) {
			return n
		}
	}
}

// olderName orders backup names oldest first: by the time in the name,
// then by the -2, -3… freeName adds to a second one in the same second. A
// string sort put "…-manual-2.zip" before "…-manual.zip" ('-' sorts before
// '.'), so pruning deleted the backup just written and kept the oldest
// (field notes item 139).
func olderName(a, b string) bool {
	ab, an := nameSeq(a)
	bb, bn := nameSeq(b)
	if ab != bb {
		return ab < bb
	}
	return an < bn
}

// nameSeq splits a backup name into its name without "-N.zip" and N (1 for
// the first of its second).
func nameSeq(name string) (string, int) {
	base := strings.TrimSuffix(name, ".zip")
	if m := nameRE.FindStringSubmatch(name); m != nil && m[2] != "" {
		if n, err := strconv.Atoi(m[2][1:]); err == nil {
			return strings.TrimSuffix(base, m[2]), n
		}
	}
	return base, 1
}

func kindOf(name string) string {
	m := nameRE.FindStringSubmatch(name)
	if m == nil {
		return ""
	}
	return m[1]
}

func (s *Service) prune(ctx context.Context, kind string) (int, error) {
	entries, err := os.ReadDir(s.Dir)
	if err != nil {
		return 0, fmt.Errorf("list backups: %w", err)
	}
	var names []string
	for _, e := range entries {
		if !e.IsDir() && kindOf(e.Name()) == kind {
			names = append(names, e.Name())
		}
	}
	sort.Slice(names, func(i, j int) bool { return olderName(names[i], names[j]) })
	keep := s.keep(ctx, kind)
	removed := 0
	for len(names)-removed > keep {
		if err := os.Remove(filepath.Join(s.Dir, names[removed])); err != nil {
			return removed, fmt.Errorf("remove old backup: %w", err)
		}
		removed++
	}
	return removed, nil
}

// List returns every backup, newest first. Files that aren't readable
// backups are skipped (and logged).
func (s *Service) List(_ context.Context) ([]Info, error) {
	entries, err := os.ReadDir(s.Dir)
	if errors.Is(err, os.ErrNotExist) {
		return []Info{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("list backups: %w", err)
	}
	out := []Info{}
	for _, e := range entries {
		if e.IsDir() || !ValidName(e.Name()) {
			continue
		}
		p := filepath.Join(s.Dir, e.Name())
		m, err := ReadManifest(p)
		if err != nil {
			s.Log.Warn("unreadable backup file", "name", e.Name(), "err", err)
			continue
		}
		st, err := e.Info()
		if err != nil {
			continue
		}
		out = append(out, info(e.Name(), st.Size(), m))
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].TakenAt != out[j].TakenAt {
			return out[i].TakenAt > out[j].TakenAt
		}
		return olderName(out[j].Name, out[i].Name)
	})
	return out, nil
}

// info is a list entry: the kind comes from the file name (an uploaded
// backup says what it was taken as in its note), and the per-table
// checksums are left out.
func info(name string, size int64, m Manifest) Info {
	m.TotalRows = m.Rows()
	m.Tables = nil
	if k := kindOf(name); k != "" && k != m.Kind {
		taken := "Uploaded · taken as a " + m.Kind + " backup"
		if m.Note != "" {
			taken += " · " + m.Note
		}
		m.Kind, m.Note = k, taken
	}
	return Info{Name: name, Size: size, Manifest: m}
}

// Path returns the file for name.
func (s *Service) Path(name string) (string, error) {
	if !ValidName(name) {
		return "", ErrNotFound
	}
	p := filepath.Join(s.Dir, name)
	if _, err := os.Stat(p); err != nil {
		return "", ErrNotFound
	}
	return p, nil
}

// Delete removes one backup.
func (s *Service) Delete(name string) error {
	p, err := s.Path(name)
	if err != nil {
		return err
	}
	if err := os.Remove(p); err != nil {
		return fmt.Errorf("delete backup: %w", err)
	}
	s.Log.Info("backup deleted", "name", name)
	return nil
}

// Upload stores an uploaded backup (verifying it first) so it can be
// restored like any other. max caps its size.
func (s *Service) Upload(ctx context.Context, r io.Reader, max int64) (Info, error) {
	if !s.mu.TryLock() {
		return Info{}, ErrBusy
	}
	defer s.mu.Unlock()
	if err := os.MkdirAll(s.Dir, 0o750); err != nil {
		return Info{}, fmt.Errorf("create backup folder: %w", err)
	}
	tmp, err := os.CreateTemp(s.Dir, ".upload-*.zip")
	if err != nil {
		return Info{}, fmt.Errorf("save the upload: %w", err)
	}
	tmpName := tmp.Name()
	defer func() { _ = os.Remove(tmpName) }()
	n, err := io.Copy(tmp, io.LimitReader(r, max+1))
	_ = tmp.Close()
	if err != nil {
		return Info{}, fmt.Errorf("save the upload: %w", err)
	}
	if n > max {
		return Info{}, fmt.Errorf("that file is larger than %s, the most a backup upload can be", formatBytes(max))
	}
	latest, err := db.LatestMigration()
	if err != nil {
		return Info{}, err
	}
	work := filepath.Join(s.Dir, ".verify-"+randHex(6))
	defer func() { _ = os.RemoveAll(work) }()
	u, err := Verify(ctx, tmpName, work, latest)
	if err != nil {
		return Info{}, err
	}
	name := s.freeName(FileName(s.Clock.Now(), KindUploaded))
	if err := fsx.RenameNoReplace(tmpName, filepath.Join(s.Dir, name)); err != nil {
		return Info{}, fmt.Errorf("save the upload: %w", err)
	}
	removed, _ := s.prune(ctx, KindUploaded)
	s.Log.Info("backup uploaded", "name", name, "bytes", n, "taken_at", u.Manifest.TakenAt, "version", u.Manifest.Version, "removed", removed)
	return info(name, n, u.Manifest), nil
}

// RestoreResult says what a restore did before the restart.
type RestoreResult struct {
	Restoring Info `json:"restoring"`
	Safety    Info `json:"safety"`
}

// Restore checks the named backup, takes a safety backup of the current
// state, stages the backup and asks for a restart; the swap happens as the
// app starts again.
func (s *Service) Restore(ctx context.Context, name string) (RestoreResult, error) {
	p, err := s.Path(name)
	if err != nil {
		return RestoreResult{}, err
	}
	if !s.mu.TryLock() {
		return RestoreResult{}, ErrBusy
	}
	defer s.mu.Unlock()
	latest, err := db.LatestMigration()
	if err != nil {
		return RestoreResult{}, err
	}
	work := filepath.Join(s.Paths.ConfigDir, ".restore-"+randHex(6))
	u, err := Verify(ctx, p, work, latest)
	if err != nil {
		_ = os.RemoveAll(work)
		return RestoreResult{}, err
	}
	st, _ := os.Stat(p)
	res := RestoreResult{Restoring: info(name, st.Size(), u.Manifest)}
	safety, _, err := s.take(ctx, KindSafety, "Before restoring "+name)
	if err != nil {
		_ = os.RemoveAll(work)
		return RestoreResult{}, fmt.Errorf("the safety backup failed, so nothing was restored: %w", err)
	}
	safety.Tables = nil
	res.Safety = safety
	if err := Stage(u, s.Paths); err != nil {
		_ = os.RemoveAll(work)
		return RestoreResult{}, err
	}
	s.Log.Warn("restore staged; restarting to apply it", "backup", name, "safety_backup", safety.Name)
	if s.Restart != nil {
		s.Restart()
	}
	return res, nil
}

// VersionKey is the settings row that records which version last ran.
const VersionKey = "app_version"

// PreUpdate takes a pre-update backup when the database was last used by
// another version. Call it after opening the database and before running
// migrations, so the backup holds the old schema. It returns the backup's
// name, or "" when none was needed.
func (s *Service) PreUpdate(ctx context.Context) (string, error) {
	schema, err := s.DB.SchemaVersion(ctx)
	if err != nil || schema == 0 {
		return "", err // a new database has nothing to protect
	}
	prev, err := RecordedVersion(ctx, s.DB.SQL)
	if err != nil {
		return "", err
	}
	if prev == s.Version {
		return "", nil
	}
	note := "Before " + s.Version
	if prev != "" {
		note += " (was " + prev + ")"
	} else {
		note += " (the previous version wasn't recorded)"
	}
	info, _, err := s.Take(ctx, KindPreUpdate, note)
	if err != nil {
		return "", fmt.Errorf("pre-update backup: %w", err)
	}
	return info.Name, nil
}

// RecordedVersion reads the version that last ran against this database.
func RecordedVersion(ctx context.Context, d *sql.DB) (string, error) {
	var v sql.NullString
	err := d.QueryRowContext(ctx, "SELECT json_extract(value_json, '$.version') FROM settings WHERE key = ?", VersionKey).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil && strings.Contains(err.Error(), "no such table") {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("read the recorded version: %w", err)
	}
	return v.String, nil
}

// RecordVersion stores the running version (after migrations succeed).
func RecordVersion(ctx context.Context, d *sql.DB, version string, nowMs int64) error {
	_, err := d.ExecContext(ctx, `INSERT INTO settings (key, value_json, updated_at) VALUES (?, json_object('version', ?), ?)
		ON CONFLICT(key) DO UPDATE SET value_json = excluded.value_json, updated_at = excluded.updated_at
		WHERE settings.value_json != excluded.value_json`, VersionKey, version, nowMs)
	if err != nil {
		return fmt.Errorf("record the version: %w", err)
	}
	return nil
}

func formatBytes(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for m := n / unit; m >= unit; m /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(n)/float64(div), "KMGTPE"[exp])
}
