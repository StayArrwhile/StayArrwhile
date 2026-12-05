package cardigann

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/httpx"
	"github.com/stayarrwhile/stayarrwhile/internal/indexers/newznab"
)

// Field notes item 132, R8-2: a definition's requestDelay (TorrentLeech's
// 4.1 s, say) was kept only between the pages of one search, so separate
// searches, logins and downloads went out about a second apart. It now
// spaces every request to the site. (The delay is scaled down here, with a
// faster default limiter, so the test is quick; the gaps are lower bounds
// the limiter guarantees.) The gaps are timed as the client sends each
// request, which is what the limiter spaces: timed as they reach the site,
// the first one's new connection (slow under the race detector) made the
// next look early, 282 ms after it in CI.
func TestRequestDelayHoldsAcrossSearches(t *testing.T) {
	d := loadDef(t, "lantern")
	d.RequestDelay = 0.3
	var mu sync.Mutex
	var at []time.Time
	s := newSite(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/search/northlight/"), r.URL.Path == "/latest/":
			htmlOut(w, fixture(t, "lantern", "search.html"))
		default:
			htmlOut(w, fixture(t, "lantern", "empty.html"))
		}
	})
	e := engineFor(t, d, s, map[string]string{"sort": "seeders"})
	e.Limiter, e.LimitKey = httpx.NewLimiter(20, 2), "ix:1"
	e.http.Transport = sentAt(func() {
		mu.Lock()
		at = append(at, time.Now())
		mu.Unlock()
	})
	for i := 0; i < 3; i++ {
		if _, err := e.Search(context.Background(), newznab.Query{Type: "search", Q: "northlight"}); err != nil {
			t.Fatal(err)
		}
	}
	mu.Lock()
	defer mu.Unlock()
	if len(at) < 3 {
		t.Fatalf("only %d requests", len(at))
	}
	for i := 1; i < len(at); i++ {
		if gap := at[i].Sub(at[i-1]); gap < 290*time.Millisecond {
			t.Errorf("request %d sent %s after the previous one; the definition asks for 0.3s", i+1, gap.Round(time.Millisecond))
		}
	}
}

// sentAt is http.DefaultTransport calling sent as each request leaves,
// before its connection is made.
type sentAt func()

func (f sentAt) RoundTrip(r *http.Request) (*http.Response, error) {
	f()
	return http.DefaultTransport.RoundTrip(r)
}
