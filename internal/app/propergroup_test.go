package app_test

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
)

// groupDecisions is the manual search's answer, as these tests read it.
type groupDecisions struct {
	Decisions []struct {
		Candidate struct {
			Title, GUID string
		}
		Recommended bool
		Rejections  []struct{ Code, Message string }
	}
}

// A film's file is recorded with the group of the release it was grabbed
// as, as Radarr does (the download's title first, then the file's name):
// GRP's release whose video is named without the group
// ("Northlight.2024.1080p.WEB-DL.DDP5.1.H.264.mkv") was recorded with no
// group, and GRP's own REPACK was then refused, "your file's release group
// isn't known".
func TestAFilesGroupIsTheGrabbedReleases(t *testing.T) {
	t.Parallel()
	rels := []testfakes.Release{
		{Title: "Northlight.2024.1080p.WEB-DL.DDP5.1.H.264-GRP", Size: 6 << 30, Age: 72 * time.Hour, Seeders: 90, TMDbID: 812001,
			Files: []testfakes.TorrentFile{{Path: "Northlight.2024.1080p.WEB-DL.DDP5.1.H.264.mkv", Size: 2 << 20}}},
		{Title: "Northlight.2024.REPACK.1080p.WEB-DL.DDP5.1.H.264-GRP", Size: 6 << 30, Age: 24 * time.Hour, Seeders: 40, TMDbID: 812001},
	}
	w := newFilmWorld(t, rels, nil)
	w.torznab.Hide(map[int]bool{1: true}) // the repack comes out later
	var film map[string]any
	expect(t, w.c.do("POST", "/api/v1/films", map[string]any{"tmdbId": 812001, "profileId": w.profiles["Any"], "monitored": true, "search": true}, &film), http.StatusCreated)
	id := jsonNum(film["id"].(float64))
	waitFor(t, "GRP's release on disk", 15*time.Second, func() bool {
		w.c.do("GET", "/api/v1/films/"+id, nil, &film)
		return film["state"] == "ondisk"
	})
	var group, scene string
	_ = w.h.app.DB.SQL.QueryRow(`SELECT mf.release_group, mf.scene_name FROM films f JOIN media_files mf ON mf.id = f.file_id WHERE f.id = ?`, id).Scan(&group, &scene)
	t.Logf("the file is recorded with group %q (scene name %q)", group, scene)

	w.torznab.Hide(nil)
	var res groupDecisions
	expect(t, w.c.do("GET", "/api/v1/films/"+id+"/releases", nil, &res), http.StatusOK)
	for _, d := range res.Decisions {
		if d.Candidate.Title != rels[1].Title {
			continue
		}
		if !d.Recommended || len(d.Rejections) != 0 {
			t.Errorf("GRP's own repack of the file grabbed from GRP: recommended %v, rejections %+v; the file's group is recorded as %q", d.Recommended, d.Rejections, group)
		}
	}
}

// The grab and the import agree on a file's group: GRP's release is
// downloading (its video named without the group), and GRP's REPACK, taken
// beside it by the queue check (which knows the queued release's group from
// the grab), is imported once both finish. Recorded with the group its
// file's name gave (none), the first file made the import turn the repack
// down: a whole release downloaded for nothing.
func TestARepackTakenBesideTheQueueIsImported(t *testing.T) {
	t.Parallel()
	rels := []testfakes.Release{
		{Title: "Northlight.2024.1080p.WEB-DL.DDP5.1.H.264-GRP", Size: 6 << 30, Age: 72 * time.Hour, Seeders: 90, TMDbID: 812001,
			Files: []testfakes.TorrentFile{{Path: "Northlight.2024.1080p.WEB-DL.DDP5.1.H.264.mkv", Size: 2 << 20}}},
		{Title: "Northlight.2024.REPACK.1080p.WEB-DL.DDP5.1.H.264-GRP", Size: 6 << 30, Age: 24 * time.Hour, Seeders: 40, TMDbID: 812001},
	}
	w := newFilmWorld(t, rels, nil)
	w.torznab.Hide(map[int]bool{1: true})
	for _, r := range rels {
		w.qbit.Stick(r.Title, testfakes.Stuck{State: "downloading", Seeds: 12, Speed: 1 << 20})
	}
	var film map[string]any
	expect(t, w.c.do("POST", "/api/v1/films", map[string]any{"tmdbId": 812001, "profileId": w.profiles["Any"], "monitored": true, "search": true}, &film), http.StatusCreated)
	id := jsonNum(film["id"].(float64))
	db := w.h.app.DB.SQL
	waitFor(t, "GRP's release in the queue", 15*time.Second, func() bool {
		var n int
		_ = db.QueryRow(`SELECT count(*) FROM downloads`).Scan(&n)
		return n == 1
	})

	w.torznab.Hide(nil)
	var res groupDecisions
	expect(t, w.c.do("GET", "/api/v1/films/"+id+"/releases", nil, &res), http.StatusOK)
	taken := false
	for _, d := range res.Decisions {
		if d.Candidate.Title == rels[1].Title {
			taken = len(d.Rejections) == 0
			t.Logf("the repack beside the queued release: rejections %+v", d.Rejections)
		}
	}
	if !taken {
		t.Fatalf("setup: the queue check should take GRP's repack beside GRP's queued release")
	}
	var item map[string]any
	expect(t, w.c.do("POST", "/api/v1/films/"+id+"/releases/grab", map[string]any{"guid": w.torznab.URL + "/details/1"}, &item), http.StatusCreated)

	w.qbit.Unstick(rels[0].Title)
	var first string
	waitFor(t, "GRP's first release imported", 15*time.Second, func() bool {
		_ = db.QueryRow(`SELECT status FROM downloads WHERE title NOT LIKE '%REPACK%'`).Scan(&first)
		return first == "imported" || first == "blocked"
	})
	var group string
	_ = db.QueryRow(`SELECT mf.release_group FROM films f JOIN media_files mf ON mf.id = f.file_id WHERE f.id = ?`, id).Scan(&group)
	t.Logf("the first release ended %q; the film's file is recorded with group %q", first, group)
	w.qbit.Unstick(rels[1].Title)
	var status, note string
	waitFor(t, "the repack imported or blocked", 15*time.Second, func() bool {
		_ = db.QueryRow(`SELECT status, coalesce(blocked_json, '') FROM downloads WHERE title LIKE '%REPACK%'`).Scan(&status, &note)
		return status == "imported" || status == "blocked"
	})
	if status != "imported" {
		if len(note) > 220 {
			note = note[:220]
		}
		t.Errorf("GRP's repack, taken beside GRP's queued release, ended %q at the import: %s", status, strings.TrimSpace(note))
	}
}

// TestAHeldRepackSaysWhy: another group's repack taken by hand (the search
// said it isn't an upgrade, and why) is held at the import, and the held
// import says why too, not only the qualities and scores.
func TestAHeldRepackSaysWhy(t *testing.T) {
	t.Parallel()
	rels := []testfakes.Release{
		{Title: "Northlight.2024.1080p.WEB-DL.DDP5.1.H.264-GRP", Size: 6 << 30, Age: 72 * time.Hour, Seeders: 90, TMDbID: 812001},
		{Title: "Northlight.2024.REPACK.1080p.WEB-DL.DDP5.1.H.264-OTHER", Size: 6 << 30, Age: 24 * time.Hour, Seeders: 40, TMDbID: 812001},
	}
	w := newFilmWorld(t, rels, nil)
	w.torznab.Hide(map[int]bool{1: true})
	var film map[string]any
	expect(t, w.c.do("POST", "/api/v1/films", map[string]any{"tmdbId": 812001, "profileId": w.profiles["Any"], "monitored": true, "search": true}, &film), http.StatusCreated)
	id := jsonNum(film["id"].(float64))
	waitFor(t, "GRP's release on disk", 15*time.Second, func() bool {
		w.c.do("GET", "/api/v1/films/"+id, nil, &film)
		return film["state"] == "ondisk"
	})
	w.torznab.Hide(nil)
	var res groupDecisions
	expect(t, w.c.do("GET", "/api/v1/films/"+id+"/releases", nil, &res), http.StatusOK)
	expect(t, w.c.do("POST", "/api/v1/films/"+id+"/releases/grab", map[string]any{"guid": w.torznab.URL + "/details/1"}, nil), http.StatusCreated)
	var status, note string
	waitFor(t, "the repack held", 15*time.Second, func() bool {
		_ = w.h.app.DB.SQL.QueryRow(`SELECT status, coalesce(blocked_json, '') FROM downloads WHERE title LIKE '%REPACK%'`).Scan(&status, &note)
		return status == "imported" || status == "blocked"
	})
	if status != "blocked" || !strings.Contains(note, "It is a repack by OTHER, not by GRP, whose release you have.") {
		t.Fatalf("another group's repack ended %q: %s", status, note)
	}
}

// TestARepackWhoseVideoNamesNoGroupIsImported: the import judges a repack by
// the group of the release grabbed, not its video's name: GRP's REPACK whose
// video is named without the group is GRP's repack, as the grab took it.
func TestARepackWhoseVideoNamesNoGroupIsImported(t *testing.T) {
	t.Parallel()
	rels := []testfakes.Release{
		{Title: "Northlight.2024.1080p.WEB-DL.DDP5.1.H.264-GRP", Size: 6 << 30, Age: 72 * time.Hour, Seeders: 90, TMDbID: 812001},
		{Title: "Northlight.2024.REPACK.1080p.WEB-DL.DDP5.1.H.264-GRP", Size: 6 << 30, Age: 24 * time.Hour, Seeders: 40, TMDbID: 812001,
			Files: []testfakes.TorrentFile{{Path: "Northlight.2024.REPACK.1080p.WEB-DL.DDP5.1.H.264.mkv", Size: 2 << 20}}},
	}
	w := newFilmWorld(t, rels, nil)
	w.torznab.Hide(map[int]bool{1: true})
	var film map[string]any
	expect(t, w.c.do("POST", "/api/v1/films", map[string]any{"tmdbId": 812001, "profileId": w.profiles["Any"], "monitored": true, "search": true}, &film), http.StatusCreated)
	id := jsonNum(film["id"].(float64))
	waitFor(t, "GRP's release on disk", 15*time.Second, func() bool {
		w.c.do("GET", "/api/v1/films/"+id, nil, &film)
		return film["state"] == "ondisk"
	})
	w.torznab.Hide(nil)
	var res groupDecisions
	expect(t, w.c.do("GET", "/api/v1/films/"+id+"/releases", nil, &res), http.StatusOK)
	expect(t, w.c.do("POST", "/api/v1/films/"+id+"/releases/grab", map[string]any{"guid": w.torznab.URL + "/details/1"}, nil), http.StatusCreated)
	var status, note string
	waitFor(t, "the repack imported or held", 15*time.Second, func() bool {
		_ = w.h.app.DB.SQL.QueryRow(`SELECT status, coalesce(blocked_json, '') FROM downloads WHERE title LIKE '%REPACK%'`).Scan(&status, &note)
		return status == "imported" || status == "blocked"
	})
	if status != "imported" {
		t.Fatalf("GRP's repack, its video named without the group, ended %q: %s", status, note)
	}
	var group string
	_ = w.h.app.DB.SQL.QueryRow(`SELECT mf.release_group FROM films f JOIN media_files mf ON mf.id = f.file_id WHERE f.id = ?`, id).Scan(&group)
	if group != "GRP" {
		t.Fatalf("the repack's file is recorded with group %q, want GRP", group)
	}
}

// TestARepackWhoseVideoDoesNotSayRepackIsImported: GRP's REPACK is
// grabbed over GRP's file, but the video inside is named as the first
// release was, without REPACK. The grab counted it as a repack; the import
// read version 1 off the file's name and held it, "not an upgrade any
// more". The revision now comes from the grab when it is newer.
func TestARepackWhoseVideoDoesNotSayRepackIsImported(t *testing.T) {
	t.Parallel()
	rels := []testfakes.Release{
		{Title: "Northlight.2024.1080p.WEB-DL.DDP5.1.H.264-GRP", Size: 6 << 30, Age: 72 * time.Hour, Seeders: 90, TMDbID: 812001},
		{Title: "Northlight.2024.REPACK.1080p.WEB-DL.DDP5.1.H.264-GRP", Size: 6 << 30, Age: 24 * time.Hour, Seeders: 40, TMDbID: 812001,
			Files: []testfakes.TorrentFile{{Path: "Northlight.2024.1080p.WEB-DL.DDP5.1.H.264-GRP.mkv", Size: 2 << 20}}},
	}
	w := newFilmWorld(t, rels, nil)
	w.torznab.Hide(map[int]bool{1: true})
	var film map[string]any
	expect(t, w.c.do("POST", "/api/v1/films", map[string]any{"tmdbId": 812001, "profileId": w.profiles["Any"], "monitored": true, "search": true}, &film), http.StatusCreated)
	id := jsonNum(film["id"].(float64))
	waitFor(t, "GRP's release on disk", 15*time.Second, func() bool {
		w.c.do("GET", "/api/v1/films/"+id, nil, &film)
		return film["state"] == "ondisk"
	})
	w.torznab.Hide(nil)
	var res groupDecisions
	expect(t, w.c.do("GET", "/api/v1/films/"+id+"/releases", nil, &res), http.StatusOK)
	var item map[string]any
	expect(t, w.c.do("POST", "/api/v1/films/"+id+"/releases/grab", map[string]any{"guid": w.torznab.URL + "/details/1"}, &item), http.StatusCreated)
	var status, note string
	waitFor(t, "the repack imported or blocked", 15*time.Second, func() bool {
		_ = w.h.app.DB.SQL.QueryRow(`SELECT status, coalesce(blocked_json, '') FROM downloads WHERE title LIKE '%REPACK%'`).Scan(&status, &note)
		return status == "imported" || status == "blocked"
	})
	if status != "imported" {
		if len(note) > 300 {
			note = note[:300]
		}
		t.Errorf("GRP's repack, accepted by the grab, ended %q at the import: %s", status, strings.TrimSpace(note))
	}
}
