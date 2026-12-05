package main

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/stayarrwhile/stayarrwhile/internal/auth"
	"github.com/stayarrwhile/stayarrwhile/internal/clock"
	"github.com/stayarrwhile/stayarrwhile/internal/db"
)

// TestResetOwner is item 98's way back: a temp config folder only, never
// the owner's box. It prints a new password once, the password works, and
// --password-stdin takes one instead.
func TestResetOwner(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	env := func(k string) string {
		if k == "STAYARR_CONFIG" {
			return dir
		}
		return ""
	}
	var out, errOut bytes.Buffer
	if err := runResetOwner(ctx, nil, env, nil, &out, &errOut); err == nil || !strings.Contains(err.Error(), "no database") {
		t.Fatalf("with no database: %v", err)
	}

	d, err := db.Open(ctx, filepath.Join(dir, "stayarrwhile.db"))
	if err != nil {
		t.Fatal(err)
	}
	if err := d.Migrate(ctx, slog.New(slog.NewTextHandler(io.Discard, nil))); err != nil {
		t.Fatal(err)
	}
	svc, _ := auth.New(d, nil, clock.Real{}, slog.New(slog.NewTextHandler(io.Discard, nil)), auth.Argon2Params{Memory: 1024, Time: 1, Threads: 1})
	if err := runResetOwner(ctx, nil, env, nil, &out, &errOut); err == nil || !strings.Contains(err.Error(), "no owner") {
		t.Fatalf("before setup: %v", err)
	}
	if _, err := svc.CreateOwner(ctx, auth.NewOwner{DisplayName: "H", Username: "owner", Password: "forgotten long password"}); err != nil {
		t.Fatal(err)
	}

	out.Reset()
	if err := runResetOwner(ctx, nil, env, nil, &out, &errOut); err != nil {
		t.Fatal(err)
	}
	pw := regexp.MustCompile(`(?m)^\s+([a-z2-9]{4}(?:-[a-z2-9]{4}){4})$`).FindStringSubmatch(out.String())
	if pw == nil {
		t.Fatalf("no password printed:\n%s", out.String())
	}
	if strings.Contains(errOut.String(), pw[1]) {
		t.Fatal("the password reached the log")
	}
	if _, _, err := svc.Login(ctx, "owner", pw[1], "10.0.0.2", "test"); err != nil {
		t.Fatalf("the printed password: %v", err)
	}

	out.Reset()
	if err := runResetOwner(ctx, []string{"--password-stdin"}, env, strings.NewReader("my own long password\r\n"), &out, &errOut); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), "my own long password") {
		t.Fatal("a password from stdin was printed back")
	}
	if _, _, err := svc.Login(ctx, "owner", "my own long password", "10.0.0.3", "test"); err != nil {
		t.Fatalf("the password from stdin: %v", err)
	}
	if err := runResetOwner(ctx, []string{"--password-stdin"}, env, strings.NewReader("short\n"), &out, &errOut); err == nil {
		t.Fatal("a short password was taken")
	}
	_ = d.SQL.Close()
}
