package db_test

import (
	"context"
	"io"
	"log/slog"
	"slices"
	"testing"

	"github.com/stayarrwhile/stayarrwhile/internal/db"
	"github.com/stayarrwhile/stayarrwhile/internal/users"
)

// TestPageAccessMigration (00013, field notes F7): on an install from
// before v0.2.1, members and kids accounts get the role's defaults, as the
// owner chose on 25 Nov 2026. Their stored columns stay ” (the role's
// defaults), and the owner and admins still see every page. Since v0.3.0
// (F25) those defaults are Discover, Requests and Home, landing on Home.
func TestPageAccessMigration(t *testing.T) {
	ctx := context.Background()
	d, err := db.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	if err := d.Migrate(ctx, log); err != nil {
		t.Fatal(err)
	}
	// Stand in for a v0.2.0 database: undo 00013, add the household, migrate.
	if err := d.RollbackLast(ctx); err != nil {
		t.Fatal(err)
	}
	for _, u := range []struct{ name, role string }{{"h", "owner"}, {"sam", "member"}, {"theo", "kids"}, {"ada", "admin"}} {
		if _, err := d.SQL.ExecContext(ctx, `INSERT INTO users (username, display_name, role, created_at, updated_at) VALUES (?, ?, ?, 1, 1)`,
			u.name, u.name, u.role); err != nil {
			t.Fatal(err)
		}
	}
	if err := d.Migrate(ctx, log); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name    string
		pages   []string
		landing string
	}{
		{"sam", []string{"discover", "requests", "overview"}, "overview"},
		{"theo", []string{"discover", "requests", "overview"}, "overview"},
		{"h", users.AllPages, "overview"},
		{"ada", users.AllPages, "overview"},
	} {
		u, err := d.Q.GetUserByUsername(ctx, c.name)
		if err != nil {
			t.Fatal(err)
		}
		if u.PagesJson != "" || u.LandingPage != "" {
			t.Errorf("%s: stored pages %q landing %q, want the role's defaults ('')", c.name, u.PagesJson, u.LandingPage)
		}
		pages, landing := users.AccessOf(u)
		if !slices.Equal(pages, c.pages) || landing != c.landing {
			t.Errorf("%s: pages %v landing %q, want %v and %q", c.name, pages, landing, c.pages, c.landing)
		}
	}
}

// TestHomeLandingMigration (00015, field notes F25 decision 4): the one-time
// switch at the v0.3.0 upgrade. Every member and kids account ends up with
// Home among its pages and lands on it, keeping every page it had; an
// account with no pages at all is left alone; the owner and admins are
// untouched. Run again (a restart, a later upgrade) it changes nothing, so
// a landing page the owner sets afterwards in People sticks.
func TestHomeLandingMigration(t *testing.T) {
	ctx := context.Background()
	d, err := db.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	if err := d.Migrate(ctx, log); err != nil {
		t.Fatal(err)
	}
	// Stand in for a v0.2.6 database: undo 00015 (and the migrations added
	// since: 00016 in v0.3.2), add the household, migrate.
	for {
		v, err := d.SchemaVersion(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if v < 15 {
			break
		}
		if err := d.RollbackLast(ctx); err != nil {
			t.Fatal(err)
		}
	}
	for _, u := range []struct{ name, role, pages, landing string }{
		{"h", "owner", "", ""},
		{"ada", "admin", "", ""},
		{"sam", "member", "", ""}, // the v0.2.1 defaults: Discover and Requests, landing on Discover
		{"mia", "member", `["discover","requests","films","series"]`, "discover"},
		{"ruth", "member", `["discover","requests","overview","forecast"]`, "forecast"},
		{"theo", "kids", `["discover","requests","films"]`, "films"},
		{"none", "member", `[]`, ""},
	} {
		if _, err := d.SQL.ExecContext(ctx, `INSERT INTO users (username, display_name, role, pages_json, landing_page, created_at, updated_at) VALUES (?, ?, ?, ?, ?, 1, 1)`,
			u.name, u.name, u.role, u.pages, u.landing); err != nil {
			t.Fatal(err)
		}
	}
	if err := d.Migrate(ctx, log); err != nil {
		t.Fatal(err)
	}
	check := func(when string, want map[string]struct {
		pages   []string
		landing string
	}) {
		t.Helper()
		for name, c := range want {
			u, err := d.Q.GetUserByUsername(ctx, name)
			if err != nil {
				t.Fatal(err)
			}
			pages, landing := users.AccessOf(u)
			if !slices.Equal(pages, c.pages) || landing != c.landing {
				t.Errorf("%s, %s: pages %v landing %q, want %v and %q", when, name, pages, landing, c.pages, c.landing)
			}
		}
	}
	type acc = struct {
		pages   []string
		landing string
	}
	after := map[string]acc{
		"h":    {users.AllPages, "overview"},
		"ada":  {users.AllPages, "overview"},
		"sam":  {[]string{"discover", "requests", "overview"}, "overview"},
		"mia":  {[]string{"discover", "requests", "overview", "films", "series"}, "overview"},
		"ruth": {[]string{"discover", "requests", "overview", "forecast"}, "overview"},
		"theo": {[]string{"discover", "requests", "overview", "films"}, "overview"},
		"none": {[]string{}, ""},
	}
	check("after the upgrade", after)

	// The owner then sets Mia's landing page back to Discover in People.
	if _, err := d.SQL.ExecContext(ctx, `UPDATE users SET landing_page = 'discover' WHERE username = 'mia'`); err != nil {
		t.Fatal(err)
	}
	// A restart: migrating again runs nothing, and Mia's choice stays.
	if err := d.Migrate(ctx, log); err != nil {
		t.Fatal(err)
	}
	after["mia"] = acc{after["mia"].pages, "discover"}
	check("after a restart", after)
}
