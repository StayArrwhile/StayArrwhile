package autopilot

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/importer"
)

// held marks download id blocked with b, as the importer does.
func (w *world) held(t *testing.T, id int64, b *importer.Blocked) dbgen.Download {
	t.Helper()
	bj, _ := json.Marshal(b)
	if _, err := w.db.SQL.Exec(`UPDATE downloads SET status = 'blocked', error = ?, blocked_json = ? WHERE id = ?`, b.Title, string(bj), id); err != nil {
		t.Fatal(err)
	}
	d := w.download(t, id)
	w.ap.Held(context.Background(), d, b)
	return w.download(t, id)
}

var folderMissing = &importer.Blocked{Code: "path_missing", Title: "Download folder not found",
	Detail: "StayArrwhile can't see /downloads/Northlight.", Choices: []importer.Choice{{Action: "retry", Label: "Try again", Primary: true}}}

// TestHeldUpImportTriesAgain is F13: an import held up for a cause that
// can go away by itself (the folder isn't there yet) is tried again after
// 2, then 10, then 30 minutes, each try written to the log; it isn't in
// Needs you while a try is booked. After the last try it stays for the
// owner, with what was tried. A later import that goes through is written
// down as fixed by itself.
func TestHeldUpImportTriesAgain(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t)
	var retried []int64
	w.ap.Retry = func(_ context.Context, id int64) error {
		retried = append(retried, id)
		return nil
	}
	start := w.clk.Now()
	id := w.grab(t, "aaa", "Northlight.2024.2160p.WEB-DL-FLUX", client0())

	for try, wait := range []time.Duration{2 * time.Minute, 10 * time.Minute, 30 * time.Minute} {
		d := w.held(t, id, folderMissing)
		if want := w.clk.Now().Add(wait).UnixMilli(); d.HealAt != want {
			t.Fatalf("try %d booked for %v, want %s later", try+1, time.UnixMilli(d.HealAt), wait)
		}
		q, _ := w.dl.Queue(ctx)
		if len(q) != 1 || !Healing(q[0]) || q[0].Heal.Tries != try || q[0].Heal.MaxTries != 3 {
			t.Fatalf("queue item heal = %+v", q[0].Heal)
		}
		w.clk.Advance(wait - time.Second)
		w.ap.HealDue(ctx)
		if len(retried) != try {
			t.Fatalf("tried %d times before the wait was up", len(retried))
		}
		w.clk.Advance(time.Second)
		w.ap.HealDue(ctx)
		if len(retried) != try+1 {
			t.Fatalf("after the wait: %d tries, want %d", len(retried), try+1)
		}
	}
	// The third try was held up as well: it waits for the owner now.
	d := w.held(t, id, folderMissing)
	if d.HealAt != 0 || d.HealTries != 3 {
		t.Fatalf("after the last try: heal_at %d tries %d", d.HealAt, d.HealTries)
	}
	w.clk.Advance(5 * time.Hour)
	w.ap.HealDue(ctx)
	if len(retried) != 3 {
		t.Fatalf("tried again after giving up: %d", len(retried))
	}
	q, _ := w.dl.Queue(ctx)
	if Healing(q[0]) || len(q[0].Heal.Tried) != 3 || !strings.Contains(q[0].Heal.Tried[0], "asked the client where the files are now") ||
		!strings.Contains(q[0].Heal.Tried[2], "try 3 of 3") {
		t.Fatalf("given up: heal = %+v", q[0].Heal)
	}
	acts := []string{}
	for _, e := range w.entries(t) {
		acts = append(acts, e.Action)
	}
	if got := strings.Join(acts, ","); got != "gave_up,retried,retried,retried" {
		t.Fatalf("log = %s", got)
	}
	// The owner fixes the mapping and it imports: fixed, with its tries.
	w.ap.Imported(ctx, w.download(t, id))
	if es := w.entries(t); es[0].Action != ActHealed || !strings.Contains(es[0].Reason, "try 3") {
		t.Fatalf("log = %+v", es[0])
	}
	_ = start
}

// TestOnlyKnownCausesHeal: a sample, the wrong film or Ask me get no try
// of their own; they go to Needs you as before.
func TestOnlyKnownCausesHeal(t *testing.T) {
	ctx := context.Background()
	for _, c := range []struct {
		name string
		b    *importer.Blocked
		mode string
	}{
		{"sample only", &importer.Blocked{Code: "sample_only", Title: "Import blocked: sample only",
			Choices: []importer.Choice{{Action: "blocklist_search", Label: "Block and search again"}}}, Auto},
		{"film removed (no Try again)", &importer.Blocked{Code: "path_missing", Title: "Film no longer in the library",
			Choices: []importer.Choice{{Action: "remove", Label: "Remove download"}}}, Auto},
		// A copy that doesn't fit its profile is a person's to block or keep.
		{"doesn't fit", &importer.Blocked{Code: importer.CodeDoesntFit, Title: "Import blocked: this copy doesn't fit HD-1080p",
			Choices: []importer.Choice{{Action: "blocklist_search", Label: "Block and search again"}, {Action: "import_anyway", Label: "Import anyway"},
				{Action: "retry", Label: "Try again"}}}, Auto},
		{"ask me", folderMissing, Ask},
		{"off", folderMissing, Off},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := newWorld(t)
			w.settings(t, func(s *Settings) { s.Imports.Mode = c.mode })
			w.ap.Retry = func(context.Context, int64) error { t.Fatal("retried"); return nil }
			id := w.grab(t, "bbb", "Northlight.2024.2160p-SAMPLE", client0())
			if d := w.held(t, id, c.b); d.HealAt != 0 {
				t.Fatalf("a try was booked: %+v", d)
			}
			w.clk.Advance(time.Hour)
			w.ap.HealDue(ctx)
			if q, _ := w.dl.Queue(ctx); q[0].Heal != nil {
				t.Fatalf("heal = %+v", q[0].Heal)
			}
		})
	}
}

// TestRecycleBinFallback: a recycle bin that can't be created is replaced,
// for the import, by _recycle in the title's library folder, and a card
// tells the owner.
func TestRecycleBinFallback(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t)
	base := filepath.ToSlash(t.TempDir())
	root := base + "/films"
	if _, err := w.db.SQL.Exec(`INSERT INTO root_folders (path, kind, created_at) VALUES (?, 'film', 1)`, root); err != nil {
		t.Fatal(err)
	}
	id := w.grab(t, "ccc", "Northlight.2024.2160p-FLUX", client0())
	d := w.download(t, id)
	got := w.ap.RecycleFallback(ctx, d, "//nas/share/.recycle", root+"/Northlight (2024)", errors.New("access denied"))
	if got != base+"/_recycle" {
		t.Fatalf("fallback = %q, want _recycle beside the library folder", got)
	}
	if bins := w.ap.FallbackBins(ctx); len(bins) != 1 || bins[0] != got {
		t.Fatalf("fallback bins = %v", bins)
	}
	cs := w.cards(t)
	if len(cs) != 1 || cs[0].Title != "The recycle bin can't be created" || !strings.Contains(cs[0].Detail, "access denied") {
		t.Fatalf("cards = %+v", cs)
	}
	if err := w.ap.Resolve(ctx, cs[0].ID, "ok"); err != nil || len(w.cards(t)) != 0 {
		t.Fatalf("OK: %v, cards %d", err, len(w.cards(t)))
	}
	// Outside every library folder, or in Ask me: no fallback.
	if got := w.ap.RecycleFallback(ctx, d, "/x", filepath.ToSlash(os.TempDir())+"/elsewhere", errors.New("no")); got != "" {
		t.Fatalf("fallback outside the library = %q", got)
	}
	w.settings(t, func(s *Settings) { s.Imports.Mode = Ask })
	if got := w.ap.RecycleFallback(ctx, d, "/x", root+"/Northlight (2024)", errors.New("no")); got != "" {
		t.Fatalf("Ask me fallback = %q", got)
	}
}

// In Automatic a wrong-audio hold is searched again (removed with its
// data, blocklisted), as a guess the audio proved wrong. Once a person has
// answered a card for the download ("Import anyway keeps it as it is" on
// the doesn't-fit card), it waits for them as a card instead.
func TestAWrongAudioHoldAfterAPersonsAnswerWaitsForThem(t *testing.T) {
	for _, c := range []struct {
		what     string
		answered []string
		removed  bool
	}{
		{"no card answered", nil, true},
		{"after the doesn't-fit card", []string{importer.CodeDoesntFit}, false},
	} {
		t.Run(c.what, func(t *testing.T) {
			w := newWorld(t)
			w.settings(t, func(s *Settings) { s.Imports.Mode = Auto })
			id := w.grab(t, "ccc", "Tidehouse.2019.1080p.BluRay.x264-SPARKS", client0())
			w.held(t, id, &importer.Blocked{Code: importer.CodeWrongAudio, Title: "Import held: the audio isn't English",
				Detail: "Its audio is Korean, and Tidehouse's profile wants English.", Answered: c.answered,
				Choices: []importer.Choice{{Action: "blocklist_search", Label: "Block and search again", Primary: true}, {Action: "import_anyway", Label: "Import anyway"}}})
			var status string
			if err := w.db.SQL.QueryRow(`SELECT status FROM downloads WHERE id = ?`, id).Scan(&status); err != nil && !errors.Is(err, sql.ErrNoRows) {
				t.Fatal(err)
			}
			if removed := status != "blocked"; removed != c.removed {
				t.Fatalf("status %q: removed %v, want %v", status, removed, c.removed)
			}
		})
	}
}
