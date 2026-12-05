package fixtures

import (
	"context"
	"io"
	"log/slog"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stayarrwhile/stayarrwhile/internal/auth"
	"github.com/stayarrwhile/stayarrwhile/internal/clock"
	"github.com/stayarrwhile/stayarrwhile/internal/db/dbtest"
	"github.com/stayarrwhile/stayarrwhile/internal/logging"
	"github.com/stayarrwhile/stayarrwhile/internal/secrets"
	"github.com/stayarrwhile/stayarrwhile/internal/settings"
)

func TestSeedIsIdempotent(t *testing.T) {
	ctx := context.Background()
	d := dbtest.Open(t)
	key, _ := secrets.LoadOrCreateKey(filepath.Join(t.TempDir(), "k"))
	st, _ := secrets.New(d, key, logging.NewRedactor(), clock.Real{})
	a, err := auth.New(d, st, clock.Real{}, slog.New(slog.NewTextHandler(io.Discard, nil)), auth.Argon2Params{Memory: 1024, Time: 1, Threads: 1})
	if err != nil {
		t.Fatal(err)
	}
	deps := Deps{DB: d, Auth: a, Settings: settings.New(d, clock.Real{}), Clock: clock.Real{}}

	f, err := Load("../../testdata/fixtures/fixtures.json")
	if err != nil {
		t.Fatal(err)
	}
	rep, err := Seed(ctx, deps, f, "fixture owner password")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(rep, "owner owner") || !strings.Contains(rep, "user theo") {
		t.Fatalf("report = %q", rep)
	}
	users, _ := d.Q.ListUsers(ctx)
	if len(users) != 4 {
		t.Fatalf("users = %d", len(users))
	}
	roots, _ := d.Q.ListRootFolders(ctx)
	if len(roots) != 3 || roots[0].Path != "/media/tv" {
		t.Fatalf("roots = %+v", roots)
	}
	g, _ := deps.Settings.General(ctx)
	if g.Server.PublicURL != "https://stayarr.home.lan" {
		t.Fatalf("general = %+v", g)
	}

	rep, err = Seed(ctx, deps, f, "fixture owner password")
	if err != nil || !strings.Contains(rep, "nothing to do") {
		t.Fatalf("second seed = %q, %v", rep, err)
	}
}
