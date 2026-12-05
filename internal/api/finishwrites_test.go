package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/auth"
)

// Every request that changes something runs to its end when the browser
// goes away (a reload cancels its requests), and stops when StayArrwhile
// stops. A read still stops with the browser. The class: every method the
// server takes, through the same wrapper every mounted API sits behind.
func TestAChangeFinishesWhenTheBrowserLeaves(t *testing.T) {
	t.Parallel()
	s := &Server{}
	for _, m := range []string{http.MethodGet, http.MethodHead, http.MethodOptions,
		http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete} {
		t.Run(m, func(t *testing.T) {
			t.Parallel()
			life, stop := context.WithCancel(context.Background())
			defer stop()
			// As net/http builds it: the server's base context, then the
			// connection's and the request's, which end when the browser leaves.
			browser, leave := context.WithCancel(Lifetime(life))
			defer leave()
			who := auth.Principal{}
			r := httptest.NewRequest(m, "/api/v1/requests", nil).WithContext(withPrincipal(browser, who))

			got := make(chan context.Context, 1)
			done := make(chan struct{})
			h := s.finishWrites(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
				got <- r.Context()
				<-done
			}))
			go func() {
				h.ServeHTTP(httptest.NewRecorder(), r)
			}()
			defer close(done)
			ctx := <-got
			if _, ok := ctx.Value(principalKey).(auth.Principal); !ok {
				t.Fatal("the request's values were lost")
			}

			leave() // the page reloads
			if !changes(m) {
				if ctx.Err() == nil {
					t.Fatal("a read kept running after the browser left")
				}
				return
			}
			if ctx.Err() != nil {
				t.Fatal("a change was cut short because the browser left")
			}
			stop() // StayArrwhile stops
			select {
			case <-ctx.Done():
			case <-time.After(10 * time.Second):
				t.Fatal("a change kept running after StayArrwhile stopped")
			}
		})
	}
}
