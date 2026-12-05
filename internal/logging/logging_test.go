package logging

import (
	"bytes"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRedaction(t *testing.T) {
	const apiKey = "7f3c9a21e4b84d0c9b6e52a1d8f04c77"
	const password = "correct horse battery staple"

	var out bytes.Buffer
	dir := t.TempDir()
	lg, err := New(Options{Level: slog.LevelDebug, Format: "json", Stdout: &out, LogDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	defer lg.Close()
	lg.Redactor.Register(apiKey)

	log := lg.Logger.With("api_key", apiKey)
	log.Info("calling indexer", "url", "http://harbour.lan/api?t=search&apikey="+apiKey+"&q=northlight")
	log.Info("login", slog.Group("form", "username", "owner", "password", password))
	log.Warn("upstream said no", "err", errors.New("401 for key "+apiKey))
	log.Info("innocent key, secret value", "note", "the key is "+apiKey)
	log.Info("header", "h", "Authorization: Bearer abcdefghijklmnop1234")
	lg.Logger.Info("message carrying apikey="+apiKey, "plex", "X-Plex-Token=zzzzzzzzzzzz9999")

	_ = lg.Close()
	file, err := os.ReadFile(filepath.Join(dir, "stayarrwhile.log"))
	if err != nil {
		t.Fatal(err)
	}
	var ring strings.Builder
	for _, e := range lg.Ring.Entries(slog.LevelDebug, 100) {
		ring.WriteString(e.Message)
		for k, v := range e.Attrs {
			ring.WriteString(" " + k + "=" + v)
		}
		ring.WriteString("\n")
	}

	for name, sink := range map[string]string{"stdout": out.String(), "file": string(file), "ring": ring.String()} {
		for _, secret := range []string{apiKey, password, "abcdefghijklmnop1234", "zzzzzzzzzzzz9999"} {
			if strings.Contains(sink, secret) {
				t.Errorf("%s sink leaked %q:\n%s", name, secret, sink)
			}
		}
		if !strings.Contains(sink, "••••4c77") {
			t.Errorf("%s sink should show the masked key ••••4c77:\n%s", name, sink)
		}
		if !strings.Contains(sink, "northlight") {
			t.Errorf("%s sink lost non-secret context", name)
		}
	}
}

func TestRingOrderAndLevel(t *testing.T) {
	var out bytes.Buffer
	lg, err := New(Options{Level: slog.LevelDebug, Stdout: &out, RingCap: 3})
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range []string{"a", "b", "c", "d"} {
		lg.Logger.Info(m)
	}
	lg.Logger.Error("e")
	got := lg.Ring.Entries(slog.LevelDebug, 10)
	if len(got) != 3 || got[0].Message != "c" || got[2].Message != "e" {
		t.Fatalf("entries = %+v", got)
	}
	if errs := lg.Ring.Entries(slog.LevelError, 10); len(errs) != 1 || errs[0].Message != "e" {
		t.Fatalf("error entries = %+v", errs)
	}
}

func TestRollingFile(t *testing.T) {
	p := filepath.Join(t.TempDir(), "x.log")
	r, err := NewRollingFile(p, 10, 2)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 5; i++ {
		if _, err := r.Write([]byte("0123456789")); err != nil {
			t.Fatal(err)
		}
	}
	_ = r.Close()
	for _, name := range []string{p, p + ".1", p + ".2"} {
		if _, err := os.Stat(name); err != nil {
			t.Errorf("missing %s", name)
		}
	}
	if _, err := os.Stat(p + ".3"); err == nil {
		t.Errorf("kept more files than asked")
	}
}
