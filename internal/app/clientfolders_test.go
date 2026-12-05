package app_test

import (
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/stayarrwhile/stayarrwhile/internal/app"
	"github.com/stayarrwhile/stayarrwhile/internal/pathmatch"
	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
)

// TestConnectionsSuggestTheMapping is field notes item 10: qBittorrent on
// Windows saves to C:\…\TORRENTS\COMPLETE (finished) and …\INCOMPLETE
// (in progress), which the container can't see unless the folder is
// mounted and mapped. Settings · Connections reads where the client saves
// and, knowing where the installer mounted that folder
// (STAYARR_DOWNLOADS_SOURCE), suggests the mapping; a folder nobody mounted
// is called out.
func TestConnectionsSuggestTheMapping(t *testing.T) {
	dir := t.TempDir()
	complete := filepath.Join(dir, "downloads")
	if err := os.MkdirAll(complete, 0o755); err != nil {
		t.Fatal(err)
	}
	incomplete := filepath.Join(t.TempDir(), "incomplete")
	const winComplete, winIncomplete = `C:\Users\you\Downloads\TORRENTS\COMPLETE`, `C:\Users\you\Downloads\TORRENTS\INCOMPLETE`
	qbit := testfakes.NewQBit("admin", "qbit-secret-pass", complete)
	t.Cleanup(qbit.Close)
	qbit.Configure(func(q *testfakes.QBit) {
		q.DownloadDir = incomplete
		q.ReportPath = func(d string) string {
			switch d {
			case complete:
				return winComplete
			case incomplete:
				return winIncomplete
			}
			return d
		}
	})
	h := bootWith(t, dir, func(o *app.Options) {
		o.HostPaths = pathmatch.Aliases("C:/Users/you/Downloads/TORRENTS/COMPLETE", filepath.ToSlash(complete))
	})
	c := h.client()
	createOwner(t, c)
	u, _ := url.Parse(qbit.URL)
	port, _ := strconv.Atoi(u.Port())
	var cl map[string]any
	expect(t, c.do("POST", "/api/v1/clients", map[string]any{
		"kind": "qbittorrent", "name": "qBittorrent", "host": u.Hostname(), "port": port, "username": "admin",
		"secret": "qbit-secret-pass", "enabled": true,
	}, &cl), http.StatusCreated)
	id := jsonNum(cl["id"].(float64))

	var rows []struct{ RemotePath, Role, LocalPath, Status, Message string }
	expect(t, c.do("GET", "/api/v1/clients/"+id+"/folders", nil, &rows), http.StatusOK)
	if len(rows) != 2 {
		t.Fatalf("folders = %+v", rows)
	}
	if r := rows[0]; r.Role != "save" || r.RemotePath != winComplete || r.Status != "suggested" || r.LocalPath != filepath.ToSlash(complete) {
		t.Fatalf("save folder = %+v", r)
	}
	if r := rows[1]; r.Role != "incomplete" || r.Status != "unseen" {
		t.Fatalf("incomplete folder = %+v", r)
	}

	// Adding the suggested mapping (typed in another case, as people do)
	// makes it "mapped".
	expect(t, c.do("POST", "/api/v1/remote-path-mappings", map[string]any{
		"host": u.Hostname(), "remotePath": `c:\users\you\downloads\torrents\complete`, "localPath": filepath.ToSlash(complete),
	}, nil), http.StatusCreated)
	expect(t, c.do("GET", "/api/v1/clients/"+id+"/folders", nil, &rows), http.StatusOK)
	if rows[0].Status != "mapped" {
		t.Fatalf("after the mapping = %+v", rows[0])
	}
}

// TestFailedClientTestSaysWhy is field notes item 8: saving a client whose
// connection test fails used to answer "Some fields need attention… Correct
// the highlighted fields", with the reason on the Host field at the top of
// the form, off screen. It is now its own problem with the client's words.
func TestFailedClientTestSaysWhy(t *testing.T) {
	dir := t.TempDir()
	qbit := testfakes.NewQBit("admin", "qbit-secret-pass", t.TempDir())
	t.Cleanup(qbit.Close)
	qbit.Configure(func(q *testfakes.QBit) { q.Login52 = true; q.CookieName = "QBT_SID_8888" })
	h := boot(t, dir)
	c := h.client()
	createOwner(t, c)
	u, _ := url.Parse(qbit.URL)
	port, _ := strconv.Atoi(u.Port())
	var prob struct {
		Title, Detail, Fix string
		Fields             []struct{ Field, Message string }
	}
	expect(t, c.do("POST", "/api/v1/clients", map[string]any{
		"kind": "qbittorrent", "name": "qBittorrent", "host": u.Hostname(), "port": port, "username": "admin",
		"secret": "wrong", "enabled": true,
	}, &prob), http.StatusUnprocessableEntity)
	if prob.Title != "The connection test failed" || !strings.HasPrefix(prob.Detail, "qBittorrent refused") || len(prob.Fields) != 0 {
		t.Fatalf("problem = %+v", prob)
	}

	// One field at fault: the banner's detail is that field's message.
	expect(t, c.do("POST", "/api/v1/clients", map[string]any{
		"kind": "qbittorrent", "name": "qBittorrent", "host": "", "port": port, "secret": "x", "enabled": true,
	}, &prob), http.StatusUnprocessableEntity)
	if len(prob.Fields) != 1 || prob.Detail != prob.Fields[0].Message {
		t.Fatalf("one-field problem = %+v", prob)
	}
}
