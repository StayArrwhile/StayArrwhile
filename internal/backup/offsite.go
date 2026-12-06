package backup

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"

	"github.com/stayarrwhile/stayarrwhile/internal/fsx"
)

// Off-site copies (field notes F21, v0.2.2): after each scheduled or
// manual backup, a copy goes to a second folder the owner picks (a NAS
// share, say), where the newest N of each kind are kept. Only StayArrwhile's own backup files there are
// ever removed, matched by name; nothing else in that folder is touched.
// No file or folder StayArrwhile writes there starts with a dot: the
// owner's NAS hides and refuses those.

// OffsiteConfig is where off-site copies go.
type OffsiteConfig struct {
	On   bool
	Dir  string
	Keep int
}

// OffsiteResult is the last copy's outcome, for Health and System.
type OffsiteResult struct {
	At    int64  `json:"at"`
	OK    bool   `json:"ok"`
	Name  string `json:"name"`
	Dir   string `json:"dir"`
	Error string `json:"error,omitempty"`
}

// offsiteKey is the settings row that keeps the last copy's outcome.
const offsiteKey = "backup_offsite"

// partialRE names an unfinished copy (written, then renamed into place).
var partialRE = regexp.MustCompile(`^stayarrwhile-partial-[0-9a-f]{12}\.part$`)

func (s *Service) offsite(ctx context.Context) OffsiteConfig {
	if s.Offsite == nil {
		return OffsiteConfig{}
	}
	c := s.Offsite(ctx)
	if c.Keep < 1 {
		c.Keep = DefaultKeep
	}
	return c
}

// CopyOffsite copies the named backup to the off-site folder and keeps the
// newest copies there. With the copy off it does nothing (and returns an
// empty result). A failure leaves the backup itself alone and is recorded
// for Health.
func (s *Service) CopyOffsite(ctx context.Context, name string) (OffsiteResult, error) {
	c := s.offsite(ctx)
	if !c.On || c.Dir == "" {
		return OffsiteResult{}, nil
	}
	res := OffsiteResult{At: s.Clock.Now().UnixMilli(), Name: name, Dir: c.Dir}
	err := s.copyOffsite(c, name)
	if err == nil {
		res.OK = true
		if n, perr := s.pruneOffsite(c); perr != nil {
			s.Log.Warn("prune off-site backups", "dir", c.Dir, "err", perr)
		} else if n > 0 {
			s.Log.Info("old off-site backups removed", "dir", c.Dir, "removed", n)
		}
		s.Log.Info("backup copied off-site", "name", name, "dir", c.Dir)
	} else {
		res.Error = err.Error()
		s.Log.Warn("off-site backup copy failed", "name", name, "dir", c.Dir, "err", err)
	}
	if rerr := s.recordOffsite(ctx, res); rerr != nil {
		s.Log.Warn("record the off-site copy", "err", rerr)
	}
	return res, err
}

func (s *Service) copyOffsite(c OffsiteConfig, name string) error {
	if !ValidName(name) {
		return ErrNotFound
	}
	src, err := os.Open(filepath.Join(s.Dir, name)) //nolint:gosec // a checked backup name in the backup folder
	if err != nil {
		return fmt.Errorf("couldn't read the backup: %w", err)
	}
	defer func() { _ = src.Close() }()
	if err := os.MkdirAll(c.Dir, 0o750); err != nil {
		return fmt.Errorf("couldn't create the off-site folder %s: %w", c.Dir, err)
	}
	tmp := filepath.Join(c.Dir, "stayarrwhile-partial-"+randHex(6)+".part")
	dst, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600) //nolint:gosec // our own name in the chosen folder
	if err != nil {
		return fmt.Errorf("couldn't write to the off-site folder %s: %w", c.Dir, err)
	}
	n, err := io.Copy(dst, src)
	if err == nil {
		err = dst.Sync()
	}
	if cerr := dst.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		if st, serr := src.Stat(); serr == nil && st.Size() != n {
			err = fmt.Errorf("only %d of %d bytes were written", n, st.Size())
		}
	}
	if err == nil {
		err = fsx.RenameNoReplace(tmp, filepath.Join(c.Dir, name)) // never over a copy already there
	}
	if err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("couldn't copy the backup to %s: %w", c.Dir, err)
	}
	return nil
}

// pruneOffsite keeps the newest c.Keep copies of each kind (scheduled,
// manual) and removes
// partial copies a crash left behind. Only names StayArrwhile makes are
// considered; everything else in the folder is left alone.
func (s *Service) pruneOffsite(c OffsiteConfig) (int, error) {
	entries, err := os.ReadDir(c.Dir)
	if err != nil {
		return 0, err
	}
	copies := map[string][]string{}
	removed := 0
	for _, e := range entries {
		if !e.Type().IsRegular() {
			continue
		}
		switch n := e.Name(); {
		case partialRE.MatchString(n):
			if os.Remove(filepath.Join(c.Dir, n)) == nil {
				removed++
			}
		case ValidName(n) && (kindOf(n) == KindScheduled || kindOf(n) == KindManual):
			copies[kindOf(n)] = append(copies[kindOf(n)], n)
		}
	}
	for _, names := range copies {
		sort.Slice(names, func(i, j int) bool { return olderName(names[i], names[j]) })
		for i := 0; len(names)-i > c.Keep; i++ {
			if err := os.Remove(filepath.Join(c.Dir, names[i])); err != nil {
				return removed, err
			}
			removed++
		}
	}
	return removed, nil
}

func (s *Service) recordOffsite(ctx context.Context, r OffsiteResult) error {
	b, err := json.Marshal(r)
	if err != nil {
		return err
	}
	_, err = s.DB.SQL.ExecContext(ctx, `INSERT INTO settings (key, value_json, updated_at) VALUES (?, ?, ?)
		ON CONFLICT(key) DO UPDATE SET value_json = excluded.value_json, updated_at = excluded.updated_at`, offsiteKey, string(b), r.At)
	return err
}

// OffsiteStatus returns the last copy's outcome; false when none was made.
func (s *Service) OffsiteStatus(ctx context.Context) (OffsiteResult, bool) {
	var v string
	err := s.DB.SQL.QueryRowContext(ctx, "SELECT value_json FROM settings WHERE key = ?", offsiteKey).Scan(&v)
	if err != nil {
		if !errors.Is(err, sql.ErrNoRows) {
			s.Log.Warn("read the off-site copy status", "err", err)
		}
		return OffsiteResult{}, false
	}
	var r OffsiteResult
	if json.Unmarshal([]byte(v), &r) != nil {
		return OffsiteResult{}, false
	}
	return r, true
}

// ListOffsite returns StayArrwhile's backups in the off-site folder, newest
// first (empty when the copy is off or the folder doesn't exist yet).
func (s *Service) ListOffsite(ctx context.Context) ([]Info, error) {
	c := s.offsite(ctx)
	out := []Info{}
	if c.Dir == "" {
		return out, nil
	}
	entries, err := os.ReadDir(c.Dir)
	if errors.Is(err, os.ErrNotExist) {
		return out, nil
	}
	if err != nil {
		return nil, fmt.Errorf("list the off-site folder: %w", err)
	}
	for _, e := range entries {
		if !e.Type().IsRegular() || !ValidName(e.Name()) {
			continue
		}
		m, err := ReadManifest(filepath.Join(c.Dir, e.Name()))
		if err != nil {
			s.Log.Warn("unreadable off-site backup", "name", e.Name(), "err", err)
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

// FetchOffsite checks a backup in the off-site folder and brings a copy
// into the backup folder, where it restores like any other (with the
// safety backup first). The off-site file is only read.
func (s *Service) FetchOffsite(ctx context.Context, name string) (Info, error) {
	c := s.offsite(ctx)
	if !ValidName(name) || c.Dir == "" {
		return Info{}, ErrNotFound
	}
	f, err := os.Open(filepath.Join(c.Dir, name)) //nolint:gosec // a checked backup name in the chosen folder
	if err != nil {
		return Info{}, ErrNotFound
	}
	defer func() { _ = f.Close() }()
	got, err := s.Upload(ctx, f, 1<<40)
	if err != nil {
		return Info{}, err
	}
	got.Note = "Brought back from the off-site folder · taken as a " + kindWord(kindOf(name)) + " backup"
	s.Log.Info("off-site backup brought back", "from", name, "as", got.Name)
	return got, nil
}

func kindWord(k string) string {
	if k == "" {
		return "StayArrwhile"
	}
	return k
}

// CheckOffsiteDir makes sure the folder exists (creating it) and can be
// written, with a short-lived file of StayArrwhile's own (no dot names).
func CheckOffsiteDir(dir string) error {
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return fmt.Errorf("couldn't create %s: %w", dir, err)
	}
	p := filepath.Join(dir, "stayarrwhile-partial-"+randHex(6)+".part")
	if err := os.WriteFile(p, []byte("StayArrwhile write check\n"), 0o600); err != nil {
		return fmt.Errorf("couldn't write to %s: %w", dir, err)
	}
	if err := os.Remove(p); err != nil {
		return fmt.Errorf("couldn't remove a file from %s: %w", dir, err)
	}
	return nil
}
