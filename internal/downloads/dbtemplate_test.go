package downloads

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/stayarrwhile/stayarrwhile/internal/db"
)

// The database every test world starts from (statusWorld): migrated once
// for the package, and copied for each world. Migrating a new SQLite
// database from nothing took seconds a world under the race detector, and
// the package's race run (twice over) passed its 20 minutes as worlds were
// added.
var dbTemplate struct {
	once      sync.Once
	dir, path string
	err       error
}

func TestMain(m *testing.M) {
	code := m.Run()
	if dbTemplate.dir != "" {
		_ = os.RemoveAll(dbTemplate.dir)
	}
	os.Exit(code)
}

// migratedDB is a migrated database of its own at dir/stayarrwhile.db, a
// copy of the package's template.
func migratedDB(t *testing.T, dir string) string {
	t.Helper()
	dbTemplate.once.Do(func() {
		dbTemplate.dir, dbTemplate.err = os.MkdirTemp("", "downloads-db-")
		if dbTemplate.err != nil {
			return
		}
		dbTemplate.path = filepath.Join(dbTemplate.dir, "stayarrwhile.db")
		ctx := context.Background()
		d, err := db.Open(ctx, dbTemplate.path)
		if err != nil {
			dbTemplate.err = err
			return
		}
		err = d.Migrate(ctx, slog.New(slog.NewTextHandler(io.Discard, nil)))
		if err == nil {
			// Everything into the database file itself, so the file alone
			// is the whole database.
			_, err = d.SQL.ExecContext(ctx, "PRAGMA wal_checkpoint(TRUNCATE)")
		}
		dbTemplate.err = errors.Join(err, d.Close())
	})
	if dbTemplate.err != nil {
		t.Fatal(dbTemplate.err)
	}
	p := filepath.Join(dir, "stayarrwhile.db")
	for _, suffix := range []string{"", "-wal"} {
		b, err := os.ReadFile(dbTemplate.path + suffix)
		if errors.Is(err, os.ErrNotExist) && suffix != "" {
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p+suffix, b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return p
}
