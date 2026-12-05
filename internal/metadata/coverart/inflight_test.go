package coverart

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

// TestWaiterGetsTheRealOutcome is audit R4-9 (field notes item 128): a
// fetch that found the same cover already being fetched waited for it, and
// when that one failed for any reason (a 502, a cancelled request) said
// "no cover", which was stored for good. A waiter now gets what the fetch
// met; after a cancelled one it tries itself.
func TestWaiterGetsTheRealOutcome(t *testing.T) {
	id := "00000000-0000-4000-8000-000000000101"
	for _, c := range []struct {
		name    string
		fail    func(w http.ResponseWriter, r *http.Request)
		ownerCx func() (context.Context, context.CancelFunc)
		want    func(err error) bool
	}{
		{"a 502", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusBadGateway) },
			func() (context.Context, context.CancelFunc) { return context.WithCancel(context.Background()) },
			func(err error) bool { return err != nil && !errors.Is(err, ErrNoCover) }},
		{"a cancelled request", func(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() },
			nil, // cancelled while the server holds it
			func(err error) bool { return err == nil }},
	} {
		t.Run(c.name, func(t *testing.T) {
			var n atomic.Int32
			arrived := make(chan struct{}, 4)
			release := make(chan struct{})
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				k := n.Add(1)
				arrived <- struct{}{}
				if k == 1 {
					<-release
					c.fail(w, r)
					return
				}
				w.Header().Set("Content-Type", "image/png")
				_, _ = w.Write([]byte("\x89PNG\r\n\x1a\nfake"))
			}))
			defer srv.Close()
			cache := New(t.TempDir(), srv.URL)
			waiting := make(chan struct{}, 1)
			cache.waiting = func() { waiting <- struct{}{} }
			ownerCtx, cancel := context.WithCancel(context.Background())
			if c.ownerCx != nil {
				ownerCtx, cancel = c.ownerCx()
			}
			defer cancel()
			first := make(chan error, 1)
			go func() { _, err := cache.Fetch(ownerCtx, id, "250"); first <- err }()
			<-arrived
			second := make(chan error, 1)
			go func() { _, err := cache.Fetch(context.Background(), id, "250"); second <- err }()
			<-waiting // the second fetch is waiting for the first
			if c.ownerCx == nil {
				cancel()
			}
			close(release)
			<-first
			if err := <-second; !c.want(err) {
				t.Errorf("the waiter got %v", err)
			}
		})
	}
}
