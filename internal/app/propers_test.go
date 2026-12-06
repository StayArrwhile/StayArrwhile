package app_test

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
)

// TestARepackReplacesOnlyItsOwnGroupsRelease is audit F6 through the API: a
// REPACK, PROPER or v2 of the file's quality was an upgrade whatever its
// group and score, so another group's repack, or a proper by a group the
// profile scores down, replaced a better file. As in Radarr, a repack now
// counts only from the file's own group (a proper fixes another group's
// release, so any group's counts), and neither with a lower score than the
// file's. The manual search says why another group's repack isn't an
// upgrade; the own group's repack is grabbed and replaces the file.
func TestARepackReplacesOnlyItsOwnGroupsRelease(t *testing.T) {
	t.Parallel()
	rels := []testfakes.Release{
		{Title: "Northlight.2024.1080p.WEB-DL.DDP5.1.H.264-GRP", Size: 6 << 30, Age: 72 * time.Hour, Seeders: 90, TMDbID: 812001},
		{Title: "Northlight.2024.REPACK.1080p.WEB-DL.DDP5.1.H.264-OTHER", Size: 6 << 30, Age: 24 * time.Hour, Seeders: 90, TMDbID: 812001},
		{Title: "Northlight.2024.REPACK.1080p.WEB-DL.DDP5.1.H.264-GRP", Size: 6 << 30, Age: 24 * time.Hour, Seeders: 40, TMDbID: 812001},
	}
	w := newFilmWorld(t, rels, nil)
	w.torznab.Hide(map[int]bool{1: true, 2: true}) // the repacks come out later
	var film map[string]any
	expect(t, w.c.do("POST", "/api/v1/films", map[string]any{"tmdbId": 812001, "profileId": w.profiles["Any"], "monitored": true, "search": true}, &film), http.StatusCreated)
	id := jsonNum(film["id"].(float64))
	waitFor(t, "GRP's release on disk", 15*time.Second, func() bool {
		w.c.do("GET", "/api/v1/films/"+id, nil, &film)
		return film["state"] == "ondisk"
	})

	w.torznab.Hide(nil)
	var res struct {
		Decisions []struct {
			Candidate struct {
				Title, GUID string
			}
			Recommended bool
			Rejections  []struct{ Code, Message string }
		}
	}
	expect(t, w.c.do("GET", "/api/v1/films/"+id+"/releases", nil, &res), http.StatusOK)
	other, own := false, false
	for _, d := range res.Decisions {
		switch d.Candidate.Title {
		case rels[1].Title:
			for _, r := range d.Rejections {
				other = other || (r.Code == "not_upgrade" && strings.Contains(r.Message, "a repack by OTHER, not by GRP, whose release you have"))
			}
			if !other {
				t.Errorf("another group's repack: %+v, want not an upgrade, saying why", d.Rejections)
			}
		case rels[2].Title:
			own = d.Recommended && len(d.Rejections) == 0
			if !own {
				t.Errorf("GRP's own repack: recommended %v, rejections %+v; want it taken", d.Recommended, d.Rejections)
			}
		}
	}
	if !other || !own {
		t.FailNow()
	}

	var item map[string]any
	expect(t, w.c.do("POST", "/api/v1/films/"+id+"/releases/grab", map[string]any{"guid": w.torznab.URL + "/details/2"}, &item), http.StatusCreated)
	waitFor(t, "the repack imported over the file", 15*time.Second, func() bool {
		var n int
		_ = w.h.app.DB.SQL.QueryRow(`SELECT count(*) FROM downloads WHERE status = 'imported'`).Scan(&n)
		return n == 2
	})
	var group string
	var version int
	_ = w.h.app.DB.SQL.QueryRow(`SELECT mf.release_group, mf.revision_version FROM films f JOIN media_files mf ON mf.id = f.file_id WHERE f.id = ?`, id).Scan(&group, &version)
	if group != "GRP" || version != 2 {
		t.Fatalf("the film's file is group %q, version %d; want GRP's repack", group, version)
	}
}
