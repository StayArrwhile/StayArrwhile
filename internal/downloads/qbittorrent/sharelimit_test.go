package qbittorrent

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
)

// TestShareLimitRemoval is item 113: qBittorrent's share limit removed
// finished torrents, and their files, 5 minutes into seeding, before
// StayArrwhile had imported them. The client says so when that's set.
func TestShareLimitRemoval(t *testing.T) {
	for _, c := range []struct {
		name  string
		prefs map[string]any
		want  string
	}{
		{"none set", nil, ""},
		{"remove with files after 5 min", map[string]any{"max_seeding_time_enabled": true, "max_seeding_time": 5, "max_ratio_act": 3},
			"removes finished torrents and their files after 5 minutes of seeding"},
		{"remove at ratio 2", map[string]any{"max_ratio_enabled": true, "max_ratio": 2.0, "max_ratio_act": 1},
			"removes finished torrents at a ratio of 2"},
		{"stop at ratio 2", map[string]any{"max_ratio_enabled": true, "max_ratio": 2.0, "max_ratio_act": 0}, ""},
		{"remove, but no limit on", map[string]any{"max_ratio_act": 1}, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			q := testfakes.NewQBit("admin", "pw", t.TempDir())
			t.Cleanup(q.Close)
			q.Configure(func(q *testfakes.QBit) { q.ShareLimit = c.prefs })
			cl := &Client{BaseURL: q.URL, Username: "admin", Password: "pw", HTTP: &http.Client{Timeout: 5 * time.Second}}
			got, err := cl.ShareLimitRemoval(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			if (c.want == "") != (got == "") || !strings.Contains(got, c.want) {
				t.Errorf("ShareLimitRemoval = %q, want %q", got, c.want)
			}
		})
	}
}
