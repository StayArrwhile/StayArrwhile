package app_test

import (
	"context"
	"net/http"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/app"
	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
)

// A search and an import for one film take turns (item 157 D-9): the
// search read the film (no file yet), and before it looked at the queue the
// import, holding a different lock, committed the file and "imported", so
// the search saw neither and grabbed the film again. Inside the search's
// turn (its free-space check, between the two reads), the turn an import
// takes must be taken.
func TestASearchAndAnImportForOneFilmTakeTurns(t *testing.T) {
	release := "Northlight.2024.1080p.BluRay.x264-SPARKS"
	var armed atomic.Bool
	var w *filmWorld
	var filmID, dlID int64
	var inside atomic.Int32 // 1: the import's turn was free inside the search's; 2: it was taken
	w = newFilmWorld(t, []testfakes.Release{{Title: release, Size: 8 << 30, Age: 72 * time.Hour, Seeders: 90, TMDbID: 812001}}, func(o *app.Options) {
		o.FreeSpace = func(string) (int64, error) {
			buf := make([]byte, 1<<16)
			stack := string(buf[:runtime.Stack(buf, false)])
			if !strings.Contains(stack, "acquire.(*Service).context") || !armed.CompareAndSwap(true, false) {
				return 2 << 40, nil
			}
			unlock, ok := w.h.app.Items.TryLock("film", filmID)
			if !ok {
				inside.Store(2)
				return 2 << 40, nil
			}
			// The import's turn was free: it commits now, as importFilm does.
			inside.Store(1)
			ctx := context.Background()
			tx, _ := w.h.app.DB.SQL.BeginTx(ctx, nil)
			res, _ := tx.ExecContext(ctx, `INSERT INTO media_files (kind, item_id, path, size, quality_id, date_added) VALUES ('film', ?, '/media/films/Northlight (2024)/Northlight.mkv', 8589934592, 7, 1)`, filmID)
			fid, _ := res.LastInsertId()
			_, _ = tx.ExecContext(ctx, `UPDATE films SET file_id = ? WHERE id = ?`, fid, filmID)
			_, _ = tx.ExecContext(ctx, `UPDATE downloads SET status = 'imported' WHERE id = ?`, dlID)
			_ = tx.Commit()
			unlock()
			return 2 << 40, nil
		}
	})
	w.qbit.Stick(release, testfakes.Stuck{State: "downloading", Seeds: 12, Speed: 1000})
	var film map[string]any
	expect(t, w.c.do("POST", "/api/v1/films", map[string]any{"tmdbId": 812001, "profileId": w.profiles["HD-1080p"], "monitored": true, "search": true}, &film), http.StatusCreated)
	filmID = int64(film["id"].(float64))
	ctx := context.Background()
	q := w.h.app.DB.Q
	var first dbgen.Download
	waitFor(t, "the first grab", 20*time.Second, func() bool {
		rows, _ := q.ListActiveDownloads(ctx)
		if len(rows) == 1 && rows[0].Status == "downloading" {
			first = rows[0]
			return true
		}
		return false
	})
	dlID = first.ID
	// The download finished; the importer has claimed it.
	if _, err := w.h.app.DB.SQL.ExecContext(ctx, `UPDATE downloads SET status = 'importing' WHERE id = ?`, dlID); err != nil {
		t.Fatal(err)
	}
	w.qbit.Drop(release)
	armed.Store(true)
	var job map[string]any
	expect(t, w.c.do("POST", "/api/v1/films/"+jsonNum(float64(filmID))+"/search", nil, &job), http.StatusAccepted)
	jid := jsonNum(job["id"].(float64))
	waitFor(t, "the search job", 20*time.Second, func() bool {
		w.c.do("GET", "/api/v1/system/jobs/"+jid, nil, &job)
		return job["status"] == "done" || job["status"] == "failed"
	})
	var n int
	if err := w.h.app.DB.SQL.QueryRow("SELECT COUNT(*) FROM downloads WHERE item_kind = 'film'").Scan(&n); err != nil {
		t.Fatal(err)
	}
	switch {
	case inside.Load() == 0:
		t.Fatal("the search never checked free space: the test didn't reach the window")
	case inside.Load() == 1:
		t.Errorf("an import took the film's turn inside a search's (%d downloads after; the search said %v)", n, job["message"])
	case n != 1:
		t.Errorf("%d downloads for the film, want 1 (the search said %v)", n, job["message"])
	}
}

// A search waits for a title's turn only so long (item 157 D-9): a long
// copy or a move holds it, and waiting would hold up an RSS sync and every
// search behind it. It leaves the title for its next look and says why;
// a grab by hand is refused in plain words.
func TestASearchLeavesATitleThatIsMovingForItsNextLook(t *testing.T) {
	w := newFilmWorld(t, northlightReleases[:2], func(o *app.Options) { o.TurnWait = 50 * time.Millisecond })
	var film map[string]any
	expect(t, w.c.do("POST", "/api/v1/films", map[string]any{"tmdbId": 812001, "profileId": w.profiles["Any"], "monitored": true, "search": false}, &film), http.StatusCreated)
	id := int64(film["id"].(float64))

	moving := w.h.app.Items.Lock("film", id) // a move or a long import holds it
	var job map[string]any
	expect(t, w.c.do("POST", "/api/v1/films/"+jsonNum(film["id"].(float64))+"/search", nil, &job), http.StatusAccepted)
	jid := jsonNum(job["id"].(float64))
	waitFor(t, "the search job", 20*time.Second, func() bool {
		w.c.do("GET", "/api/v1/system/jobs/"+jid, nil, &job)
		return job["status"] == "done" || job["status"] == "failed"
	})
	if msg, _ := job["message"].(string); job["status"] != "done" || !strings.Contains(msg, "imported or moved right now") {
		t.Errorf("the search job: %v %q", job["status"], job["message"])
	}
	var res, p map[string]any
	expect(t, w.c.do("GET", "/api/v1/films/"+jsonNum(film["id"].(float64))+"/releases", nil, &res), http.StatusOK)
	expect(t, w.c.do("POST", "/api/v1/films/"+jsonNum(film["id"].(float64))+"/releases/grab", map[string]any{"guid": w.torznab.URL + "/details/0"}, &p), http.StatusConflict)
	if p["title"] != "Busy right now" {
		t.Errorf("the grab's answer: %v", p)
	}
	moving()

	// Once the move is over, the next look grabs.
	expect(t, w.c.do("POST", "/api/v1/films/"+jsonNum(film["id"].(float64))+"/releases/grab", map[string]any{"guid": w.torznab.URL + "/details/0"}, nil), http.StatusCreated)
}
