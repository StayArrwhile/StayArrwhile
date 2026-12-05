package app_test

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stayarrwhile/stayarrwhile/internal/events"
	"github.com/stayarrwhile/stayarrwhile/internal/library"
)

// Field notes item 97: a film on disk (and in Plex) showed "Not here".
// Its file sat loose in the Movies root folder, and the disk scan only
// looked inside the folders of titles StayArrwhile already had. Now the
// scan lists each root folder (reading only) and keeps what no title owns
// under Found on disk, with a suggested match; Add, Match to… and Ignore
// are the owner's. All in temp folders.

type foundList struct {
	Mode     string
	NewCount int
	Items    []struct {
		ID          int64  `json:"id"`
		Kind        string `json:"kind"`
		Path        string `json:"path"`
		Name        string `json:"name"`
		Status      string `json:"status"`
		Loose       bool   `json:"loose"`
		Title       string `json:"title"`
		Note        string `json:"note"`
		MatchTmdbID int64  `json:"matchTmdbId"`
		Confidence  int64  `json:"confidence"`
		CanAdd      bool   `json:"canAdd"`
	}
}

func writeFile(t *testing.T, p string, size int) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, make([]byte, size), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestFoundOnDisk(t *testing.T) {
	w := newFilmWorld(t, northlightReleases, nil)
	films := filepath.Join(w.media, "films")
	loose := filepath.Join(films, "Northlight.2024.2160p.WEB-DL.DDP5.1.H.265-FLUX.mkv")
	writeFile(t, loose, 4096)
	writeFile(t, filepath.Join(films, "Some Unheard Of Thing (1999)", "movie.1080p.mkv"), 2048) // TMDB has nothing by that name
	writeFile(t, filepath.Join(films, "Extras", "readme.txt"), 10)                              // no video: not a title
	writeFile(t, filepath.Join(films, "@eaDir", "thumb.mkv"), 10)                               // the NAS's own folder
	// A folder an existing film owns.
	var kestrel map[string]any
	expect(t, w.c.do("POST", "/api/v1/films", map[string]any{"tmdbId": 812003, "profileId": w.profiles["HD-1080p"], "monitored": false}, &kestrel), http.StatusCreated)
	writeFile(t, filepath.Join(filepath.FromSlash(kestrel["path"].(string)), "Kestrel.2024.1080p.mkv"), 100)
	before := snapshot(t, w.media)

	job := runJob(t, w.c, "disk_scan")
	if msg, _ := job["message"].(string); !strings.Contains(msg, "· 2 found on disk") {
		t.Errorf("disk scan: %q", msg)
	}
	var fl foundList
	expect(t, w.c.do("GET", "/api/v1/library/found", nil, &fl), http.StatusOK)
	if fl.Mode != "ask" || fl.NewCount != 2 || len(fl.Items) != 2 {
		t.Fatalf("found: %+v", fl)
	}
	byName := map[string]int{}
	for i, it := range fl.Items {
		byName[it.Name] = i
	}
	nl := fl.Items[byName[filepath.Base(loose)]]
	if !nl.Loose || nl.Kind != "film" || nl.Title != "Northlight" || nl.MatchTmdbID != 812001 || nl.Confidence < 90 || !nl.CanAdd {
		t.Errorf("the loose file: %+v", nl)
	}
	odd := fl.Items[byName["Some Unheard Of Thing (1999)"]]
	if odd.Loose || odd.MatchTmdbID != 0 || !strings.Contains(odd.Note, "pick the match yourself") {
		t.Errorf("the unknown folder: %+v", odd)
	}
	if after := snapshot(t, w.media); after != before {
		t.Fatalf("the scan wrote to the media folders:\nbefore %s\nafter  %s", before, after)
	}
	// Needs you counts them; Radarr's API lists the unknown folder.
	var o map[string]any
	expect(t, w.c.do("GET", "/api/v1/overview", nil, &o), http.StatusOK)
	if !strings.Contains(jsonText(o["needs"]), "2 titles found on disk") {
		t.Errorf("Needs you: %s", jsonText(o["needs"]))
	}
	var roots []map[string]any
	expect(t, w.c.do("GET", "/api/v3/rootfolder", nil, &roots), http.StatusOK)
	if !strings.Contains(jsonText(roots), "Some Unheard Of Thing (1999)") || strings.Contains(jsonText(roots), "Northlight.2024") {
		t.Errorf("Radarr's unmapped folders: %s", jsonText(roots))
	}

	// Ignore the unknown one; add Northlight, moving the file into a folder
	// of its own.
	var ign map[string]any
	expect(t, w.c.do("POST", "/api/v1/library/found/"+jsonNum(float64(odd.ID))+"/ignore", map[string]any{"ignore": true}, &ign), http.StatusOK)
	updates := w.h.app.Bus.Subscribe(64, func(e events.Event) bool { return e.Type == library.EventItemUpdated })
	defer updates.Close()
	var added map[string]any
	expect(t, w.c.do("POST", "/api/v1/library/found/"+jsonNum(float64(nl.ID))+"/add", map[string]any{"moveIntoFolder": true}, &added), http.StatusOK)
	if added["title"] != "Northlight" || added["moved"] != true || added["linked"] != float64(1) {
		t.Fatalf("add: %v", added)
	}
	// The title's page refetches on item.updated: one comes once the file is
	// linked, so it shows the film here, not Add (138 W2-7).
	announced := false
	for len(updates.C) > 0 && !announced {
		e := <-updates.C
		ie, ok := e.Data.(library.ItemEvent)
		announced = ok && ie.Kind == "film" && float64(ie.ID) == added["id"]
	}
	if !announced {
		t.Error("no item.updated for the film after Add from disk")
	}
	if _, err := os.Stat(loose); !os.IsNotExist(err) {
		t.Errorf("the loose file is still there: %v", err)
	}
	var film map[string]any
	expect(t, w.c.do("GET", "/api/v1/films/"+jsonNum(added["id"].(float64)), nil, &film), http.StatusOK)
	if film["state"] != "ondisk" || !strings.HasSuffix(film["path"].(string), "/Northlight (2024)") {
		t.Errorf("the film: state %v, path %v", film["state"], film["path"])
	}
	entries, _ := os.ReadDir(filepath.Join(films, "Northlight (2024)"))
	if len(entries) != 1 || !strings.HasPrefix(entries[0].Name(), "Northlight (2024)") || !strings.HasSuffix(entries[0].Name(), ".mkv") {
		t.Errorf("the film's folder: %v", entries)
	}

	// Scanned again: nothing new, the ignored one stays ignored.
	runJob(t, w.c, "disk_scan")
	expect(t, w.c.do("GET", "/api/v1/library/found", nil, &fl), http.StatusOK)
	if fl.NewCount != 0 || len(fl.Items) != 1 || fl.Items[0].Status != "ignored" {
		t.Errorf("after adding: %+v", fl)
	}
}

// TestFoundOnDiskOffAndAutomatic: Off doesn't look; Automatic adds sure
// matches by itself, leaving the file where it is.
func TestFoundOnDiskOffAndAutomatic(t *testing.T) {
	w := newFilmWorld(t, nil, nil)
	films := filepath.Join(w.media, "films")
	folder := filepath.Join(films, "Glass Harbour (2025)")
	writeFile(t, filepath.Join(folder, "Glass.Harbour.2025.1080p.BluRay.x264-GRP.mkv"), 4096)
	setMode := func(mode string) {
		t.Helper()
		var mm map[string]any
		expect(t, w.c.do("GET", "/api/v1/settings/media-management", nil, &mm), http.StatusOK)
		st := mm["settings"].(map[string]any)
		st["foundOnDisk"] = mode
		expect(t, w.c.do("PUT", "/api/v1/settings/media-management", st, nil), http.StatusOK)
	}
	setMode("off")
	runJob(t, w.c, "disk_scan")
	var fl foundList
	expect(t, w.c.do("GET", "/api/v1/library/found", nil, &fl), http.StatusOK)
	if fl.Mode != "off" || len(fl.Items) != 0 {
		t.Fatalf("off: %+v", fl)
	}
	setMode("automatic")
	job := runJob(t, w.c, "disk_scan")
	if msg, _ := job["message"].(string); !strings.Contains(msg, "1 added from disk") {
		t.Errorf("disk scan: %q", msg)
	}
	var page struct {
		Items []map[string]any `json:"items"`
	}
	expect(t, w.c.do("GET", "/api/v1/films?search=glass", nil, &page), http.StatusOK)
	if len(page.Items) != 1 || page.Items[0]["state"] != "ondisk" {
		t.Fatalf("films: %v", page.Items)
	}
	if _, err := os.Stat(filepath.Join(folder, "Glass.Harbour.2025.1080p.BluRay.x264-GRP.mkv")); err != nil {
		t.Errorf("Automatic moved the file: %v", err)
	}
}

// snapshot lists every file and folder under dir with its size.
func snapshot(t *testing.T, dir string) string {
	t.Helper()
	var b strings.Builder
	_ = filepath.Walk(dir, func(p string, info os.FileInfo, err error) error {
		if err == nil {
			rel, _ := filepath.Rel(dir, p)
			b.WriteString(rel)
			if !info.IsDir() {
				b.WriteString("=" + jsonNum(float64(info.Size())))
			}
			b.WriteString(";")
		}
		return nil
	})
	return b.String()
}

func jsonText(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

// TestFoundSeriesFolder: a series folder no series owns is added with its
// episode files matched where they are; only those are monitored, so
// nothing missing is searched for until the owner says.
func TestFoundSeriesFolder(t *testing.T) {
	w := newSeriesWorld(t, nil)
	show := filepath.Join(w.media, "tv", "Undertow (2025)")
	writeFile(t, filepath.Join(show, "Season 02", "Undertow - S02E03 - Salt in the Wiring [WEBDL-1080p].mkv"), 4096)
	writeFile(t, filepath.Join(show, "Season 02", "Undertow.S02E04.1080p.WEB-DL.mkv"), 4096)
	writeFile(t, filepath.Join(show, "behind the scenes.mkv"), 1024)
	w.runJob(t, "disk_scan")
	var fl foundList
	expect(t, w.c.do("GET", "/api/v1/library/found", nil, &fl), http.StatusOK)
	if len(fl.Items) != 1 || fl.Items[0].Kind != "tv" || fl.Items[0].MatchTmdbID != 91001 {
		t.Fatalf("found: %+v", fl)
	}
	var added map[string]any
	expect(t, w.c.do("POST", "/api/v1/library/found/"+jsonNum(float64(fl.Items[0].ID))+"/add", map[string]any{}, &added), http.StatusOK)
	if added["kind"] != "series" || added["linked"] != float64(2) || added["unlinked"] != float64(1) {
		t.Fatalf("add: %v", added)
	}
	eps := w.episodes(t, added["id"].(float64))
	for label, want := range map[string]string{"S02E03": "ondisk", "S02E04": "ondisk"} {
		if eps[label]["state"] != want || eps[label]["monitored"] != true {
			t.Errorf("%s: %v", label, eps[label])
		}
	}
	if eps["S02E05"] != nil && eps["S02E05"]["monitored"] == true {
		t.Errorf("an episode with no file is monitored: %v", eps["S02E05"])
	}
}
