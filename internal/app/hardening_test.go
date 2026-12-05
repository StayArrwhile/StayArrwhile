package app_test

import (
	"bufio"
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/app"
	"github.com/stayarrwhile/stayarrwhile/internal/events"
	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
)

// TestRemoveDuringImportStaysRemoved (v0.2.3, hardening D4): the importer
// wrote the import's outcome whatever the download's status had become, so
// a download a person removed while its files were being placed came back
// (as imported, blocked, or waiting to retry). Now a Remove stands: the
// import that was already placing files finishes, the film keeps its file,
// and the download stays removed.
func TestRemoveDuringImportStaysRemoved(t *testing.T) {
	inImport, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	w := newFilmWorld(t, northlightReleases[:1], func(o *app.Options) {
		o.Link = func(string, string) error {
			// The import has claimed the download and is placing the file.
			once.Do(func() { close(inImport) })
			<-release
			return errors.New("hardlinks are off in this test")
		}
	})
	t.Parallel()
	t.Cleanup(func() { once.Do(func() {}); closeOnce(release) })

	var film map[string]any
	expect(t, w.c.do("POST", "/api/v1/films", map[string]any{"tmdbId": 812001, "profileId": w.profiles["Any"], "monitored": true, "search": true}, &film), http.StatusCreated)
	id := jsonNum(film["id"].(float64))
	select {
	case <-inImport:
	case <-time.After(60 * time.Second):
		t.Fatalf("the import never started\n%s", filterLogs(w.h.logs))
	}
	var q struct {
		Items, Recent []struct {
			ID     int64
			Status string
		}
	}
	expect(t, w.c.do("GET", "/api/v1/queue", nil, &q), http.StatusOK)
	if len(q.Items) != 1 || q.Items[0].Status != "importing" {
		t.Fatalf("queue while importing = %+v", q.Items)
	}
	// The person removes it from Activity (leaving the torrent alone, so the
	// import can still read the file).
	expect(t, w.c.do("DELETE", "/api/v1/queue/"+jsonNum(float64(q.Items[0].ID))+"?removeFromClient=false", nil, nil), http.StatusNoContent)
	closeOnce(release)

	waitFor(t, "the import that was under way to finish", 60*time.Second, func() bool {
		w.c.do("GET", "/api/v1/films/"+id, nil, &film)
		return film["state"] == "ondisk"
	})
	expect(t, w.c.do("GET", "/api/v1/queue", nil, &q), http.StatusOK)
	if len(q.Items) != 0 {
		t.Errorf("the removed download is back in the queue: %+v", q.Items)
	}
	if len(q.Recent) != 1 || q.Recent[0].Status != "removed" {
		t.Errorf("recent = %+v, want the download still removed", q.Recent)
	}
}

var closeMu sync.Mutex

// closeOnce closes c unless it is closed already.
func closeOnce(c chan struct{}) {
	closeMu.Lock()
	defer closeMu.Unlock()
	select {
	case <-c:
	default:
		close(c)
	}
}

// TestTwoSearchesGrabOnce (v0.2.3, hardening G1): "is this already
// downloading?" was asked, then the release was fetched, sent to the client
// and recorded. With three search workers, an RSS sync and a search for the
// same film could both see an empty queue and both grab: two downloads for
// one film. Evaluate-and-grab now takes turns per item, so the second
// search sees the first one's download.
func TestTwoSearchesGrabOnce(t *testing.T) {
	rels := []testfakes.Release{
		{Title: "Northlight.2024.1080p.BluRay.x264-SPARKS", Size: 12 << 30, Age: 72 * time.Hour, Seeders: 90, TMDbID: 812001},
		{Title: "Northlight.2024.1080p.BluRay.x264-GECKOS", Size: 11 << 30, Age: 70 * time.Hour, Seeders: 80, TMDbID: 812001},
	}
	w := newFilmWorld(t, rels, nil)
	t.Parallel()
	w.torznab.Hide(map[int]bool{1: true}) // only SPARKS is listed

	// Hold the first grab between its queue check and its record, where a
	// slow indexer or client holds it on a real install.
	fetching, release := make(chan struct{}), make(chan struct{})
	t.Cleanup(func() { closeOnce(release) })
	var first sync.Once
	fetch := w.h.app.Downloads.FetchRelease
	w.h.app.Downloads.FetchRelease = func(ctx context.Context, indexerID int64, link string) ([]byte, string, string, error) {
		held := false
		first.Do(func() { held = true })
		if held {
			close(fetching)
			<-release
		}
		return fetch(ctx, indexerID, link)
	}

	var film map[string]any
	expect(t, w.c.do("POST", "/api/v1/films", map[string]any{"tmdbId": 812001, "profileId": w.profiles["Any"], "monitored": true, "search": false}, &film), http.StatusCreated)
	id := int64(film["id"].(float64))
	ctx := context.Background()
	done1, done2 := make(chan error, 1), make(chan error, 1)
	go func() { _, err := w.h.app.Acquire.Auto(ctx, id); done1 <- err }()
	select {
	case <-fetching:
	case <-time.After(30 * time.Second):
		t.Fatalf("the first search never grabbed\n%s", filterLogs(w.h.logs))
	}
	// A second search for the same film, which finds another release of the
	// same quality (as an RSS sync does when a new one is posted).
	w.torznab.Hide(map[int]bool{0: true})
	go func() { _, err := w.h.app.Acquire.Auto(ctx, id); done2 <- err }()
	// Without the fix the second search finishes here, having grabbed too.
	// With it, it is waiting its turn, and this wait just runs out.
	second := false
	select {
	case err := <-done2:
		second = true
		if err != nil {
			t.Logf("second search: %v", err)
		}
	case <-time.After(time.Second):
	}
	closeOnce(release)
	if err := <-done1; err != nil {
		t.Fatalf("first search: %v", err)
	}
	if !second {
		if err := <-done2; err != nil {
			t.Fatalf("second search: %v", err)
		}
	}
	if got := w.qbit.Added(); len(got) != 1 {
		t.Errorf("two searches for one film sent %d releases to the client, want 1: %v", len(got), got)
	}
	var n int
	if err := w.h.app.DB.SQL.QueryRow("SELECT COUNT(*) FROM downloads").Scan(&n); err != nil || n != 1 {
		t.Errorf("downloads recorded = %d (%v), want 1", n, err)
	}
}

// TestSameRequestSentAtOnce (v0.2.3, hardening R6): "has anyone asked for
// this already?" and the quota were checked, then the request was saved,
// with nothing holding the two together. The same request sent twice at the
// same moment (a double tap, or the watchlist sync beside the web page)
// could be saved twice and count twice against the quota.
func TestSameRequestSentAtOnce(t *testing.T) {
	hw := newHouseholdWorld(t)
	sam, _ := hw.member(t, "Sam", "member", "")
	const n = 12
	codes := make([]int, n)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := range codes {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			codes[i] = sam.do("POST", "/api/v1/requests", map[string]any{"kind": "film", "tmdbId": 812010}, nil).StatusCode
		}()
	}
	close(start)
	wg.Wait()
	created := 0
	for _, c := range codes {
		switch c {
		case http.StatusCreated:
			created++
		case http.StatusConflict: // "You already asked"
		default:
			t.Errorf("answer %d, want 201 or 409 (all: %v)", c, codes)
		}
	}
	var rows int
	if err := hw.h.app.DB.SQL.QueryRow("SELECT COUNT(*) FROM requests WHERE kind = 'film' AND tmdb_id = 812010").Scan(&rows); err != nil {
		t.Fatal(err)
	}
	if created != 1 || rows != 1 {
		t.Errorf("%d of %d identical requests were saved (%d rows), want 1: %v", created, n, rows, codes)
	}
}

// TestSlowBrowserIsToldToResync (v0.2.3, hardening E6): a browser stream
// that can't keep up loses events (the bus never waits for a subscriber).
// It wasn't told, so the page showed old state until something else made
// it refetch. Now the stream gets one "resync" event in their place.
func TestSlowBrowserIsToldToResync(t *testing.T) {
	h := boot(t, t.TempDir())
	c := h.client()
	createOwner(t, c)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", h.srv.URL+"/api/v1/events", nil)
	resp, err := c.http.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	if !sc.Scan() || !strings.HasPrefix(sc.Text(), "retry:") {
		t.Fatalf("stream opened with %q", sc.Text())
	}
	// Far more events than the stream's buffer holds, faster than any
	// stream can be written.
	const flood = 20000
	for i := 0; i < flood; i++ {
		h.app.Bus.Publish("test.flood", events.Admins, i)
	}
	h.app.Bus.Publish("test.last", events.Admins, nil) // one more, so a quiet stream wakes
	got, resync := 0, false
	for sc.Scan() {
		line := sc.Text()
		if line == "event: test.flood" {
			got++
		}
		if line == "event: resync" {
			resync = true
			break
		}
	}
	if got == flood {
		t.Skip("this stream kept up with every event; nothing was dropped to resync for")
	}
	if !resync {
		t.Fatalf("the stream missed %d of %d events and was never told to resync", flood-got, flood)
	}
}

// TestGrabbingWhatIsAlreadyDownloadingSaysSo (v0.2.3): a release grabbed by
// hand a moment after something else grabbed it (an upgrade search, another
// tab) was answered 502 "Couldn't grab the release … Check the download
// client under Settings · Connections". Nothing was wrong with the client.
// It now answers 409 "Already downloading".
func TestGrabbingWhatIsAlreadyDownloadingSaysSo(t *testing.T) {
	w := newFilmWorld(t, northlightReleases[:1], nil)
	t.Parallel()
	var film map[string]any
	expect(t, w.c.do("POST", "/api/v1/films", map[string]any{"tmdbId": 812001, "profileId": w.profiles["Any"], "monitored": true, "search": false}, &film), http.StatusCreated)
	id := jsonNum(film["id"].(float64))
	expect(t, w.c.do("GET", "/api/v1/films/"+id+"/releases", nil, nil), http.StatusOK)
	grab := map[string]any{"guid": w.torznab.URL + "/details/0"}
	expect(t, w.c.do("POST", "/api/v1/films/"+id+"/releases/grab", grab, nil), http.StatusCreated)
	var p map[string]any
	expect(t, w.c.do("POST", "/api/v1/films/"+id+"/releases/grab", grab, &p), http.StatusConflict)
	if p["title"] != "Already downloading" || p["fix"] != "See it in Activity." {
		t.Errorf("problem = %v", p)
	}
}

// TestSchedulesWaitForTheTest: in these tests the schedules run only when a
// test runs them. By themselves they would first run a minute after the app
// started, and a test's app can be older than that before its body begins
// (it waits its turn after t.Parallel): an RSS sync or an upgrade search
// then grabbed in the middle of a test's own steps. That is how
// TestCrossDeviceImportAndRecycle failed under the stress run (v0.2.3).
func TestSchedulesWaitForTheTest(t *testing.T) {
	h := boot(t, t.TempDir())
	c := h.client()
	createOwner(t, c)
	var list []struct {
		Kind    string
		Manual  bool
		NextRun int64
	}
	expect(t, c.do("GET", "/api/v1/system/schedules", nil, &list), http.StatusOK)
	soon := time.Now().Add(24 * time.Hour).UnixMilli()
	for _, s := range list {
		if !s.Manual && s.NextRun < soon && (s.Kind == "rss_sync" || s.Kind == "missing_search" || s.Kind == "upgrade_search") {
			t.Errorf("%s would run by itself at %s, during a test", s.Kind, time.UnixMilli(s.NextRun).Format(time.RFC3339))
		}
	}
}
