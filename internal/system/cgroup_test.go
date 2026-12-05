package system

import (
	"os"
	"path/filepath"
	"testing"
)

// writeCgroup writes fake cgroup v2 files (item 123).
func writeCgroup(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// TestReadUsageFromCgroup is item 123: the gauge read memory.current, which
// counts the page cache, so a container using 83 MB showed "511 MB · 100%
// of the 512 MB limit". The anonymous memory is read apart, and so are the
// out-of-memory kills since the container started.
func TestReadUsageFromCgroup(t *testing.T) {
	for _, c := range []struct {
		name                   string
		files                  map[string]string
		mem, limit, anon, ooms int64
	}{
		{"a full page cache", map[string]string{
			"memory.current": "535822336\n", "memory.max": "536870912\n",
			"memory.stat":   "anon 87031808\nfile 410517504\nkernel 9437184\n",
			"memory.events": "low 0\nhigh 0\nmax 3\noom 0\noom_kill 0\noom_group_kill 0\n",
		}, 535822336, 536870912, 87031808, 0},
		{"out of memory twice", map[string]string{
			"memory.current": "536000000\n", "memory.max": "536870912\n",
			"memory.stat":   "file 1000\nanon 520000000\n",
			"memory.events": "low 0\nhigh 0\nmax 40\noom 2\noom_kill 2\noom_group_kill 0\n",
		}, 536000000, 536870912, 520000000, 2},
		{"no limit, no events file", map[string]string{
			"memory.current": "100\n", "memory.max": "max\n", "memory.stat": "anon 50\n",
		}, 100, 0, 50, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			u := ReadUsageFrom(writeCgroup(t, c.files))
			if u.MemoryBytes != c.mem || u.MemoryLimitBytes != c.limit || u.AnonBytes != c.anon || u.OOMKills != c.ooms {
				t.Fatalf("usage = %+v", u)
			}
		})
	}
	// Outside a container: the Go runtime's numbers, no kills.
	if u := ReadUsageFrom(t.TempDir()); u.MemoryBytes != u.GoSysBytes || u.OOMKills != 0 || u.AnonBytes != 0 {
		t.Fatalf("outside a container = %+v", u)
	}
}
