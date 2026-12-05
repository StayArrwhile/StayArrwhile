package app_test

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	hc "github.com/stayarrwhile/stayarrwhile/internal/health"
	"github.com/stayarrwhile/stayarrwhile/internal/jobs"
)

// TestOffsiteBackups is F21 (v0.2.2): the owner picks a second folder in
// System · Backups; each scheduled backup is copied there (newest N kept),
// System lists the copies, one can be brought back to restore, and Health
// warns in plain words when a copy fails. The backup itself never fails
// because of the copy.
func TestOffsiteBackups(t *testing.T) {
	h := boot(t, t.TempDir())
	c := h.client()
	createOwner(t, c)
	ctx := context.Background()
	share := filepath.Join(t.TempDir(), "PLEX", "Media")
	dir := filepath.Join(share, "_backups", "stayarrwhile")
	base := map[string]any{"backupKeep": 14, "updateCheck": false, "updateUrl": ""}
	put := func(extra map[string]any, want int) map[string]any {
		t.Helper()
		body := map[string]any{}
		for k, v := range base {
			body[k] = v
		}
		for k, v := range extra {
			body[k] = v
		}
		var out map[string]any
		expect(t, c.do("PUT", "/api/v1/system/settings", body, &out), want)
		return out
	}
	// Defaults: off, keep 14.
	var ss map[string]any
	expect(t, c.do("GET", "/api/v1/system/settings", nil, &ss), http.StatusOK)
	if ss["offsiteMode"] != "off" || ss["offsiteKeep"].(float64) != 14 {
		t.Fatalf("defaults = %v", ss)
	}
	// Refused in words: no folder, a relative one, a dot folder, one that
	// can't be written (a file is in the way).
	blocker := filepath.Join(t.TempDir(), "a-file")
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []map[string]any{
		{"offsiteMode": "automatic", "offsiteDir": ""},
		{"offsiteMode": "automatic", "offsiteDir": "backups/here"},
		{"offsiteMode": "automatic", "offsiteDir": filepath.Join(share, ".backups")},
		{"offsiteMode": "automatic", "offsiteDir": filepath.Join(blocker, "inside")},
		{"offsiteMode": "sometimes", "offsiteDir": dir},
		// The backup folder itself, or a folder inside it.
		{"offsiteMode": "automatic", "offsiteDir": h.app.Backups.Dir},
		{"offsiteMode": "automatic", "offsiteDir": filepath.Join(h.app.Backups.Dir, "copies")},
	} {
		prob := put(bad, http.StatusUnprocessableEntity)
		if !strings.Contains(strings.ToLower(jsonString(prob)), "offsite") {
			t.Errorf("%v: problem %v", bad, prob)
		}
	}
	// Leaving the fields out keeps them (older clients).
	put(map[string]any{"offsiteMode": "automatic", "offsiteDir": dir, "offsiteKeep": 2}, http.StatusOK)
	if ss = put(nil, http.StatusOK); ss["offsiteMode"] != "automatic" || ss["offsiteDir"] != dir || ss["offsiteKeep"].(float64) != 2 {
		t.Fatalf("after a save without the fields: %v", ss)
	}
	offsiteCheck := func() hc.Check {
		for _, ch := range h.app.Health.Checks(ctx) {
			if ch.ID == "backups-offsite" {
				return ch
			}
		}
		return hc.Check{}
	}
	if ch := offsiteCheck(); ch.Tone != hc.OK || !strings.Contains(ch.State, "Waiting") {
		t.Errorf("before any copy: %+v", ch)
	}
	scheduled := func() map[string]any {
		t.Helper()
		v, _, err := h.app.Jobs.Enqueue(ctx, "backup", nil, jobs.EnqueueOptions{Trigger: jobs.TriggerSchedule})
		if err != nil {
			t.Fatal(err)
		}
		var j map[string]any
		waitFor(t, "the scheduled backup", 30*time.Second, func() bool {
			c.do("GET", "/api/v1/system/jobs/"+jsonNum(float64(v.ID)), nil, &j)
			return j["status"] == "done" || j["status"] == "failed"
		})
		return j
	}
	for i := 0; i < 3; i++ {
		if j := scheduled(); j["status"] != "done" || !strings.Contains(j["message"].(string), "copied off-site") {
			t.Fatalf("backup %d: %v", i, j)
		}
		time.Sleep(1100 * time.Millisecond) // a new file name each second
	}
	var list struct {
		Offsite struct {
			Mode, Dir string
			Keep      int
			Last      struct {
				Ok   bool
				Name string
			}
			Items []struct{ Name, Kind string }
		}
	}
	expect(t, c.do("GET", "/api/v1/system/backups", nil, &list), http.StatusOK)
	o := list.Offsite
	if o.Mode != "automatic" || o.Dir != dir || o.Keep != 2 || !o.Last.Ok || len(o.Items) != 2 || o.Items[0].Name != o.Last.Name {
		t.Fatalf("off-site = %+v", o)
	}
	if ch := offsiteCheck(); ch.Tone != hc.OK || !strings.HasPrefix(ch.State, "●") {
		t.Errorf("after copies: %+v", ch)
	}
	// Bring one back to restore: it lands in the backup folder, checked.
	var fetched struct{ Name, Kind string }
	expect(t, c.do("POST", "/api/v1/system/backups/offsite/"+o.Items[1].Name+"/fetch", nil, &fetched), http.StatusCreated)
	if fetched.Kind != "uploaded" {
		t.Errorf("fetched = %+v", fetched)
	}
	expect(t, c.do("POST", "/api/v1/system/backups/offsite/..%2Fsecret.key/fetch", nil, nil), http.StatusNotFound)

	// The share goes away (a file where the folder was): the backup still
	// succeeds, the copy fails, and Health says so in words.
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dir, []byte("not a folder"), 0o600); err != nil {
		t.Fatal(err)
	}
	j := scheduled()
	if j["status"] != "done" || !strings.Contains(j["message"].(string), "off-site copy failed") {
		t.Fatalf("backup with the share gone: %v", j)
	}
	ch := offsiteCheck()
	if ch.Tone != hc.Warn || ch.Title != "The off-site backup copy failed" || !strings.Contains(ch.Detail, "backup itself is safe") || ch.Href == "" {
		t.Errorf("health = %+v", ch)
	}
	// Off: no check, nothing copied.
	put(map[string]any{"offsiteMode": "off"}, http.StatusOK)
	if ch := offsiteCheck(); ch.ID != "" {
		t.Errorf("check while off: %+v", ch)
	}
}
