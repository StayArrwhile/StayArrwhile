package autopilot

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"time"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
)

// TestLeftoversAutomaticDeletesOnlyImported is item 124: Automatic deletes
// what an imported download left in the download folder (the library has
// its own copy) and writes it to the log; a partial download's files stay.
// Ask me deletes nothing.
func TestLeftoversAutomaticDeletesOnlyImported(t *testing.T) {
	for _, mode := range []string{Auto, Ask} {
		ctx := context.Background()
		w := newWorld(t)
		dir := t.TempDir()
		cat, lib := filepath.Join(dir, "downloads", "stayarr-films"), filepath.Join(dir, "media", "films")
		if _, err := w.db.SQL.Exec(`INSERT INTO root_folders (path, kind, created_at) VALUES (?, 'film', 1)`, filepath.ToSlash(lib)); err != nil {
			t.Fatal(err)
		}
		write := func(p string) {
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, []byte("video"), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		imported, partial := filepath.Join(cat, "Northlight.2024.1080p.BluRay"), filepath.Join(cat, "Lanternfall.2023.2160p.WEB-DL")
		placed := filepath.Join(lib, "Northlight (2024)", "Northlight (2024).mkv")
		write(filepath.Join(imported, "Northlight.2024.1080p.BluRay.mkv"))
		write(filepath.Join(partial, "Lanternfall.2023.2160p.WEB-DL.mkv"))
		write(placed)
		// Untouched for an hour by the world's clock: Automatic leaves a
		// folder alone until it has been quiet for half an hour.
		old := w.clk.Now().Add(-time.Hour)
		for _, p := range []string{imported, partial} {
			_ = filepath.WalkDir(p, func(f string, _ fs.DirEntry, _ error) error { return os.Chtimes(f, old, old) })
		}
		for _, d := range []struct {
			id                  int64
			title, status, path string
			progress            float64
		}{{1, "Northlight.2024.1080p.BluRay", "imported", imported, 1}, {2, "Lanternfall.2023.2160p.WEB-DL", "failed", partial, 0.3}} {
			if _, err := w.db.SQL.Exec(`INSERT INTO downloads (id, client_id, download_id, protocol, item_kind, item_id, title, status, progress, output_path, grabbed_at, updated_at)
				VALUES (?, 1, ?, 'torrent', 'film', ?, ?, ?, ?, ?, 1, 1)`, d.id, "h"+d.title, d.id, d.title, d.status, d.progress, filepath.ToSlash(d.path)); err != nil {
				t.Fatal(err)
			}
		}
		data, _ := json.Marshal(map[string]string{"path": filepath.ToSlash(placed)})
		id := int64(1)
		if _, err := w.db.Q.AddHistory(ctx, dbgen.AddHistoryParams{At: 2, ItemKind: "film", ItemID: 1, Event: "imported", DataJson: string(data), DownloadID: &id}); err != nil {
			t.Fatal(err)
		}
		st := w.ap.Load(ctx)
		st.Leftovers.Mode = mode
		if _, err := w.ap.Save(ctx, st); err != nil {
			t.Fatal(err)
		}
		w.ap.leftoversTick(ctx) // the first look waits for the poll
		if _, err := os.Stat(imported); err != nil {
			t.Fatalf("%s: deleted before the first look was due: %v", mode, err)
		}
		w.clk.Advance(leftoversFirst + time.Minute)
		w.ap.leftoversTick(ctx)
		_, gone := os.Stat(imported)
		if _, err := os.Stat(partial); err != nil {
			t.Fatalf("%s deleted a partial download: %v", mode, err)
		}
		log, _ := w.ap.Entries(ctx, AreaLeftovers, 10)
		switch mode {
		case Auto:
			if !errors.Is(gone, os.ErrNotExist) || len(log) != 1 || log[0].Action != ActCleaned || log[0].DownloadID == nil || *log[0].DownloadID != 1 {
				t.Fatalf("Automatic: imported leftover %v, log %+v", gone, log)
			}
		case Ask:
			if gone != nil || len(log) != 0 {
				t.Fatalf("Ask me deleted: %v, log %+v", gone, log)
			}
		}
	}
}

// TestLeftoversSettingSurvivesAnOldSave: a save without the part (a page
// from before v0.4.3) keeps it as it was.
func TestLeftoversSettingSurvivesAnOldSave(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t)
	st := w.ap.Load(ctx)
	if st.Leftovers.Mode != Auto {
		t.Fatalf("default = %q", st.Leftovers.Mode)
	}
	st.Leftovers.Mode = Ask
	if _, err := w.ap.Save(ctx, st); err != nil {
		t.Fatal(err)
	}
	st.Leftovers.Mode = ""
	if got, err := w.ap.Save(ctx, st); err != nil || got.Leftovers.Mode != Ask {
		t.Fatalf("saved %+v, %v", got.Leftovers, err)
	}
	st.Leftovers.Mode = "sometimes"
	var v *ValidationError
	if _, err := w.ap.Save(ctx, st); !errors.As(err, &v) || v.Field != "leftovers.mode" {
		t.Fatalf("a wrong mode: %v", err)
	}
}
