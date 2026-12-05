package update

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestNewer(t *testing.T) {
	for _, c := range []struct {
		latest, current string
		want            bool
	}{
		{"v1.0.1", "v1.0.0", true},
		{"1.10.0", "1.9.2", true},
		{"v1.0.0", "v1.0.0", false},
		{"v0.9.0", "v1.0.0", false},
		{"v1.1.0", "v1.1.0-rc.1", true},
		{"v1.1.0-rc.2", "v1.1.0-rc.1", true},
		{"v1.1.0-rc.1", "v1.1.0", false},
		{"v2", "v1.9.9", true},
		{"v1.0.1", "dev", false},
		{"v1.0.1", "f003b9c-dirty", false},
		{"nonsense", "v1.0.0", false},
		// 0.x pre-releases (the first tag is v0.1.0).
		{"v0.2.0", "v0.1.0", true},
		{"v0.1.1", "v0.1.0", true},
		{"v0.10.0", "v0.9.3", true},
		{"v1.0.0", "v0.1.0", true},
		{"v0.1.0", "v0.1.0", false},
		{"v0.1.0", "v0.2.0", false},
		{"v0.1.0", "v0.1.0-rc.1", true},
		// Builds after a tag report `git describe`: at or after that tag,
		// never older than it.
		{"v0.1.0", "v0.1.0-3-g1a2b3c4", false},
		{"v0.1.0", "v0.1.0-dirty", false},
		{"v0.1.0", "v0.1.0-3-g1a2b3c4-dirty", false},
		{"v0.1.1", "v0.1.0-3-g1a2b3c4", true},
		{"v0.2.0", "v0.1.0-12-gdeadbeef-dirty", true},
		{"v0.1.0-rc.2", "v0.1.0-rc.1-4-g1a2b3c4", true},
	} {
		if got := Newer(c.latest, c.current); got != c.want {
			t.Errorf("Newer(%q, %q) = %v, want %v", c.latest, c.current, got, c.want)
		}
	}
}

// TestCheck reads a fake releases address in GitHub's shape and in a list,
// and reports problems in words. Nothing real is contacted.
func TestCheck(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		switch r.URL.Path {
		case "/latest":
			_, _ = w.Write([]byte(`{"tag_name":"v1.2.0","html_url":"https://example.invalid/r/v1.2.0","body":"Line one\nLine two","published_at":"2026-12-01T10:00:00Z"}`))
		case "/list":
			_, _ = w.Write([]byte(`[{"tag_name":"v1.3.0-rc.1","prerelease":true},{"tag_name":"v1.2.1"}]`))
		case "/empty":
			_, _ = w.Write([]byte(`{}`))
		default:
			http.Error(w, "nope", http.StatusNotFound)
		}
	}))
	defer srv.Close()
	c := New("v1.0.0", func() time.Time { return time.UnixMilli(1000) })
	r := c.Check(context.Background(), srv.URL+"/latest")
	if !r.Newer || r.Latest != "v1.2.0" || r.Notes != "Line one\nLine two" || r.Problem != "" || r.Published == 0 {
		t.Fatalf("latest: %+v", r)
	}
	if r = c.Check(context.Background(), srv.URL+"/list"); r.Latest != "v1.2.1" || !r.Newer {
		t.Fatalf("list: %+v", r)
	}
	if r = c.Check(context.Background(), srv.URL+"/empty"); r.Problem == "" || r.Newer {
		t.Fatalf("empty: %+v", r)
	}
	if r = c.Check(context.Background(), srv.URL+"/missing"); r.Problem == "" {
		t.Fatalf("missing: %+v", r)
	}
	if calls != 4 {
		t.Fatalf("%d calls, want one per check", calls)
	}
	if off := c.Off(); off.Enabled || off.Latest != "" || off.Current != "v1.0.0" {
		t.Fatalf("off: %+v", off)
	}
}

// TestRestore is item 100: a result kept from before a restart comes back,
// and whether its latest is newer is worked out for the version running.
func TestRestore(t *testing.T) {
	now := time.Date(2026, 11, 28, 3, 0, 0, 0, time.UTC)
	c := New("v0.4.1", func() time.Time { return now })
	c.Restore(Result{})
	if c.Last().Enabled {
		t.Fatal("a never-checked result was restored")
	}
	c.Restore(Result{Enabled: true, Current: "v0.4.0", Latest: "v0.4.1", Newer: true, CheckedAt: now.UnixMilli()})
	r := c.Last()
	if !r.Enabled || r.Current != "v0.4.1" || r.Newer || r.CheckedAt != now.UnixMilli() {
		t.Fatalf("after an upgrade to the latest: %+v", r)
	}
	// An older kept result never replaces a newer check.
	c.Restore(Result{Enabled: true, Latest: "v0.3.0", CheckedAt: now.Add(-time.Hour).UnixMilli()})
	if c.Last().Latest != "v0.4.1" {
		t.Fatalf("an older result replaced a newer one: %+v", c.Last())
	}
}
