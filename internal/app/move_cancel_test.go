package app_test

import (
	"fmt"
	"net/http"
	"path"
	"path/filepath"
	"testing"
	"time"
)

// TestCancelledQueuedMoveLetsGo is item 156 M-4: a move cancelled while
// still queued never ran its handler, so its titles stayed "moving" until a
// restart: the page said "Moving to …", another root folder was refused as
// "Already moving", and the same one answered OK and did nothing. A title
// is moving only while its move's job is queued or running.
func TestCancelledQueuedMoveLetsGo(t *testing.T) {
	w := newMoveWorld(t)
	a, _ := w.filmOnDisk(t, 812001)
	b, bDir := w.filmOnDisk(t, 812002)
	hold := make(chan struct{})
	w.d.set(func(d *moveDisk) { d.hold = hold })
	move := func(id int64) int64 {
		t.Helper()
		res := w.bulk(t, "/api/v1/films/bulk", map[string]any{"ids": []int64{id}, "change": map[string]any{"action": "rootFolder", "rootFolderId": w.root2}}, http.StatusOK)
		if res.JobID == 0 {
			t.Fatalf("no job: %+v", res)
		}
		return res.JobID
	}
	jobA := move(a)
	waitFor(t, "job A to run", 10*time.Second, func() bool {
		var j map[string]any
		w.c.do("GET", fmt.Sprintf("/api/v1/system/jobs/%d", jobA), nil, &j)
		return j["status"] == "running"
	})
	jobB := move(b) // queued behind A: moves run one at a time
	expect(t, w.c.do("POST", fmt.Sprintf("/api/v1/system/jobs/%d/cancel", jobB), nil, nil), http.StatusNoContent)
	close(hold)
	w.d.set(func(d *moveDisk) { d.hold = nil })
	waitJob(t, w.c, map[string]any{"id": float64(jobA)})

	var f map[string]any
	expect(t, w.c.do("GET", fmt.Sprintf("/api/v1/films/%d", b), nil, &f), http.StatusOK)
	if f["movingTo"] != nil {
		t.Fatalf("film B still says it's moving to %v after its move was cancelled", f["movingTo"])
	}
	// Its settings move it again, to the same root folder.
	in := map[string]any{"monitored": true, "profileId": f["profileId"], "minimumAvailability": f["minimumAvailability"], "rootFolderId": w.root2}
	expect(t, w.c.do("PUT", fmt.Sprintf("/api/v1/films/%d", b), in, &f), http.StatusOK)
	want := path.Join(filepath.ToSlash(w.dir2), filepath.Base(bDir))
	waitFor(t, "film B to move", 10*time.Second, func() bool {
		f = map[string]any{}
		w.c.do("GET", fmt.Sprintf("/api/v1/films/%d", b), nil, &f)
		return f["path"] == want && f["movingTo"] == nil
	})
	if exists(bDir) {
		t.Fatal("film B's old folder stayed")
	}
}
