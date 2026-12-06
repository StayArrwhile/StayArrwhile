// Package backup writes and restores StayArrwhile backups (phase 9).
//
// A backup is one zip file in /config/backups holding:
//   - stayarrwhile.db: a consistent copy of the database (VACUUM INTO),
//   - secret.key: the key that opens the database's encrypted secrets, so a
//     backup restored onto a wiped or new install still works,
//   - config.yaml, when there is one,
//   - settings.json: the settings documents and the list of stored secrets,
//     redacted (••••last4), for a person to read,
//   - manifest.json: who took it and when, the version and schema, and a row
//     count and checksum for every table.
//
// Restoring verifies all of that, takes a safety backup of the current state,
// stages the files and restarts; the swap happens at startup, before the
// database is opened (ApplyPending).
package backup

import (
	"archive/zip"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/fsx"
)

// Backup kinds.
const (
	KindScheduled = "scheduled"
	KindManual    = "manual"
	KindPreUpdate = "pre-update"
	KindSafety    = "safety"   // taken automatically before a restore
	KindUploaded  = "uploaded" // a file the owner uploaded to restore from
)

// Kinds lists every kind, in the order the System screen explains them.
var Kinds = []string{KindScheduled, KindManual, KindPreUpdate, KindSafety, KindUploaded}

// App names StayArrwhile backups in their manifest.
const App = "StayArrwhile"

// Format is the archive layout version.
const Format = 1

// Entry names inside the zip.
const (
	EntryDB       = "stayarrwhile.db"
	EntryKey      = "secret.key"
	EntryConfig   = "config.yaml"
	EntrySettings = "settings.json"
	EntryManifest = "manifest.json"
)

// Manifest describes a backup.
type Manifest struct {
	App            string   `json:"app"`
	Format         int      `json:"format"`
	Kind           string   `json:"kind"`
	Note           string   `json:"note,omitempty"`
	TakenAt        int64    `json:"takenAt"` // unix ms
	Version        string   `json:"version"`
	Commit         string   `json:"commit,omitempty"`
	Schema         int64    `json:"schema"`
	KeyFingerprint string   `json:"keyFingerprint,omitempty"`
	DBBytes        int64    `json:"dbBytes"`
	DBSHA256       string   `json:"dbSha256"`
	Contents       []string `json:"contents"`
	TotalRows      int64    `json:"totalRows"`
	Tables         []Table  `json:"tables"`
}

// Rows is the total row count over every table.
func (m Manifest) Rows() int64 {
	if len(m.Tables) == 0 {
		return m.TotalRows
	}
	var n int64
	for _, t := range m.Tables {
		n += t.Rows
	}
	return n
}

// TableRows is one table's row count (0 if absent).
func (m Manifest) TableRows(name string) int64 {
	for _, t := range m.Tables {
		if t.Name == name {
			return t.Rows
		}
	}
	return 0
}

// SettingsExport is settings.json: readable, with every secret redacted.
type SettingsExport struct {
	Settings map[string]json.RawMessage `json:"settings"`
	Secrets  map[string]string          `json:"secrets"` // ref → ••••last4
}

// CreateOptions describe one backup.
type CreateOptions struct {
	Dir        string // where the zip goes
	Name       string // file name; empty = generated from the time and kind
	KeyPath    string // secret.key ("" = leave out)
	ConfigFile string // config.yaml ("" or missing = leave out)
	Kind       string
	Note       string
	Version    string
	Commit     string
	Now        time.Time
	// Redact turns each stored secret ref into its redacted form; nil
	// writes "••••" for every one.
	Redact func(ctx context.Context, refs []string) map[string]string
}

// FileName is the name a backup of kind taken at t gets.
func FileName(t time.Time, kind string) string {
	return "stayarrwhile-" + t.UTC().Format("20060102-150405") + "-" + kind + ".zip"
}

// KeyFingerprint identifies a secret key without revealing it.
func KeyFingerprint(key []byte) string {
	if len(key) == 0 {
		return ""
	}
	s := sha256.Sum256(append([]byte("stayarrwhile-key-fingerprint:"), key...))
	return hex.EncodeToString(s[:8])
}

// Create writes a backup of src into opts.Dir and returns its manifest and
// file name. src must be the live database; it keeps serving meanwhile.
func Create(ctx context.Context, src *sql.DB, opts CreateOptions) (Manifest, string, error) {
	if err := os.MkdirAll(opts.Dir, 0o750); err != nil {
		return Manifest{}, "", fmt.Errorf("create backup folder %s: %w", opts.Dir, err)
	}
	name := opts.Name
	if name == "" {
		name = FileName(opts.Now, opts.Kind)
	}
	tmp, err := os.MkdirTemp(opts.Dir, ".tmp-")
	if err != nil {
		return Manifest{}, "", fmt.Errorf("create backup work folder: %w", err)
	}
	defer func() { _ = os.RemoveAll(tmp) }()

	snap := filepath.Join(tmp, EntryDB)
	// VACUUM INTO writes a consistent, compacted copy while the app runs.
	if _, err := src.ExecContext(ctx, "VACUUM INTO ?", snap); err != nil {
		return Manifest{}, "", fmt.Errorf("copy the database: %w", err)
	}
	m := Manifest{App: App, Format: Format, Kind: opts.Kind, Note: opts.Note, TakenAt: opts.Now.UnixMilli(),
		Version: opts.Version, Commit: opts.Commit, Contents: []string{"Database"}}
	export, err := finishSnapshot(ctx, snap, opts, &m)
	if err != nil {
		return Manifest{}, "", err
	}

	var key, cfg []byte
	if opts.KeyPath != "" {
		if key, err = os.ReadFile(opts.KeyPath); err != nil { //nolint:gosec // the configured key path
			return Manifest{}, "", fmt.Errorf("read the secret key: %w", err)
		}
		m.KeyFingerprint = KeyFingerprint(key)
		m.Contents = append(m.Contents, "Secrets key")
	}
	if opts.ConfigFile != "" {
		if b, err := os.ReadFile(opts.ConfigFile); err == nil { //nolint:gosec // the configured config file
			cfg = b
			m.Contents = append(m.Contents, "Config file")
		}
	}
	m.Contents = append(m.Contents, "Settings")

	final := filepath.Join(opts.Dir, name)
	part := final + ".partial"
	if err := writeZip(part, snap, key, cfg, export, m); err != nil {
		_ = os.Remove(part)
		return Manifest{}, "", err
	}
	if err := fsx.RenameNoReplace(part, final); err != nil { // never over a backup already there
		_ = os.Remove(part)
		return Manifest{}, "", fmt.Errorf("finish the backup file: %w", err)
	}
	return m, name, nil
}

// finishSnapshot tidies the copy (the backup job itself is recorded as
// done, so a restore doesn't run it again), then fills in the schema,
// checksums and settings export.
func finishSnapshot(ctx context.Context, path string, opts CreateOptions, m *Manifest) ([]byte, error) {
	conn, err := openFile(ctx, path, false)
	if err != nil {
		return nil, err
	}
	defer func() { _ = conn.Close() }()
	if hasTable(ctx, conn, "jobs") {
		if _, err := conn.ExecContext(ctx, `UPDATE jobs SET status = 'done', progress = 1, message = 'Backup written', finished_at = ?
			WHERE kind = 'backup' AND status = 'running'`, opts.Now.UnixMilli()); err != nil {
			return nil, fmt.Errorf("tidy the copy: %w", err)
		}
	}
	if hasTable(ctx, conn, "goose_db_version") {
		var v sql.NullInt64
		if err := conn.QueryRowContext(ctx, "SELECT max(version_id) FROM goose_db_version WHERE is_applied = 1").Scan(&v); err != nil {
			return nil, fmt.Errorf("read the schema version: %w", err)
		}
		m.Schema = v.Int64
	}
	if m.Tables, err = Checksums(ctx, conn); err != nil {
		return nil, err
	}
	m.TotalRows = m.Rows()
	ex := SettingsExport{Settings: map[string]json.RawMessage{}, Secrets: map[string]string{}}
	if hasTable(ctx, conn, "settings") {
		pairs, err := queryPairs(ctx, conn, "SELECT key, value_json FROM settings ORDER BY key")
		if err != nil {
			return nil, fmt.Errorf("export settings: %w", err)
		}
		for _, kv := range pairs {
			if json.Valid([]byte(kv[1])) {
				ex.Settings[kv[0]] = json.RawMessage(kv[1])
			}
		}
	}
	if hasTable(ctx, conn, "secrets") {
		refs, err := queryStrings(ctx, conn, "SELECT ref FROM secrets ORDER BY ref")
		if err != nil {
			return nil, fmt.Errorf("export secret names: %w", err)
		}
		var red map[string]string
		if opts.Redact != nil {
			red = opts.Redact(ctx, refs)
		}
		for _, r := range refs {
			v := red[r]
			if v == "" {
				v = "••••"
			}
			ex.Secrets[r] = v
		}
	}
	export, err := json.MarshalIndent(ex, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("export settings: %w", err)
	}
	// Close before hashing so every page is in the main file.
	if err := conn.Close(); err != nil {
		return nil, fmt.Errorf("close the copy: %w", err)
	}
	sum, size, err := hashFile(path)
	if err != nil {
		return nil, err
	}
	m.DBSHA256, m.DBBytes = sum, size
	return export, nil
}

func writeZip(path, dbPath string, key, cfg, export []byte, m Manifest) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600) //nolint:gosec // inside the backup folder
	if err != nil {
		return fmt.Errorf("create the backup file: %w", err)
	}
	zw := zip.NewWriter(f)
	add := func(name string, r io.Reader) error {
		w, err := zw.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Deflate, Modified: time.UnixMilli(m.TakenAt).UTC()})
		if err != nil {
			return err
		}
		_, err = io.Copy(w, r)
		return err
	}
	db, err := os.Open(dbPath) //nolint:gosec // our own temp copy
	if err != nil {
		_ = zw.Close()
		_ = f.Close()
		return fmt.Errorf("read the database copy: %w", err)
	}
	err = add(EntryDB, db)
	_ = db.Close()
	if err == nil && key != nil {
		err = add(EntryKey, strings.NewReader(string(key)))
	}
	if err == nil && cfg != nil {
		err = add(EntryConfig, strings.NewReader(string(cfg)))
	}
	if err == nil {
		err = add(EntrySettings, strings.NewReader(string(export)))
	}
	if err == nil {
		var mb []byte
		if mb, err = json.MarshalIndent(m, "", "  "); err == nil {
			err = add(EntryManifest, strings.NewReader(string(mb)))
		}
	}
	if cerr := zw.Close(); err == nil {
		err = cerr
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return fmt.Errorf("write the backup file: %w", err)
	}
	return nil
}

// ErrNotBackup means the file isn't a StayArrwhile backup.
var ErrNotBackup = errors.New("not a StayArrwhile backup")

// ReadManifest reads a backup's manifest without unpacking the database.
func ReadManifest(path string) (Manifest, error) {
	zr, err := zip.OpenReader(path)
	if err != nil {
		return Manifest{}, fmt.Errorf("%w: %w", ErrNotBackup, err)
	}
	defer func() { _ = zr.Close() }()
	return manifestOf(&zr.Reader)
}

func manifestOf(zr *zip.Reader) (Manifest, error) {
	f := findEntry(zr, EntryManifest)
	if f == nil || findEntry(zr, EntryDB) == nil {
		return Manifest{}, fmt.Errorf("%w: it has no manifest or database", ErrNotBackup)
	}
	rc, err := f.Open()
	if err != nil {
		return Manifest{}, fmt.Errorf("%w: %w", ErrNotBackup, err)
	}
	defer func() { _ = rc.Close() }()
	var m Manifest
	if err := json.NewDecoder(io.LimitReader(rc, 8<<20)).Decode(&m); err != nil {
		return Manifest{}, fmt.Errorf("%w: unreadable manifest: %w", ErrNotBackup, err)
	}
	if m.App != App || m.Format < 1 {
		return Manifest{}, fmt.Errorf("%w: it was made by %q", ErrNotBackup, m.App)
	}
	if m.Format > Format {
		return Manifest{}, fmt.Errorf("this backup uses layout %d, newer than this version understands (%d); update StayArrwhile first", m.Format, Format)
	}
	return m, nil
}

func findEntry(zr *zip.Reader, name string) *zip.File {
	for _, f := range zr.File {
		if f.Name == name {
			return f
		}
	}
	return nil
}

// Unpacked is a verified backup, extracted into a folder.
type Unpacked struct {
	Dir      string // holds stayarrwhile.db, and secret.key / config.yaml if present
	Manifest Manifest
	HasKey   bool
	HasCfg   bool
}

// Verify unpacks path into dir and checks it: the database's hash, its
// integrity, its schema against maxSchema, and every table's rows and
// checksum against the manifest. Nothing outside dir is touched.
func Verify(ctx context.Context, path, dir string, maxSchema int64) (Unpacked, error) {
	zr, err := zip.OpenReader(path)
	if err != nil {
		return Unpacked{}, fmt.Errorf("%w: %w", ErrNotBackup, err)
	}
	defer func() { _ = zr.Close() }()
	m, err := manifestOf(&zr.Reader)
	if err != nil {
		return Unpacked{}, err
	}
	if m.Schema > maxSchema {
		return Unpacked{}, fmt.Errorf("this backup is from %s (database version %d), newer than this install (%d); update StayArrwhile first, then restore",
			firstNonEmpty(m.Version, "a newer version"), m.Schema, maxSchema)
	}
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return Unpacked{}, fmt.Errorf("create restore folder: %w", err)
	}
	u := Unpacked{Dir: dir, Manifest: m}
	for _, name := range []string{EntryDB, EntryKey, EntryConfig} {
		f := findEntry(&zr.Reader, name)
		if f == nil {
			continue
		}
		if err := extract(f, filepath.Join(dir, name)); err != nil {
			return Unpacked{}, err
		}
		u.HasKey = u.HasKey || name == EntryKey
		u.HasCfg = u.HasCfg || name == EntryConfig
	}
	dbPath := filepath.Join(dir, EntryDB)
	sum, _, err := hashFile(dbPath)
	if err != nil {
		return Unpacked{}, err
	}
	if sum != m.DBSHA256 {
		return Unpacked{}, errors.New("the database inside this backup doesn't match its manifest: the file is damaged")
	}
	if u.HasKey {
		key, err := os.ReadFile(filepath.Join(dir, EntryKey)) //nolint:gosec // just extracted
		if err != nil {
			return Unpacked{}, fmt.Errorf("read the backup's key: %w", err)
		}
		if len(key) != 32 || (m.KeyFingerprint != "" && KeyFingerprint(key) != m.KeyFingerprint) {
			return Unpacked{}, errors.New("the secrets key inside this backup is damaged")
		}
	}
	conn, err := openFile(ctx, dbPath, true)
	if err != nil {
		return Unpacked{}, err
	}
	defer func() { _ = conn.Close() }()
	var ok string
	if err := conn.QueryRowContext(ctx, "PRAGMA integrity_check").Scan(&ok); err != nil || ok != "ok" {
		return Unpacked{}, fmt.Errorf("the database inside this backup failed SQLite's integrity check (%s)", firstNonEmpty(ok, fmt.Sprint(err)))
	}
	got, err := Checksums(ctx, conn)
	if err != nil {
		return Unpacked{}, err
	}
	if d := Diff(m.Tables, got); len(d) > 0 {
		return Unpacked{}, fmt.Errorf("the database inside this backup doesn't match its manifest (%s)", strings.Join(d, "; "))
	}
	return u, nil
}

func extract(f *zip.File, dst string) error {
	rc, err := f.Open()
	if err != nil {
		return fmt.Errorf("unpack %s: %w", f.Name, err)
	}
	defer func() { _ = rc.Close() }()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600) //nolint:gosec // inside the restore folder
	if err != nil {
		return fmt.Errorf("unpack %s: %w", f.Name, err)
	}
	// A backup's database is at most a few GB; cap it so a crafted zip
	// can't fill the disk.
	if _, err := io.Copy(out, io.LimitReader(rc, 64<<30)); err != nil {
		_ = out.Close()
		return fmt.Errorf("unpack %s: %w", f.Name, err)
	}
	if err := out.Close(); err != nil {
		return fmt.Errorf("unpack %s: %w", f.Name, err)
	}
	return nil
}

func hashFile(path string) (string, int64, error) {
	f, err := os.Open(path) //nolint:gosec // our own files
	if err != nil {
		return "", 0, fmt.Errorf("read %s: %w", filepath.Base(path), err)
	}
	defer func() { _ = f.Close() }()
	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return "", 0, fmt.Errorf("read %s: %w", filepath.Base(path), err)
	}
	return hex.EncodeToString(h.Sum(nil)), n, nil
}

// openFile opens a standalone SQLite file with one connection (read-only
// when ro), outside the app's pool.
func openFile(ctx context.Context, path string, ro bool) (*sql.DB, error) {
	q := url.Values{}
	if ro {
		q.Set("mode", "ro")
	}
	q.Add("_pragma", "busy_timeout(5000)")
	d, err := sql.Open("sqlite", "file:"+filepath.ToSlash(path)+"?"+q.Encode())
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", filepath.Base(path), err)
	}
	d.SetMaxOpenConns(1)
	if err := d.PingContext(ctx); err != nil {
		_ = d.Close()
		return nil, fmt.Errorf("open %s: %w", filepath.Base(path), err)
	}
	return d, nil
}

// queryStrings returns one string column.
func queryStrings(ctx context.Context, q Queryer, query string) ([]string, error) {
	rows, err := q.QueryContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var v string
		if err := rows.Scan(&v); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// queryPairs returns two string columns.
func queryPairs(ctx context.Context, q Queryer, query string) ([][2]string, error) {
	rows, err := q.QueryContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out [][2]string
	for rows.Next() {
		var a, b string
		if err := rows.Scan(&a, &b); err != nil {
			return nil, err
		}
		out = append(out, [2]string{a, b})
	}
	return out, rows.Err()
}

func hasTable(ctx context.Context, d *sql.DB, name string) bool {
	var n int
	_ = d.QueryRowContext(ctx, "SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name = ?", name).Scan(&n)
	return n > 0
}

func firstNonEmpty(xs ...string) string {
	for _, x := range xs {
		if x != "" {
			return x
		}
	}
	return ""
}

func randHex(n int) string { //nolint:unparam // callers all want 6 bytes today; the length stays explicit
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
