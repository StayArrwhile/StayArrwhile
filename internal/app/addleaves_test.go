package app_test

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/app"
	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
)

// heldTMDB is a fake TMDB that, once armed, holds the first call for one
// path until the test lets it go.
type heldTMDB struct {
	*httptest.Server
	armed   atomic.Bool
	arrived chan struct{}
	release chan struct{}
	once    sync.Once
}

func holdTMDB(t *testing.T, path string) *heldTMDB {
	t.Helper()
	fake := testfakes.NewTMDB(tmdbKey)
	t.Cleanup(fake.Close)
	h := &heldTMDB{arrived: make(chan struct{}, 1), release: make(chan struct{})}
	h.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == path && h.armed.CompareAndSwap(true, false) {
			h.arrived <- struct{}{}
			select {
			case <-h.release:
			case <-r.Context().Done():
				return
			}
		}
		fake.Config.Handler.ServeHTTP(w, r)
	}))
	t.Cleanup(h.Close)
	t.Cleanup(h.letGo) // before Close, which waits for the held call
	return h
}

func (h *heldTMDB) letGo() { h.once.Do(func() { close(h.release) }) }

// An Add on a title's page, followed at once by a reload, is still approved,
// added and searched. The browser cancels the Add's request when the page
// reloads; the browser test that did this found the film never added ("add
// film: context canceled") and so never searched.
func TestAnAddFinishesWhenThePageReloads(t *testing.T) {
	t.Parallel()
	tmdb := holdTMDB(t, "/3/movie/812007")
	w := newFilmWorld(t, nil, func(o *app.Options) { o.TMDBBaseURL = tmdb.URL + "/3" })

	browser, reload := context.WithCancel(context.Background())
	defer reload()
	r := httptest.NewRequest(http.MethodPost, w.h.srv.URL+"/api/v1/requests",
		bytes.NewReader([]byte(`{"kind":"film","tmdbId":812007,"source":"title"}`))).WithContext(browser)
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Origin", w.h.srv.URL)
	for _, c := range w.c.http.Jar.Cookies(mustURL(w.h.srv.URL)) {
		r.AddCookie(c)
	}
	tmdb.armed.Store(true)
	answered := make(chan int, 1)
	go func() {
		rec := httptest.NewRecorder()
		w.h.app.API.Handler().ServeHTTP(rec, r)
		answered <- rec.Code
	}()
	select {
	case <-tmdb.arrived: // the Add is under way, waiting on TMDB
	case code := <-answered:
		t.Fatalf("the Add answered %d before it asked TMDB", code)
	case <-time.After(20 * time.Second):
		t.Fatal("the Add never asked TMDB")
	}
	reload()
	tmdb.letGo()
	<-answered

	waitFor(t, "Wren in the library and searched", 20*time.Second, func() bool {
		var title map[string]any
		w.c.do("GET", "/api/v1/titles/film/812007", nil, &title)
		note, _ := title["searchNote"].(string)
		return title["inLibrary"] == true && note != ""
	})
}
