package app_test

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A title folder's move checks that nothing of that name is at the
// destination, then renames it there. A folder that arrived in between
// was replaced when it was empty (a rename may replace an empty folder).
// Now the move refuses: the film stays where it was, the folder that
// arrived stays as it is, and the job says the files stay.
func TestAMoveNeverReplacesAFolderThatArrived(t *testing.T) {
	w := newMoveWorld(t)
	id, old := w.filmOnDisk(t, 812001)
	hold, reached := make(chan struct{}), make(chan struct{}, 1)
	w.d.set(func(d *moveDisk) { d.hold, d.reached = hold, reached })
	res := w.bulk(t, "/api/v1/films/bulk", map[string]any{"ids": []int64{id}, "change": map[string]any{"action": "rootFolder", "rootFolderId": w.root2}}, http.StatusOK)
	if res.JobID == 0 {
		t.Fatalf("no job: %+v", res)
	}
	select {
	case <-reached: // checked, and about to rename
	case <-time.After(10 * time.Second):
		t.Fatal("the move never reached its rename")
	}
	arrived := filepath.Join(w.dir2, filepath.Base(old))
	if err := os.MkdirAll(arrived, 0o755); err != nil {
		t.Fatal(err)
	}
	close(hold)
	w.d.set(func(d *moveDisk) { d.hold = nil })
	job := waitJob(t, w.c, map[string]any{"id": float64(res.JobID)})
	if msg, _ := job["message"].(string); !strings.Contains(msg, "stay in") {
		t.Errorf("job says %q", msg)
	}
	folder, root, video, _ := w.where(t, id)
	if folder != filepath.ToSlash(old) || root == w.root2 || !exists(filepath.FromSlash(video)) {
		t.Errorf("the film moved: %s (root %d)", folder, root)
	}
	if entries, err := os.ReadDir(arrived); err != nil || len(entries) != 0 {
		t.Errorf("the folder that arrived: %v %v", entries, err)
	}
}
