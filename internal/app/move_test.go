package app_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/app"
	"github.com/stayarrwhile/stayarrwhile/internal/bulk"
	"github.com/stayarrwhile/stayarrwhile/internal/fsx"
)

// Item 104: a root-folder change moves the title's files, for one title
// (its settings) and in bulk, in a job with progress. The title points at
// its new folder only once its files are there; a failure leaves
// everything where it was.

var errInUse = errors.New("the process cannot access the file because it is being used by another process")

// moveDisk is the move's disk in a test: the real one, with switches that
// make the title folder's rename cross disks, a file be in use, the copy
// fill the disk, or the new root nearly full.
type moveDisk struct {
	mu        sync.Mutex
	across    bool          // renaming a title folder is refused as another disk
	inUse     string        // a file (by name) that can't be renamed or removed
	fullAfter int64         // a copy fails for want of space after this many bytes
	free      int64         // free space everywhere (0: plenty)
	hold      chan struct{} // a title folder's rename waits for this
	reached   chan struct{} // told when a rename starts waiting on hold
	copied    int64
}

func (d *moveDisk) set(f func(d *moveDisk)) {
	d.mu.Lock()
	defer d.mu.Unlock()
	f(d)
}

func moving(p string) bool { return strings.HasPrefix(filepath.Base(p), ".stayarrwhile-moving-") }

func (d *moveDisk) disk() bulk.Disk {
	return bulk.Disk{
		Rename: func(from, to string) error {
			d.mu.Lock()
			hold, across, inUse, reached := d.hold, d.across, d.inUse, d.reached
			d.mu.Unlock()
			if !moving(from) {
				if hold != nil {
					if reached != nil {
						reached <- struct{}{}
					}
					<-hold
				}
				if across {
					return &os.LinkError{Op: "rename", Old: from, New: to, Err: syscall.EXDEV}
				}
				if inUse != "" {
					if _, err := os.Stat(filepath.Join(from, inUse)); err == nil {
						return &os.LinkError{Op: "rename", Old: from, New: to, Err: errInUse}
					}
				}
			}
			return fsx.RenameNoReplace(from, to) // the move's own rename
		},
		Remove: func(p string) error {
			d.mu.Lock()
			inUse := d.inUse
			d.mu.Unlock()
			if inUse != "" && filepath.Base(p) == inUse {
				return &os.PathError{Op: "remove", Path: p, Err: errInUse}
			}
			return os.Remove(p)
		},
		CopyFile: func(ctx context.Context, from, to string, wrote func(int64)) error {
			d.mu.Lock()
			full := d.fullAfter
			d.mu.Unlock()
			if full == 0 {
				return bulk.CopyFile(ctx, from, to, func(n int64) {
					d.mu.Lock()
					d.copied += n
					d.mu.Unlock()
					wrote(n)
				})
			}
			b, err := os.ReadFile(from)
			if err != nil {
				return err
			}
			if err := os.WriteFile(to, b[:min(int64(len(b)), full)], 0o644); err != nil {
				return err
			}
			return &os.PathError{Op: "write", Path: to, Err: syscall.ENOSPC}
		},
		SameDisk: func(string, string) bool {
			d.mu.Lock()
			defer d.mu.Unlock()
			return !d.across
		},
		FreeSpace: func(string) (int64, error) {
			d.mu.Lock()
			defer d.mu.Unlock()
			if d.free > 0 {
				return d.free, nil
			}
			return 2 << 40, nil
		},
	}
}

type moveWorld struct {
	*filmWorld
	d     *moveDisk
	root2 int64
	dir2  string
}

func newMoveWorld(t *testing.T) *moveWorld {
	t.Helper()
	d := &moveDisk{}
	w := newFilmWorld(t, nil, func(o *app.Options) { o.MoveDisk = d.disk() })
	dir2 := filepath.Join(w.media, "films2")
	var rf map[string]any
	expect(t, w.c.do("POST", "/api/v1/root-folders", map[string]any{"kind": "film", "path": dir2, "createMissing": true}, &rf), http.StatusCreated)
	return &moveWorld{filmWorld: w, d: d, root2: int64(rf["id"].(float64)), dir2: dir2}
}

// filmOnDisk adds a film with a video and a subtitle the library knows of,
// and a poster it doesn't, in its folder.
func (w *moveWorld) filmOnDisk(t *testing.T, tmdb int) (int64, string) {
	t.Helper()
	ctx := context.Background()
	id := w.addFilm(t, tmdb)
	var f map[string]any
	expect(t, w.c.do("GET", fmt.Sprintf("/api/v1/films/%d", id), nil, &f), http.StatusOK)
	folder := filepath.FromSlash(f["path"].(string))
	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	base := filepath.Base(folder)
	video := filepath.Join(folder, base+".mkv")
	write(t, video, strings.Repeat("v", 300_000))
	write(t, filepath.Join(folder, base+".en.srt"), "1\n00:00:01,000 --> 00:00:02,000\nAhoy\n")
	write(t, filepath.Join(folder, "poster.jpg"), "jpg")
	db := w.h.app.DB.SQL
	res, err := db.ExecContext(ctx, `INSERT INTO media_files (kind, item_id, path, size, quality_id, date_added) VALUES ('film', ?, ?, 300000, 7, 1)`,
		id, filepath.ToSlash(video))
	if err != nil {
		t.Fatal(err)
	}
	mf, _ := res.LastInsertId()
	if _, err := db.ExecContext(ctx, `UPDATE films SET file_id = ? WHERE id = ?`, mf, id); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO subtitle_files (media_file_id, lang, source, path, added_at, updated_at) VALUES (?, 'en', 'sidecar', ?, 1, 1)`,
		mf, filepath.ToSlash(filepath.Join(folder, base+".en.srt"))); err != nil {
		t.Fatal(err)
	}
	return id, folder
}

func write(t *testing.T, p, body string) {
	t.Helper()
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

// where is what the library says of a film: its folder, root folder, and
// its video's and subtitle's paths.
func (w *moveWorld) where(t *testing.T, id int64) (folder string, root int64, video, sub string) {
	t.Helper()
	err := w.h.app.DB.SQL.QueryRowContext(context.Background(), `
		SELECT f.path, coalesce(f.root_folder_id, 0), coalesce(mf.path, ''), coalesce((SELECT s.path FROM subtitle_files s WHERE s.media_file_id = mf.id), '')
		FROM films f LEFT JOIN media_files mf ON mf.id = f.file_id WHERE f.id = ?`, id).Scan(&folder, &root, &video, &sub)
	if err != nil {
		t.Fatal(err)
	}
	return folder, root, video, sub
}

// moveFilms runs the bulk move and waits for its job; it returns the job.
func (w *moveWorld) moveFilms(t *testing.T, ids []int64, confirm string) map[string]any {
	t.Helper()
	body := map[string]any{"ids": ids, "change": map[string]any{"action": "rootFolder", "rootFolderId": w.root2}}
	if confirm != "" {
		body["confirm"] = confirm
	}
	res := w.bulk(t, "/api/v1/films/bulk", body, http.StatusOK)
	if res.JobID == 0 {
		t.Fatalf("no job: %+v", res)
	}
	return waitJob(t, w.c, map[string]any{"id": float64(res.JobID)})
}

func exists(p string) bool { _, err := os.Stat(p); return err == nil }

// TestMoveFilmsOnTheSameDisk: the confirm says what moves and asks for the
// count typed; the move renames each folder, and the film, its video and
// its subtitle point at the new place, with a History line.
func TestMoveFilmsOnTheSameDisk(t *testing.T) {
	w := newMoveWorld(t)
	a, aDir := w.filmOnDisk(t, 812001)
	b, bDir := w.filmOnDisk(t, 812002)

	plan := w.bulk(t, "/api/v1/films/bulk", map[string]any{"ids": []int64{a, b}, "dryRun": true,
		"change": map[string]any{"action": "rootFolder", "rootFolderId": w.root2}}, http.StatusOK)
	dest := filepath.ToSlash(w.dir2)
	if plan.Changes != 2 || plan.Question != "Move 2 films to "+dest+"?" || plan.ConfirmLabel != "Move 2 films" || plan.TypeToConfirm != "2" ||
		plan.Size != 600_000 || !strings.Contains(plan.Cost, "on the same disk") || !strings.Contains(plan.Detail, "only once its files are all there") {
		t.Fatalf("plan = %+v", plan)
	}
	// Without the count typed, nothing moves.
	w.bulk(t, "/api/v1/films/bulk", map[string]any{"ids": []int64{a, b}, "change": map[string]any{"action": "rootFolder", "rootFolderId": w.root2}},
		http.StatusUnprocessableEntity)
	if !exists(aDir) {
		t.Fatal("moved without the count typed")
	}

	job := w.moveFilms(t, []int64{a, b}, "2")
	if msg, _ := job["message"].(string); !strings.HasPrefix(msg, "Moved 2 films to "+dest) {
		t.Fatalf("job says %q", msg)
	}
	for _, c := range []struct {
		id  int64
		old string
	}{{a, aDir}, {b, bDir}} {
		folder, root, video, sub := w.where(t, c.id)
		base := filepath.Base(c.old)
		want := path.Join(dest, base)
		if folder != want || root != w.root2 || video != want+"/"+base+".mkv" || sub != want+"/"+base+".en.srt" {
			t.Fatalf("film %d: folder %s root %d video %s sub %s", c.id, folder, root, video, sub)
		}
		if exists(c.old) || !exists(filepath.Join(w.dir2, base, "poster.jpg")) || !exists(filepath.FromSlash(video)) {
			t.Fatalf("film %d: the files didn't all move", c.id)
		}
	}
	var hist int
	_ = w.h.app.DB.SQL.QueryRow(`SELECT count(*) FROM history WHERE item_kind = 'film' AND event = 'changed' AND data_json LIKE '%rootFolder%'`).Scan(&hist)
	if hist != 2 {
		t.Fatalf("%d History lines", hist)
	}
	// Moving them again: they're already there.
	again := w.bulk(t, "/api/v1/films/bulk", map[string]any{"ids": []int64{a, b}, "dryRun": true,
		"change": map[string]any{"action": "rootFolder", "rootFolderId": w.root2}}, http.StatusOK)
	if again.Changes != 0 || len(again.Skipped) != 1 || again.Skipped[0].Reason != "already in "+dest {
		t.Fatalf("again = %+v", again)
	}
}

// TestMoveFilmAcrossDisksCopies: a rename refused as another disk becomes
// a copy into a hidden folder, checked and renamed into place; the old
// files go only after the film points at the new folder.
func TestMoveFilmAcrossDisksCopies(t *testing.T) {
	w := newMoveWorld(t)
	w.d.set(func(d *moveDisk) { d.across = true })
	id, old := w.filmOnDisk(t, 812001)
	stamp := time.Date(2024, 6, 4, 12, 0, 0, 0, time.UTC)
	video := filepath.Join(old, filepath.Base(old)+".mkv")
	if err := os.Chtimes(video, stamp, stamp); err != nil {
		t.Fatal(err)
	}
	job := w.moveFilms(t, []int64{id}, "")
	if msg, _ := job["message"].(string); !strings.HasPrefix(msg, "Moved 1 film to ") || strings.Contains(msg, "couldn't") {
		t.Fatalf("job says %q", msg)
	}
	folder, root, mf, _ := w.where(t, id)
	if root != w.root2 || folder != path.Join(filepath.ToSlash(w.dir2), filepath.Base(old)) {
		t.Fatalf("film points at %s (root %d)", folder, root)
	}
	info, err := os.Stat(filepath.FromSlash(mf))
	if err != nil || info.Size() != 300_000 || !info.ModTime().Equal(stamp) {
		t.Fatalf("the copy: %v %v", info, err)
	}
	if exists(old) {
		t.Fatal("the old folder stayed")
	}
	if es, _ := os.ReadDir(w.dir2); len(es) != 1 {
		t.Fatalf("the new root holds %d things (a hidden copy left?)", len(es))
	}
	w.d.mu.Lock()
	copied := w.d.copied
	w.d.mu.Unlock()
	if copied < 300_000 {
		t.Fatalf("copied %d bytes: it renamed instead", copied)
	}
}

// TestMoveWithAFileInUse: on the same disk, a folder holding a file in use
// can't be renamed: nothing moves, and the job says why in words. Across
// disks, the copy is whole and the film points at it; the file in use
// stays in the old folder, and the job says so.
func TestMoveWithAFileInUse(t *testing.T) {
	w := newMoveWorld(t)
	id, old := w.filmOnDisk(t, 812001)
	inUse := filepath.Base(old) + ".mkv"
	w.d.set(func(d *moveDisk) { d.inUse = inUse })
	job := w.moveFilms(t, []int64{id}, "")
	msg, _ := job["message"].(string)
	if !strings.Contains(msg, "1 couldn't be") || !strings.Contains(msg, errInUse.Error()) || !strings.Contains(msg, "its files stay in") {
		t.Fatalf("job says %q", msg)
	}
	if folder, root, _, _ := w.where(t, id); folder != filepath.ToSlash(old) || root == w.root2 || !exists(filepath.Join(old, inUse)) {
		t.Fatalf("film moved: %s", folder)
	}

	w.d.set(func(d *moveDisk) { d.across = true })
	job = w.moveFilms(t, []int64{id}, "")
	msg, _ = job["message"].(string)
	if !strings.HasPrefix(msg, "Moved 1 film") || !strings.Contains(msg, "1 file stayed in") || !strings.Contains(msg, "delete them yourself") {
		t.Fatalf("job says %q", msg)
	}
	folder, root, mf, sub := w.where(t, id)
	if root != w.root2 || !exists(filepath.FromSlash(mf)) || !exists(filepath.FromSlash(sub)) || !strings.HasPrefix(folder, filepath.ToSlash(w.dir2)) {
		t.Fatalf("film at %s, video %s", folder, mf)
	}
	if !exists(filepath.Join(old, inUse)) || exists(filepath.Join(old, "poster.jpg")) {
		t.Fatal("the old folder should hold only the file in use")
	}
}

// TestMoveStopsWhenTheDiskIsFull: a copy that would take the new disk
// below the free-space floor isn't started (the confirm warns first), and
// a copy that fills the disk is removed: both leave the film and its
// files where they were.
func TestMoveStopsWhenTheDiskIsFull(t *testing.T) {
	w := newMoveWorld(t)
	a, aDir := w.filmOnDisk(t, 812001)
	b, bDir := w.filmOnDisk(t, 812002)
	floorGB := 0
	var mm map[string]any
	expect(t, w.c.do("GET", "/api/v1/settings/media-management", nil, &mm), http.StatusOK)
	s := mm["settings"].(map[string]any)
	floorGB = int(s["freeSpaceFloorGb"].(float64))
	if floorGB == 0 {
		s["freeSpaceFloorGb"] = 10
		expect(t, w.c.do("PUT", "/api/v1/settings/media-management", s, nil), http.StatusOK)
		floorGB = 10
	}
	// 100 KB above the floor: neither 300 KB film fits.
	w.d.set(func(d *moveDisk) { d.across, d.free = true, int64(floorGB)<<30+100_000 })
	plan := w.bulk(t, "/api/v1/films/bulk", map[string]any{"ids": []int64{a, b}, "dryRun": true,
		"change": map[string]any{"action": "rootFolder", "rootFolderId": w.root2}}, http.StatusOK)
	if !strings.Contains(plan.Cost, "Copies") || !strings.Contains(plan.Cost, "floor: the move stops before that") {
		t.Fatalf("plan cost = %q", plan.Cost)
	}
	job := w.moveFilms(t, []int64{a, b}, "2")
	msg, _ := job["message"].(string)
	if !strings.HasPrefix(msg, "Moved 0 films") || !strings.Contains(msg, "stopped before") || !strings.Contains(msg, "free-space floor") {
		t.Fatalf("job says %q", msg)
	}
	for _, c := range []struct {
		id  int64
		dir string
	}{{a, aDir}, {b, bDir}} {
		if folder, _, _, _ := w.where(t, c.id); folder != filepath.ToSlash(c.dir) || !exists(c.dir) {
			t.Fatalf("film %d moved to %s", c.id, folder)
		}
	}

	// Room by the numbers, but the disk fills during the copy.
	w.d.set(func(d *moveDisk) { d.free, d.fullAfter = 0, 1000 })
	job = w.moveFilms(t, []int64{a}, "")
	msg, _ = job["message"].(string)
	if !strings.Contains(msg, "filled up during the copy") || !strings.Contains(msg, "its files stay in") {
		t.Fatalf("job says %q", msg)
	}
	if folder, root, video, _ := w.where(t, a); folder != filepath.ToSlash(aDir) || root == w.root2 || !exists(filepath.FromSlash(video)) {
		t.Fatalf("film at %s", folder)
	}
	if es, _ := os.ReadDir(w.dir2); len(es) != 0 {
		t.Fatalf("the new root holds %d things: the partial copy stayed", len(es))
	}
}

// TestRootFolderChangeInSettingsMovesTheFiles: one film's settings change
// its root folder; the film keeps its folder until its files are there,
// and says where they're going meanwhile. A film with nothing on disk is
// pointed there at once; a folder of that name in the way is refused.
func TestRootFolderChangeInSettingsMovesTheFiles(t *testing.T) {
	w := newMoveWorld(t)
	id, old := w.filmOnDisk(t, 812001)
	hold := make(chan struct{})
	w.d.set(func(d *moveDisk) { d.hold = hold })
	var f map[string]any
	expect(t, w.c.do("GET", fmt.Sprintf("/api/v1/films/%d", id), nil, &f), http.StatusOK)
	in := map[string]any{"monitored": true, "profileId": f["profileId"], "minimumAvailability": f["minimumAvailability"], "rootFolderId": w.root2}
	expect(t, w.c.do("PUT", fmt.Sprintf("/api/v1/films/%d", id), in, &f), http.StatusOK)
	dest := filepath.ToSlash(w.dir2)
	waitFor(t, "the move to start", 10*time.Second, func() bool {
		f = map[string]any{}
		w.c.do("GET", fmt.Sprintf("/api/v1/films/%d", id), nil, &f)
		return f["movingTo"] == dest
	})
	if f["path"] != filepath.ToSlash(old) {
		t.Fatalf("while moving, the film says %v", f["path"])
	}
	// Saving its settings again meanwhile neither moves it twice nor
	// points it anywhere early.
	in["monitored"] = false
	expect(t, w.c.do("PUT", fmt.Sprintf("/api/v1/films/%d", id), in, &f), http.StatusOK)
	close(hold)
	waitFor(t, "the move to finish", 10*time.Second, func() bool {
		f = map[string]any{}
		w.c.do("GET", fmt.Sprintf("/api/v1/films/%d", id), nil, &f)
		return f["movingTo"] == nil && f["path"] == path.Join(dest, filepath.Base(old))
	})
	if f["monitored"] != false || exists(old) {
		t.Fatalf("film = %v", f)
	}

	// Nothing on disk: pointed there at once.
	bare := w.addFilm(t, 812002)
	expect(t, w.c.do("GET", fmt.Sprintf("/api/v1/films/%d", bare), nil, &f), http.StatusOK)
	in = map[string]any{"monitored": true, "profileId": f["profileId"], "minimumAvailability": f["minimumAvailability"], "rootFolderId": w.root2}
	expect(t, w.c.do("PUT", fmt.Sprintf("/api/v1/films/%d", bare), in, &f), http.StatusOK)
	if !strings.HasPrefix(f["path"].(string), dest+"/") || f["movingTo"] != nil {
		t.Fatalf("bare film = %v", f)
	}

	// A folder of that name in the way: refused, nothing changes.
	third, thirdDir := w.filmOnDisk(t, 812003)
	if err := os.MkdirAll(filepath.Join(w.dir2, filepath.Base(thirdDir)), 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(w.dir2, filepath.Base(thirdDir), "other.mkv"), "x")
	expect(t, w.c.do("GET", fmt.Sprintf("/api/v1/films/%d", third), nil, &f), http.StatusOK)
	in = map[string]any{"monitored": true, "profileId": f["profileId"], "minimumAvailability": f["minimumAvailability"], "rootFolderId": w.root2}
	var p map[string]any
	expect(t, w.c.do("PUT", fmt.Sprintf("/api/v1/films/%d", third), in, &p), http.StatusUnprocessableEntity)
	if p["title"] != "A folder of that name is there" {
		t.Fatalf("problem = %v", p)
	}
	if folder, _, _, _ := w.where(t, third); folder != filepath.ToSlash(thirdDir) {
		t.Fatalf("third film at %s", folder)
	}
}

// TestMoveSeriesWithSeasonFolders: a series' folder moves with its season
// folders, and its episodes' files point at the new place.
func TestMoveSeriesWithSeasonFolders(t *testing.T) {
	w := newMoveWorld(t)
	ctx := context.Background()
	tv2 := filepath.Join(w.media, "tv2")
	var rf map[string]any
	expect(t, w.c.do("POST", "/api/v1/root-folders", map[string]any{"kind": "tv", "path": tv2, "createMissing": true}, &rf), http.StatusCreated)
	var sr map[string]any
	expect(t, w.c.do("POST", "/api/v1/series", map[string]any{"tmdbId": 91011, "monitored": true, "search": false}, &sr), http.StatusCreated)
	id := int64(sr["id"].(float64))
	old := filepath.FromSlash(sr["path"].(string))
	ep := filepath.Join(old, "Season 01", "S01E01.mkv")
	if err := os.MkdirAll(filepath.Dir(ep), 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, ep, "episode")
	db := w.h.app.DB.SQL
	var epID int64
	if err := db.QueryRowContext(ctx, `SELECT id FROM episodes WHERE series_id = ? ORDER BY season_number, episode_number LIMIT 1`, id).Scan(&epID); err != nil {
		t.Fatal(err)
	}
	res, err := db.ExecContext(ctx, `INSERT INTO media_files (kind, item_id, path, size, quality_id, date_added) VALUES ('episode', ?, ?, 7, 7, 1)`, epID, filepath.ToSlash(ep))
	if err != nil {
		t.Fatal(err)
	}
	mf, _ := res.LastInsertId()
	if _, err := db.ExecContext(ctx, `UPDATE episodes SET file_id = ? WHERE id = ?`, mf, epID); err != nil {
		t.Fatal(err)
	}
	out := w.bulk(t, "/api/v1/series/bulk", map[string]any{"ids": []int64{id}, "change": map[string]any{"action": "rootFolder", "rootFolderId": rf["id"]}}, http.StatusOK)
	job := waitJob(t, w.c, map[string]any{"id": float64(out.JobID)})
	if msg, _ := job["message"].(string); !strings.HasPrefix(msg, "Moved 1 series to ") {
		t.Fatalf("job says %q", msg)
	}
	var folder, file string
	if err := db.QueryRowContext(ctx, `SELECT s.path, mf.path FROM series s, media_files mf WHERE s.id = ? AND mf.id = ?`, id, mf).Scan(&folder, &file); err != nil {
		t.Fatal(err)
	}
	want := path.Join(filepath.ToSlash(tv2), filepath.Base(old))
	if folder != want || file != want+"/Season 01/S01E01.mkv" || !exists(filepath.FromSlash(file)) || exists(old) {
		t.Fatalf("series at %s, episode at %s", folder, file)
	}
}
