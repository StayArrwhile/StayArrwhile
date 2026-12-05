package backup

import (
	"archive/zip"
	"bytes"
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/clock"
	"github.com/stayarrwhile/stayarrwhile/internal/db"
)

func quiet() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

// world is a config folder with a migrated database holding a few rows.
type world struct {
	dir   string
	paths Paths
	db    *db.DB
	svc   *Service
}

func newWorld(t *testing.T) *world {
	t.Helper()
	dir := t.TempDir()
	p := Paths{ConfigDir: dir, DB: filepath.Join(dir, "stayarrwhile.db"), Key: filepath.Join(dir, "secret.key"), ConfigFile: filepath.Join(dir, "config.yaml")}
	if err := os.WriteFile(p.Key, bytes.Repeat([]byte{7}, 32), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p.ConfigFile, []byte("port: 6262\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	d, err := db.Open(ctx, p.DB)
	if err != nil {
		t.Fatal(err)
	}
	if err := d.Migrate(ctx, quiet()); err != nil {
		t.Fatal(err)
	}
	for i, k := range []string{"general", "media_management", "system"} {
		if _, err := d.SQL.ExecContext(ctx, "INSERT INTO settings (key, value_json, updated_at) VALUES (?, ?, ?)", k, `{"n":`+string(rune('1'+i))+`}`, 1000+i); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := d.SQL.ExecContext(ctx, "INSERT INTO secrets (ref, ciphertext, created_at, updated_at) VALUES ('tmdb:key', x'0102', 1, 1)"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	w := &world{dir: dir, paths: p, db: d}
	w.svc = &Service{DB: d, Clock: clock.NewFake(time.Date(2026, 11, 20, 3, 0, 0, 0, time.UTC)), Log: quiet(),
		Dir: filepath.Join(dir, "backups"), Paths: p, Version: "v1.0.0", Commit: "abc"}
	return w
}

func TestCreateVerifyRoundTrip(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	before, err := Checksums(ctx, w.db.SQL)
	if err != nil {
		t.Fatal(err)
	}
	info, removed, err := w.svc.Take(ctx, KindManual, "")
	if err != nil || removed != 0 {
		t.Fatalf("take: %v (%d removed)", err, removed)
	}
	if info.Name != "stayarrwhile-20261120-030000-manual.zip" || info.Kind != KindManual || info.Version != "v1.0.0" {
		t.Fatalf("info = %+v", info)
	}
	if d := Diff(before, info.Tables); len(d) > 0 {
		t.Fatalf("the backup differs from the live database: %v", d)
	}
	if info.TableRows("settings") != 3 || info.TableRows("secrets") != 1 {
		t.Fatalf("rows: settings %d, secrets %d", info.TableRows("settings"), info.TableRows("secrets"))
	}
	for _, want := range []string{"Database", "Secrets key", "Config file", "Settings"} {
		if !strings.Contains(strings.Join(info.Contents, ","), want) {
			t.Errorf("contents %v lack %s", info.Contents, want)
		}
	}
	// The settings export is readable and redacts every secret.
	zr, err := zip.OpenReader(filepath.Join(w.svc.Dir, info.Name))
	if err != nil {
		t.Fatal(err)
	}
	f := findEntry(&zr.Reader, EntrySettings)
	rc, _ := f.Open()
	b, _ := io.ReadAll(rc)
	_ = rc.Close()
	_ = zr.Close()
	if !strings.Contains(string(b), `"tmdb:key": "••••"`) || !strings.Contains(string(b), `"media_management"`) {
		t.Fatalf("settings.json = %s", b)
	}
	u, err := Verify(ctx, filepath.Join(w.svc.Dir, info.Name), filepath.Join(t.TempDir(), "x"), 99)
	if err != nil {
		t.Fatal(err)
	}
	if !u.HasKey || !u.HasCfg || u.Manifest.Schema == 0 {
		t.Fatalf("unpacked = %+v", u)
	}
	// A newer schema than this binary knows is refused.
	if _, err := Verify(ctx, filepath.Join(w.svc.Dir, info.Name), filepath.Join(t.TempDir(), "y"), 1); err == nil || !strings.Contains(err.Error(), "newer") {
		t.Fatalf("newer schema: %v", err)
	}
}

// rewrite copies a zip, changing one entry.
func rewrite(t *testing.T, src, dst, entry string, change func([]byte) []byte) {
	t.Helper()
	zr, err := zip.OpenReader(src)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = zr.Close() }()
	out, _ := os.Create(dst)
	zw := zip.NewWriter(out)
	for _, f := range zr.File {
		rc, _ := f.Open()
		b, _ := io.ReadAll(rc)
		_ = rc.Close()
		if f.Name == entry {
			b = change(b)
		}
		wr, _ := zw.Create(f.Name)
		_, _ = wr.Write(b)
	}
	_ = zw.Close()
	_ = out.Close()
}

func TestVerifyRefusesDamage(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	info, _, err := w.svc.Take(ctx, KindManual, "")
	if err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(w.svc.Dir, info.Name)
	for name, c := range map[string]struct {
		entry  string
		change func([]byte) []byte
		want   string
	}{
		"db flipped": {EntryDB, func(b []byte) []byte { b[len(b)/2] ^= 0xff; return b }, "damaged"},
		"key cut":    {EntryKey, func(b []byte) []byte { return b[:10] }, "key"},
		"not ours":   {EntryManifest, func(b []byte) []byte { return bytes.Replace(b, []byte(`"StayArrwhile"`), []byte(`"Radarr"`), 1) }, "not a StayArrwhile backup"},
		"rows faked": {EntryManifest, func(b []byte) []byte { return bytes.Replace(b, []byte(`"rows": 3`), []byte(`"rows": 4`), 1) }, "doesn't match its manifest"},
	} {
		t.Run(name, func(t *testing.T) {
			bad := filepath.Join(t.TempDir(), "bad.zip")
			rewrite(t, src, bad, c.entry, c.change)
			_, err := Verify(ctx, bad, filepath.Join(t.TempDir(), "u"), 99)
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("err = %v, want %q", err, c.want)
			}
		})
	}
	if _, err := Verify(ctx, filepath.Join(w.dir, "config.yaml"), t.TempDir(), 99); err == nil {
		t.Fatal("a non-zip passed")
	}
}

func TestPruneKeepsNPerKind(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	w.svc.Keep = func(context.Context) int { return 2 }
	fc := w.svc.Clock.(*clock.Fake)
	for i := 0; i < 4; i++ {
		if _, _, err := w.svc.Take(ctx, KindScheduled, ""); err != nil {
			t.Fatal(err)
		}
		fc.Advance(24 * time.Hour)
	}
	if _, _, err := w.svc.Take(ctx, KindManual, ""); err != nil {
		t.Fatal(err)
	}
	list, err := w.svc.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, b := range list {
		got = append(got, b.Kind+":"+b.Name[13:21])
	}
	want := "manual:20261124 scheduled:20261123 scheduled:20261122"
	if strings.Join(got, " ") != want {
		t.Fatalf("kept %v, want %s", got, want)
	}
	// Two in the same second get distinct names.
	a, _, _ := w.svc.Take(ctx, KindManual, "")
	b, _, _ := w.svc.Take(ctx, KindManual, "")
	if a.Name == b.Name || !ValidName(b.Name) {
		t.Fatalf("names %s, %s", a.Name, b.Name)
	}
	for _, bad := range []string{"../secret.key", "stayarrwhile-20261120-030000-manual.zip/../x", "x.zip", "stayarrwhile-20261120-030000-evil.zip"} {
		if ValidName(bad) {
			t.Errorf("ValidName(%q) = true", bad)
		}
	}
	if _, err := w.svc.Path("../stayarrwhile.db"); err == nil {
		t.Fatal("path traversal allowed")
	}
}

func TestApplyPendingSwapsAndRollsBack(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	info, _, err := w.svc.Take(ctx, KindManual, "")
	if err != nil {
		t.Fatal(err)
	}
	want := info.Tables
	// The live install moves on: a new row and a new key.
	if _, err := w.db.SQL.ExecContext(ctx, "INSERT INTO settings (key, value_json, updated_at) VALUES ('later', '{}', 9)"); err != nil {
		t.Fatal(err)
	}
	_ = w.db.Close()
	if err := os.WriteFile(w.paths.Key, bytes.Repeat([]byte{9}, 32), 0o600); err != nil {
		t.Fatal(err)
	}

	u, err := Verify(ctx, filepath.Join(w.svc.Dir, info.Name), filepath.Join(w.dir, ".restore-test"), 99)
	if err != nil {
		t.Fatal(err)
	}
	if err := Stage(u, w.paths); err != nil {
		t.Fatal(err)
	}
	m, err := ApplyPending(ctx, w.paths, quiet())
	if err != nil || m == nil {
		t.Fatalf("apply: %v, %v", m, err)
	}
	d, err := db.Open(ctx, w.paths.DB)
	if err != nil {
		t.Fatal(err)
	}
	got, err := Checksums(ctx, d.SQL)
	_ = d.Close()
	if err != nil {
		t.Fatal(err)
	}
	if diff := Diff(want, got); len(diff) > 0 {
		t.Fatalf("restored database differs: %v", diff)
	}
	key, _ := os.ReadFile(w.paths.Key)
	if !bytes.Equal(key, bytes.Repeat([]byte{7}, 32)) {
		t.Fatal("the backup's key wasn't restored")
	}
	if _, err := os.Stat(PendingDir(w.dir)); !os.IsNotExist(err) {
		t.Fatal("the staging folder was left behind")
	}
	if m2, err := ApplyPending(ctx, w.paths, quiet()); m2 != nil || err != nil {
		t.Fatalf("second apply: %v, %v", m2, err)
	}

	// A staged database that doesn't open puts the old files back.
	stage := PendingDir(w.dir)
	if err := os.MkdirAll(stage, 0o750); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(stage, EntryDB), []byte("not a database at all, just text that is long enough"), 0o600)
	_ = os.WriteFile(filepath.Join(stage, EntryManifest), []byte(`{"app":"StayArrwhile","format":1}`), 0o600)
	_ = os.WriteFile(filepath.Join(stage, readyFile), []byte("x"), 0o600)
	if _, err := ApplyPending(ctx, w.paths, quiet()); err == nil || !strings.Contains(err.Error(), "previous files are back") {
		t.Fatalf("corrupt stage: %v", err)
	}
	d, err = db.Open(ctx, w.paths.DB)
	if err != nil {
		t.Fatal(err)
	}
	got2, _ := Checksums(ctx, d.SQL)
	_ = d.Close()
	if diff := Diff(want, got2); len(diff) > 0 {
		t.Fatalf("rollback lost the database: %v", diff)
	}
	if _, err := os.Stat(w.paths.Key); err != nil {
		t.Fatal("rollback lost the key")
	}
}

func TestPreUpdate(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	if name, err := w.svc.PreUpdate(ctx); err != nil || name == "" {
		t.Fatalf("no version recorded yet: %q %v", name, err)
	}
	if err := RecordVersion(ctx, w.db.SQL, "v1.0.0", 5); err != nil {
		t.Fatal(err)
	}
	if name, err := w.svc.PreUpdate(ctx); err != nil || name != "" {
		t.Fatalf("same version: %q %v", name, err)
	}
	var at int64
	_ = w.db.SQL.QueryRowContext(ctx, "SELECT updated_at FROM settings WHERE key = ?", VersionKey).Scan(&at)
	if err := RecordVersion(ctx, w.db.SQL, "v1.0.0", 99); err != nil {
		t.Fatal(err)
	}
	var at2 int64
	_ = w.db.SQL.QueryRowContext(ctx, "SELECT updated_at FROM settings WHERE key = ?", VersionKey).Scan(&at2)
	if at2 != at {
		t.Fatal("recording the same version rewrote the row")
	}
	w.svc.Version = "v1.1.0"
	w.svc.Clock.(*clock.Fake).Advance(time.Minute)
	name, err := w.svc.PreUpdate(ctx)
	if err != nil || !strings.HasSuffix(name, "-pre-update.zip") {
		t.Fatalf("version change: %q %v", name, err)
	}
	m, err := ReadManifest(filepath.Join(w.svc.Dir, name))
	if err != nil || m.Note != "Before v1.1.0 (was v1.0.0)" || m.Kind != KindPreUpdate {
		t.Fatalf("manifest = %+v, %v", m, err)
	}
	// A new, empty database has nothing to back up.
	empty, _ := db.Open(ctx, filepath.Join(t.TempDir(), "new.db"))
	defer func() { _ = empty.Close() }()
	s2 := &Service{DB: empty, Clock: w.svc.Clock, Log: quiet(), Dir: w.svc.Dir, Paths: w.paths, Version: "v2"}
	if name, err := s2.PreUpdate(ctx); err != nil || name != "" {
		t.Fatalf("empty database: %q %v", name, err)
	}
}
