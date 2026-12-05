package app_test

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/app"
	"github.com/stayarrwhile/stayarrwhile/internal/clock"
)

// TestHeldUpImportFixesItself is F13 end to end: placing the file fails
// twice (a busy share), so the import is held up. The autopilot tries again
// after 2 and then 10 minutes; while a try is booked the import isn't in
// Needs you, and the third attempt goes through. The log says so.
func TestHeldUpImportFixesItself(t *testing.T) {
	var fails atomic.Int32
	fails.Store(2)
	fake := clock.NewFake(time.Now().UTC().Truncate(time.Second))
	w := newFilmWorld(t, northlightReleases[:1], func(o *app.Options) {
		o.Clock = fake
		o.Rename = func(from, to string) error {
			base := filepath.Base(from)
			if (strings.HasPrefix(base, ".stayarr-import-") || strings.HasSuffix(base, ".partial")) && fails.Load() > 0 {
				fails.Add(-1)
				return &os.LinkError{Op: "rename", Old: from, New: to, Err: syscall.EBUSY}
			}
			return os.Rename(from, to)
		}
	})
	t.Parallel()
	var film map[string]any
	expect(t, w.c.do("POST", "/api/v1/films", map[string]any{"tmdbId": 812001, "profileId": w.profiles["Any"], "monitored": true, "search": false}, &film), http.StatusCreated)
	id := jsonNum(film["id"].(float64))
	grab(t, w, id, 0)

	var q struct {
		Items []struct {
			Status string
			Heal   *struct {
				Tries, MaxTries int
				NextAt          int64
			}
		}
	}
	held := func(tries int) {
		t.Helper()
		waitFor(t, "the import to be held up with a try booked", 15*time.Second, func() bool {
			w.c.do("GET", "/api/v1/queue", nil, &q)
			return len(q.Items) == 1 && q.Items[0].Status == "blocked" && q.Items[0].Heal != nil &&
				q.Items[0].Heal.NextAt > 0 && q.Items[0].Heal.Tries == tries
		})
		var o struct {
			Needs struct{ Items []struct{ Kind string } }
		}
		expect(t, w.c.do("GET", "/api/v1/overview", nil, &o), http.StatusOK)
		for _, n := range o.Needs.Items {
			if n.Kind == "blocked" {
				t.Fatal("an import the autopilot is trying again is in Needs you")
			}
		}
	}
	held(0)
	fake.Advance(2 * time.Minute)
	held(1)
	fake.Advance(10 * time.Minute)
	dest := filepath.Join(w.media, "films", "Northlight (2024)", "Northlight (2024) [Bluray-1080p].mkv")
	waitFor(t, "the third attempt to import", 15*time.Second, func() bool { _, err := os.Stat(dest); return err == nil })

	var log struct {
		Entries []struct{ Action, Reason string }
	}
	waitFor(t, "the log", 5*time.Second, func() bool {
		expect(t, w.c.do("GET", "/api/v1/autopilot/log?area=imports", nil, &log), http.StatusOK)
		return len(log.Entries) == 3
	})
	acts := []string{log.Entries[0].Action, log.Entries[1].Action, log.Entries[2].Action}
	if strings.Join(acts, ",") != "healed,retried,retried" || !strings.Contains(log.Entries[1].Reason, "try 2 of 3") {
		t.Fatalf("log = %+v", log.Entries)
	}
}

// TestRecycleBinFallsBack is F13's "a recycle bin that can't be created":
// in Automatic, the upgrade goes ahead with _recycle beside the library
// folder, the old file is kept there, and a card tells the owner.
func TestRecycleBinFallsBack(t *testing.T) {
	w := newFilmWorld(t, northlightReleases[:2], nil)
	t.Parallel()
	upgradeToRemux(t, w)
	var film map[string]any
	expect(t, w.c.do("POST", "/api/v1/films", map[string]any{"tmdbId": 812001, "profileId": w.profiles["Any"], "monitored": true, "search": false}, &film), http.StatusCreated)
	id := jsonNum(film["id"].(float64))
	grab(t, w, id, 0)
	first := filepath.Join(w.media, "films", "Northlight (2024)", "Northlight (2024) [Bluray-1080p].mkv")
	waitFor(t, "the first import", 15*time.Second, func() bool { _, err := os.Stat(first); return err == nil })
	bin := filepath.Join(w.media, ".recycle")
	if err := os.RemoveAll(bin); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(bin, []byte("not a folder"), 0o600); err != nil {
		t.Fatal(err)
	}
	grab(t, w, id, 1)
	second := filepath.Join(w.media, "films", "Northlight (2024)", "Northlight (2024) [WEBDL-2160p].mkv")
	waitFor(t, "the upgrade", 15*time.Second, func() bool { _, err := os.Stat(second); return err == nil })
	kept := filepath.Join(w.media, "_recycle", "Northlight (2024)", "Northlight (2024) [Bluray-1080p].mkv")
	if _, err := os.Stat(kept); err != nil {
		t.Fatalf("the old file isn't in the fallback bin: %v", err)
	}
	var cards struct {
		Cards []struct{ Title, Href string }
	}
	expect(t, w.c.do("GET", "/api/v1/autopilot/cards", nil, &cards), http.StatusOK)
	if len(cards.Cards) != 1 || cards.Cards[0].Title != "The recycle bin can't be created" || cards.Cards[0].Href != "/settings/media#recycle-bin" {
		t.Fatalf("cards = %+v", cards.Cards)
	}
}
