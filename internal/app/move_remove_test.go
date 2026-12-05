package app_test

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"

	"github.com/stayarrwhile/stayarrwhile/internal/app"
	"github.com/stayarrwhile/stayarrwhile/internal/bulk"
)

// TestRemovingAMovingTitle is item 156 M-3, over its class (rule 8): every
// way a title leaves the library while its folder is copied to another
// disk. Removing a film mid-copy recycled its video under the copy, the
// copy then landed untracked in the new root (Found on disk offered it
// back), and with "keep files" the kept files were moved away anyway. Now
// a removal waits for the title's turn, which the move holds: the API says
// it's being moved (409), a bulk removal leaves it in the library and
// says so, and nothing is touched. And if a title goes some other way
// during the copy, the move removes the copy it made, counts it as no
// longer in the library, and leaves the old folder as it was.
func TestRemovingAMovingTitle(t *testing.T) {
	copied := make(chan struct{}, 1)
	// One token lets one copy finish; closed at the end, it lets any go.
	release := make(chan struct{}, 2)
	disk := bulk.Disk{
		Rename: func(from, to string) error {
			if !strings.HasPrefix(filepath.Base(from), ".stayarrwhile-moving-") {
				return &os.LinkError{Op: "rename", Old: from, New: to, Err: syscall.EXDEV}
			}
			return os.Rename(from, to)
		},
		CopyFile: func(ctx context.Context, from, to string, wrote func(int64)) error {
			err := bulk.CopyFile(ctx, from, to, wrote)
			if strings.HasSuffix(from, ".mkv") {
				copied <- struct{}{}
				<-release
			}
			return err
		},
		SameDisk:  func(string, string) bool { return false },
		FreeSpace: func(string) (int64, error) { return 2 << 40, nil },
	}
	fw := newFilmWorld(t, nil, func(o *app.Options) { o.MoveDisk = disk })
	var once sync.Once
	t.Cleanup(func() { once.Do(func() { close(release) }) })
	letGo := func() { release <- struct{}{} }
	dir2 := filepath.Join(fw.media, "films2")
	var rf map[string]any
	expect(t, fw.c.do("POST", "/api/v1/root-folders", map[string]any{"kind": "film", "path": dir2, "createMissing": true}, &rf), http.StatusCreated)
	w := &moveWorld{filmWorld: fw, d: &moveDisk{}, root2: int64(rf["id"].(float64)), dir2: dir2}
	inLibrary := func(id int64) bool {
		var n int
		_ = w.h.app.DB.SQL.QueryRow(`SELECT count(*) FROM films WHERE id = ?`, id).Scan(&n)
		return n == 1
	}
	move := func(id int64) bulkResult {
		return w.bulk(t, "/api/v1/films/bulk", map[string]any{"ids": []int64{id}, "change": map[string]any{"action": "rootFolder", "rootFolderId": w.root2}}, http.StatusOK)
	}

	// While its folder copies, the film can't be removed, files or not.
	id, old := w.filmOnDisk(t, 812001)
	base := filepath.Base(old)
	out := move(id)
	<-copied
	resp := w.c.do("DELETE", fmt.Sprintf("/api/v1/films/%d?deleteFiles=true", id), nil, nil)
	if b, _ := lastBody.Load().(string); resp.StatusCode != http.StatusConflict || !strings.Contains(b, "being moved") {
		t.Errorf("DELETE during the copy: %d %s", resp.StatusCode, b)
	}
	del := w.bulk(t, "/api/v1/films/bulk", map[string]any{"ids": []int64{id}, "change": map[string]any{"action": "delete"}}, http.StatusOK)
	job := waitJob(t, w.c, map[string]any{"id": float64(del.JobID)})
	if msg, _ := job["message"].(string); !strings.Contains(msg, "couldn't be") {
		t.Errorf("a bulk removal during the copy: %q", msg)
	}
	if !inLibrary(id) || !exists(filepath.Join(old, base+".mkv")) {
		t.Fatalf("the film or its video went during its move")
	}
	letGo()
	job = waitJob(t, w.c, map[string]any{"id": float64(out.JobID)})
	if msg, _ := job["message"].(string); !strings.HasPrefix(msg, "Moved 1 film") {
		t.Fatalf("the move: %q", msg)
	}
	// Once there, it is removed as ever.
	expect(t, w.c.do("DELETE", fmt.Sprintf("/api/v1/films/%d", id), nil, nil), http.StatusNoContent)

	// A film that leaves the library some other way during its copy: the
	// copy goes, it counts as gone, and its old folder stays as it was.
	other, otherOld := w.filmOnDisk(t, 812002)
	otherBase := filepath.Base(otherOld)
	out = move(other)
	<-copied
	if _, err := w.h.app.Films.Delete(context.Background(), other); err != nil {
		t.Fatal(err)
	}
	letGo()
	job = waitJob(t, w.c, map[string]any{"id": float64(out.JobID)})
	if msg, _ := job["message"].(string); !strings.Contains(msg, "1 no longer in the library") || strings.HasPrefix(msg, "Moved 1") {
		t.Errorf("a film removed during its copy: %q", msg)
	}
	if exists(filepath.Join(dir2, otherBase)) {
		t.Errorf("the removed film's copy was left in the new root: %s", filepath.Join(dir2, otherBase))
	}
	if !exists(filepath.Join(otherOld, otherBase+".mkv")) || !exists(filepath.Join(otherOld, "poster.jpg")) {
		t.Errorf("the removed film's own files were touched in %s", otherOld)
	}
}
