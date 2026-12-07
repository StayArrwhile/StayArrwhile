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

// Found on disk's "move it into a folder of its own" onto a name that is
// taken (after the scan, before the Add): the refusal reaches the person in
// plain words, the film it added a moment before is taken out again, and
// both files stay where they are.
func TestFoundMoveOntoATakenNameSaysSo(t *testing.T) {
	w := newFilmWorld(t, northlightReleases, nil)
	films := filepath.Join(w.media, "films")
	loose := filepath.Join(films, "Northlight.2024.2160p.WEB-DL.DDP5.1.H.265-FLUX.mkv")
	writeFile(t, loose, 4096)
	runJob(t, w.c, "disk_scan")
	var fl foundList
	expect(t, w.c.do("GET", "/api/v1/library/found", nil, &fl), http.StatusOK)
	if len(fl.Items) != 1 {
		t.Fatalf("found: %+v", fl)
	}
	theirs := filepath.Join(films, "Northlight (2024)", "Northlight (2024) [WEBDL-2160p].mkv")
	writeFile(t, theirs, 7)
	var prob map[string]any
	status := w.c.do("POST", "/api/v1/library/found/"+jsonNum(float64(fl.Items[0].ID))+"/add", map[string]any{"moveIntoFolder": true}, &prob)
	if status.StatusCode != http.StatusConflict || prob["title"] != "A file is in the way" || !strings.Contains(jsonText(prob), "exists already") {
		t.Errorf("add onto a taken name: %d %s", status.StatusCode, jsonText(prob))
	}
	if st, err := os.Stat(theirs); err != nil || st.Size() != 7 {
		t.Errorf("the file in the way: %v %v", st, err)
	}
	if st, err := os.Stat(loose); err != nil || st.Size() != 4096 {
		t.Errorf("the loose file: %v %v", st, err)
	}
	var list struct{ Items []map[string]any }
	expect(t, w.c.do("GET", "/api/v1/films", nil, &list), http.StatusOK)
	for _, f := range list.Items {
		if f["title"] == "Northlight" {
			t.Errorf("the film stayed added: %v", f)
		}
	}
	var after foundList
	expect(t, w.c.do("GET", "/api/v1/library/found", nil, &after), http.StatusOK)
	if len(after.Items) != 1 {
		t.Errorf("Found on disk lists %d after the refusal", len(after.Items))
	}
}
