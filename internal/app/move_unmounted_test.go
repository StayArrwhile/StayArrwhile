package app_test

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Item 156 M-1: a title whose folder isn't there but whose files are on
// record (its share isn't mounted) is never pointed at the new root. The
// move used to repoint its file rows without moving anything; the next disk
// scan then found nothing at the new paths, dropped the files as missing,
// and the titles were downloaded again.

// TestMoveFromAnUnmountedFolderMovesNothing: the confirm leaves such a
// title out, a job that finds its folder gone fails it in words, and its
// settings refuse the change; the film and its files' rows keep their paths.
func TestMoveFromAnUnmountedFolderMovesNothing(t *testing.T) {
	w := newMoveWorld(t)
	a, _ := w.filmOnDisk(t, 812001)
	b, bDir := w.filmOnDisk(t, 812002)
	unmount := func(dir string) func() {
		if err := os.Rename(dir, dir+"-off"); err != nil {
			t.Fatal(err)
		}
		return func() {
			if err := os.Rename(dir+"-off", dir); err != nil {
				t.Fatal(err)
			}
		}
	}
	unchanged := func(id int64, dir string) {
		t.Helper()
		folder, root, video, sub := w.where(t, id)
		base := filepath.Base(dir)
		old := filepath.ToSlash(dir)
		if folder != old || root == w.root2 || video != old+"/"+base+".mkv" || sub != old+"/"+base+".en.srt" {
			t.Fatalf("film %d: folder %s root %d video %s sub %s", id, folder, root, video, sub)
		}
	}

	// The confirm: b's folder is gone, so only a moves.
	remount := unmount(bDir)
	plan := w.bulk(t, "/api/v1/films/bulk", map[string]any{"ids": []int64{a, b}, "dryRun": true,
		"change": map[string]any{"action": "rootFolder", "rootFolderId": w.root2}}, http.StatusOK)
	if plan.Changes != 1 || len(plan.Skipped) != 1 || !strings.Contains(plan.Skipped[0].Reason, "isn't there") {
		t.Fatalf("plan = %+v", plan)
	}

	// Its settings refuse the change and say why.
	var f, p map[string]any
	expect(t, w.c.do("GET", fmt.Sprintf("/api/v1/films/%d", b), nil, &f), http.StatusOK)
	in := map[string]any{"monitored": true, "profileId": f["profileId"], "minimumAvailability": f["minimumAvailability"], "rootFolderId": w.root2}
	expect(t, w.c.do("PUT", fmt.Sprintf("/api/v1/films/%d", b), in, &p), http.StatusConflict)
	if p["title"] != "Its folder isn't there" || !strings.Contains(fmt.Sprint(p["fix"]), "mounted") {
		t.Fatalf("problem = %v", p)
	}
	unchanged(b, bDir)
	remount()

	// The job: both are there when it's planned; b's folder goes while a
	// moves, so b fails and keeps its paths.
	hold := make(chan struct{})
	w.d.set(func(d *moveDisk) { d.hold = hold })
	res := w.bulk(t, "/api/v1/films/bulk", map[string]any{"ids": []int64{a, b}, "confirm": "2",
		"change": map[string]any{"action": "rootFolder", "rootFolderId": w.root2}}, http.StatusOK)
	if res.JobID == 0 {
		t.Fatalf("no job: %+v", res)
	}
	unmount(bDir)
	close(hold)
	job := waitJob(t, w.c, map[string]any{"id": float64(res.JobID)})
	msg, _ := job["message"].(string)
	if !strings.HasPrefix(msg, "Moved 1 film to ") || !strings.Contains(msg, "1 couldn't be") || !strings.Contains(msg, "isn't there") {
		t.Fatalf("job says %q", msg)
	}
	unchanged(b, bDir)
	if folder, root, _, _ := w.where(t, a); root != w.root2 || !strings.HasPrefix(folder, filepath.ToSlash(w.dir2)) {
		t.Fatalf("film a at %s", folder)
	}
}
