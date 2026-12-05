package app_test

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stayarrwhile/stayarrwhile/internal/app"
)

// TestOutOfMemoryIsOnHealth is item 123: a full memory gauge is the page
// cache, harmless, and says nothing; the container running out of memory
// does, and System's health says so with what to change.
func TestOutOfMemoryIsOnHealth(t *testing.T) {
	cg := t.TempDir()
	write := func(events string) {
		t.Helper()
		for name, body := range map[string]string{
			"memory.current": "536000000\n", "memory.max": "536870912\n", "memory.stat": "anon 87031808\nfile 448000000\n",
			"memory.events": events,
		} {
			if err := os.WriteFile(filepath.Join(cg, name), []byte(body), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	write("low 0\nhigh 0\nmax 12\noom 0\noom_kill 0\n")
	h := bootWith(t, t.TempDir(), func(o *app.Options) { o.CgroupDir = cg })
	c := h.client()
	createOwner(t, c)
	line := func() *struct{ ID, Title, Detail, Tone, State string } {
		var checks []struct{ ID, Title, Detail, Tone, State string }
		expect(t, c.do("GET", "/api/v1/system/health", nil, &checks), http.StatusOK)
		for _, ch := range checks {
			if ch.ID == "memory-oom" {
				return &ch
			}
		}
		return nil
	}
	if l := line(); l != nil {
		t.Fatalf("a full page cache is on health: %+v", l)
	}
	write("low 0\nhigh 0\nmax 40\noom 2\noom_kill 2\n")
	l := line()
	if l == nil || l.Tone != "error" || l.State != "✕ Out of memory 2 times" || !strings.Contains(l.Detail, "of 512 MB 2 times") ||
		!strings.Contains(l.Detail, "mem_limit in docker-compose.yml") {
		t.Fatalf("out of memory twice = %+v", l)
	}
}
