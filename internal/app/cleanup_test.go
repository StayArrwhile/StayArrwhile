package app_test

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
)

// removeAfterImport turns "Remove after import" on for the world's
// qBittorrent.
func removeAfterImport(t *testing.T, w *filmWorld) {
	t.Helper()
	var clients []map[string]any
	expect(t, w.c.do("GET", "/api/v1/clients", nil, &clients), http.StatusOK)
	c := clients[0]
	in := map[string]any{"removeCompleted": true}
	for _, k := range []string{"kind", "name", "host", "port", "useSsl", "urlBase", "username", "category", "tvCategory", "musicCategory", "priority", "enabled"} {
		in[k] = c[k]
	}
	expect(t, w.c.do("PUT", "/api/v1/clients/"+jsonNum(c["id"].(float64)), in, nil), http.StatusOK)
}

// TestRemoveAfterImportWhenSeedingStops is field notes item 14: a torrent
// still seeding when it is imported is removed, with its files, once the
// client stops seeding it (a ratio or time limit), not skipped for good.
func TestRemoveAfterImportWhenSeedingStops(t *testing.T) {
	t.Parallel()
	w := newFilmWorld(t, northlightReleases[:1], nil)
	removeAfterImport(t, w)
	title := northlightReleases[0].Title

	var film map[string]any
	expect(t, w.c.do("POST", "/api/v1/films", map[string]any{"tmdbId": 812001, "profileId": w.profiles["Any"], "monitored": true, "search": true}, &film), http.StatusCreated)
	id := jsonNum(film["id"].(float64))
	waitFor(t, "the film on disk", 15*time.Second, func() bool {
		w.c.do("GET", "/api/v1/films/"+id, nil, &film)
		return film["state"] == "ondisk"
	})
	lib := filepath.FromSlash(film["file"].(map[string]any)["path"].(string))
	src := filepath.Join(w.downloads, title)

	// Still seeding: it stays in qBittorrent, files and all. Wait for the
	// import to mark it for removal, then for the poller to have looked at
	// it more than once (rather than sleeping and hoping it had). A removed
	// torrent leaves the poller nothing to ask about, so that wait ends
	// when it is gone too, and the check after it says so.
	waitFor(t, "the download to wait for seeding to stop", 15*time.Second, func() bool {
		var cleanup string
		_ = w.h.app.DB.SQL.QueryRow("SELECT cleanup FROM downloads").Scan(&cleanup)
		return cleanup == "waiting"
	})
	looked := w.qbit.InfoCalls()
	waitFor(t, "the poller to look at the seeding torrent again", 15*time.Second, func() bool { return w.qbit.InfoCalls() >= looked+3 || !w.qbit.Has(title) })
	if !w.qbit.Has(title) {
		t.Fatal("removed while still seeding")
	}
	if _, err := os.Stat(src); err != nil {
		t.Fatalf("download files gone while seeding: %v", err)
	}

	// qBittorrent stops seeding (ratio reached): the next poll removes the
	// torrent and its files; the library copy stays.
	w.qbit.StopSeeding(title)
	waitFor(t, "the torrent to be removed", 10*time.Second, func() bool { return !w.qbit.Has(title) })
	if len(w.qbit.RemovedWithData) != 1 {
		t.Fatalf("removed without its files: removed=%v with data=%v", w.qbit.Removed, w.qbit.RemovedWithData)
	}
	if _, err := os.Stat(src); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("download files still there: %v", err)
	}
	if _, err := os.Stat(lib); err != nil {
		t.Fatalf("the library file must survive: %v", err)
	}
}

// TestRemoveAfterImportKeepsFilesInsideTheLibrary: when the client saves
// inside a library root folder, only the torrent is removed; its files stay.
func TestRemoveAfterImportKeepsFilesInsideTheLibrary(t *testing.T) {
	t.Parallel()
	w := newFilmWorld(t, northlightReleases[:1], nil)
	removeAfterImport(t, w)
	inLibrary := filepath.Join(w.media, "films", "_incoming")
	w.qbit.Configure(func(q *testfakes.QBit) { q.SaveDir = inLibrary })
	title := northlightReleases[0].Title

	var film map[string]any
	expect(t, w.c.do("POST", "/api/v1/films", map[string]any{"tmdbId": 812001, "profileId": w.profiles["Any"], "monitored": true, "search": true}, &film), http.StatusCreated)
	id := jsonNum(film["id"].(float64))
	waitFor(t, "the film on disk", 15*time.Second, func() bool {
		w.c.do("GET", "/api/v1/films/"+id, nil, &film)
		return film["state"] == "ondisk"
	})
	w.qbit.StopSeeding(title)
	waitFor(t, "the torrent to be removed", 10*time.Second, func() bool { return !w.qbit.Has(title) })
	if len(w.qbit.Removed) != 1 || len(w.qbit.RemovedWithData) != 0 {
		t.Fatalf("files inside the library were deleted: %v", w.qbit.RemovedWithData)
	}
	if _, err := os.Stat(filepath.Join(inLibrary, title)); err != nil {
		t.Fatalf("files inside the library must stay: %v", err)
	}
}

// TestVPNPauseDoesNotEndSeeding is audit R2-2 (field notes item 126): a
// torrent imported and still seeding, waiting for "Remove after import",
// is paused by the VPN guard when the VPN drops. qBittorrent then reports
// it stoppedUP, the same as a torrent whose seeding limit stopped it, and
// the clean-up used to remove it with its files: every VPN blip ended the
// seeding of every imported torrent (hit-and-run on private trackers). A
// torrent the guard paused is left alone until the guard resumes it; it is
// removed only when its own seeding limit stops it.
func TestVPNPauseDoesNotEndSeeding(t *testing.T) {
	t.Parallel()
	w := newFilmWorld(t, northlightReleases[:1], nil)
	removeAfterImport(t, w)
	title := northlightReleases[0].Title
	w.qbit.SetInterfaces("wg0", map[string][]string{"wg0": {"10.64.0.2"}})
	var ap map[string]any
	expect(t, w.c.do("GET", "/api/v1/autopilot/settings", nil, &ap), http.StatusOK)
	vpn := ap["vpn"].(map[string]any)
	vpn["mode"], vpn["clientInterface"] = "auto", true
	expect(t, w.c.do("PUT", "/api/v1/autopilot/settings", ap, nil), http.StatusOK)

	var film map[string]any
	expect(t, w.c.do("POST", "/api/v1/films", map[string]any{"tmdbId": 812001, "profileId": w.profiles["Any"], "monitored": true, "search": true}, &film), http.StatusCreated)
	id := jsonNum(film["id"].(float64))
	waitFor(t, "the film on disk", 15*time.Second, func() bool {
		w.c.do("GET", "/api/v1/films/"+id, nil, &film)
		return film["state"] == "ondisk"
	})
	waitFor(t, "the download to wait for seeding to stop", 15*time.Second, func() bool {
		var cleanup string
		_ = w.h.app.DB.SQL.QueryRow("SELECT cleanup FROM downloads").Scan(&cleanup)
		return cleanup == "waiting"
	})
	src := filepath.Join(w.downloads, title)

	// The VPN drops: the guard pauses the seeding torrent.
	w.qbit.SetInterfaces("wg0", map[string][]string{"eth0": {"192.0.2.10"}})
	var v struct {
		Down   bool
		Paused int
	}
	expect(t, w.c.do("POST", "/api/v1/autopilot/vpn", nil, &v), http.StatusOK)
	if !v.Down || v.Paused != 1 {
		t.Fatalf("the guard didn't pause the seeding torrent: %+v", v)
	}
	looked := w.qbit.InfoCalls()
	waitFor(t, "the poller to look at the paused torrent again", 15*time.Second, func() bool { return w.qbit.InfoCalls() >= looked+3 || !w.qbit.Has(title) })
	if !w.qbit.Has(title) {
		t.Fatalf("the VPN guard's pause ended the seeding: removed=%v with data=%v", w.qbit.Removed, w.qbit.RemovedWithData)
	}
	if _, err := os.Stat(src); err != nil {
		t.Fatalf("download files gone while paused by the guard: %v", err)
	}

	// The VPN is back: it seeds again, and still waits. A poll that asked
	// the client while it was paused may decide after the resume, and must
	// not read the pause as seeding done either (the downloads package's
	// TestAResumeDuringAPollDoesNotEndSeeding holds it in that order). Three
	// more looks mean a whole poll began after the resume and saw it
	// seeding, so its own stop below is believed at once.
	w.qbit.SetInterfaces("wg0", map[string][]string{"wg0": {"10.64.0.2"}})
	expect(t, w.c.do("POST", "/api/v1/autopilot/vpn", nil, &v), http.StatusOK)
	if v.Down || len(w.qbit.Paused()) != 0 {
		t.Fatalf("not resumed: %+v, paused %v", v, w.qbit.Paused())
	}
	looked = w.qbit.InfoCalls()
	waitFor(t, "the poller to look at the resumed torrent", 15*time.Second, func() bool { return w.qbit.InfoCalls() >= looked+3 || !w.qbit.Has(title) })
	if !w.qbit.Has(title) {
		t.Fatal("removed after the guard resumed it, while still seeding")
	}

	// Its own seeding limit stops it: now it goes, with its files.
	w.qbit.StopSeeding(title)
	waitFor(t, "the torrent to be removed", 10*time.Second, func() bool { return !w.qbit.Has(title) })
	if len(w.qbit.RemovedWithData) != 1 {
		t.Fatalf("removed without its files: removed=%v with data=%v", w.qbit.Removed, w.qbit.RemovedWithData)
	}
}
