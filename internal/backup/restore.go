package backup

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	_ "modernc.org/sqlite" // the "sqlite" driver for standalone files
)

// Paths are the live files a restore replaces.
type Paths struct {
	ConfigDir  string
	DB         string // stayarrwhile.db
	Key        string // secret.key
	ConfigFile string // config.yaml
}

// PendingDir is where a staged restore waits for the next start.
func PendingDir(configDir string) string { return filepath.Join(configDir, "restore-pending") }

const readyFile = "READY"

// Stage puts a verified backup where ApplyPending will find it at the next
// start. The live files are not touched yet.
func Stage(u Unpacked, p Paths) error {
	dir := PendingDir(p.ConfigDir)
	if u.Dir != dir {
		_ = os.RemoveAll(dir)
		if err := os.Rename(u.Dir, dir); err != nil {
			return fmt.Errorf("stage the restore: %w", err)
		}
	}
	mb, err := json.Marshal(u.Manifest)
	if err != nil {
		return fmt.Errorf("stage the restore: %w", err)
	}
	if err := os.WriteFile(filepath.Join(dir, EntryManifest), mb, 0o600); err != nil {
		return fmt.Errorf("stage the restore: %w", err)
	}
	// READY is written last: a half-staged folder is ignored and cleared.
	if err := os.WriteFile(filepath.Join(dir, readyFile), []byte(time.Now().UTC().Format(time.RFC3339)), 0o600); err != nil {
		return fmt.Errorf("stage the restore: %w", err)
	}
	return nil
}

// ApplyPending swaps a staged restore into place. Call it at startup before
// the database is opened. It returns the restored backup's manifest, or nil
// when nothing was staged. If the swap fails half-way the old files are put
// back.
func ApplyPending(ctx context.Context, p Paths, log *slog.Logger) (*Manifest, error) {
	dir := PendingDir(p.ConfigDir)
	if _, err := os.Stat(filepath.Join(dir, readyFile)); err != nil {
		if _, serr := os.Stat(dir); serr == nil {
			log.Warn("an unfinished restore was left behind; ignoring it", "dir", dir)
			_ = os.RemoveAll(dir)
		}
		return nil, nil
	}
	var m Manifest
	mb, err := os.ReadFile(filepath.Join(dir, EntryManifest)) //nolint:gosec // our own staging folder
	if err != nil || json.Unmarshal(mb, &m) != nil {
		return nil, fmt.Errorf("the staged restore in %s is unreadable; remove that folder to start normally", dir)
	}

	aside := filepath.Join(p.ConfigDir, "restore-replaced")
	_ = os.RemoveAll(aside)
	if err := os.MkdirAll(aside, 0o750); err != nil {
		return nil, fmt.Errorf("restore: %w", err)
	}
	type move struct{ from, to string }
	var done []move
	undo := func() {
		for i := len(done) - 1; i >= 0; i-- {
			_ = os.Rename(done[i].to, done[i].from)
		}
	}
	mv := func(from, to string) error {
		if _, err := os.Stat(from); errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err := os.Rename(from, to); err != nil {
			return err
		}
		done = append(done, move{from, to})
		return nil
	}
	// 1. The current files go aside (the safety backup also has them).
	live := []string{p.DB, p.DB + "-wal", p.DB + "-shm", p.Key}
	if p.ConfigFile != "" {
		live = append(live, p.ConfigFile)
	}
	for _, f := range live {
		if err := mv(f, filepath.Join(aside, filepath.Base(f))); err != nil {
			undo()
			return nil, fmt.Errorf("restore: move %s aside: %w", filepath.Base(f), err)
		}
	}
	// 2. The backup's files come in.
	in := []struct{ name, to string }{{EntryDB, p.DB}, {EntryKey, p.Key}}
	if p.ConfigFile != "" {
		in = append(in, struct{ name, to string }{EntryConfig, p.ConfigFile})
	}
	for _, f := range in {
		src := filepath.Join(dir, f.name)
		if _, err := os.Stat(src); errors.Is(err, os.ErrNotExist) {
			if f.name == EntryKey {
				// An old backup without a key: keep this install's key.
				if err := mv(filepath.Join(aside, filepath.Base(p.Key)), p.Key); err != nil {
					undo()
					return nil, fmt.Errorf("restore: keep the secret key: %w", err)
				}
			}
			continue
		}
		if err := mv(src, f.to); err != nil {
			undo()
			return nil, fmt.Errorf("restore: put %s in place: %w", f.name, err)
		}
	}
	// 3. The restored database must open and pass a quick check.
	conn, err := openFile(ctx, p.DB, true)
	if err == nil {
		var ok string
		switch qerr := conn.QueryRowContext(ctx, "PRAGMA quick_check").Scan(&ok); {
		case qerr != nil:
			err = fmt.Errorf("quick check: %w", qerr)
		case ok != "ok":
			err = errors.New("quick check: " + ok)
		}
		_ = conn.Close()
	}
	if err != nil {
		undo()
		return nil, fmt.Errorf("restore: the restored database doesn't open (%w); the previous files are back in place", err)
	}
	_ = os.RemoveAll(dir)
	_ = os.RemoveAll(aside)
	log.Info("backup restored", "taken_at", time.UnixMilli(m.TakenAt).UTC(), "kind", m.Kind, "version", m.Version,
		"schema", m.Schema, "rows", m.Rows())
	return &m, nil
}
