package app_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
)

// episodeDecisions is an episode's manual search, as this test reads it.
type episodeDecisions struct {
	Decisions []struct {
		Candidate struct {
			GUID      string `json:"guid"`
			Title     string `json:"title"`
			IndexerID int    `json:"indexerId"`
		} `json:"candidate"`
		Recommended bool `json:"recommended"`
		Rejections  []struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"rejections"`
	} `json:"decisions"`
}

// An episode's file is recorded with the group of the release it was
// grabbed as: one grabbed from GRP whose video is named without the group
// (a pack's "Undertow - S01E02 - The Lamp Room.mkv" is as common) was
// recorded with none, and GRP's own REPACK of the episode was then refused.
func TestAnEpisodesGroupIsTheGrabbedReleases(t *testing.T) {
	t.Parallel()
	first := "Undertow.S01E02.1080p.WEB-DL.DDP5.1.H.264-GRP"
	repack := "Undertow.S01E02.REPACK.1080p.WEB-DL.DDP5.1.H.264-GRP"
	w := newSeriesWorld(t, []testfakes.Release{
		{Title: first, Size: 2 << 30, Age: 200 * time.Hour, Seeders: 50, TVDbID: 401001,
			Files: []testfakes.TorrentFile{{Path: "Undertow - S01E02 - The Lamp Room 1080p WEB-DL.mkv", Size: 2 << 20}}},
		{Title: repack, Size: 2 << 30, Age: 100 * time.Hour, Seeders: 50, TVDbID: 401001},
	})
	w.torznab.Hide(map[int]bool{1: true})
	sr := w.addSeries(t, map[string]any{"tmdbId": 91001, "monitor": "all", "profileId": w.profiles["Any"]})
	sid := sr["id"].(float64)
	ep := w.episodes(t, sid)["S01E02"]
	grabEpisode(t, w, sid, ep["id"].(float64), first)
	waitFor(t, "S01E02 on disk", 20*time.Second, func() bool { return w.episodes(t, sid)["S01E02"]["state"] == "ondisk" })
	var group, scene string
	_ = w.h.app.DB.SQL.QueryRow(`SELECT mf.release_group, mf.scene_name FROM episodes e JOIN media_files mf ON mf.id = e.file_id WHERE e.id = ?`, int64(ep["id"].(float64))).Scan(&group, &scene)
	t.Logf("the episode's file is recorded with group %q (scene name %q)", group, scene)

	w.torznab.Hide(nil)
	var res episodeDecisions
	expect(t, w.c.do("GET", "/api/v1/series/"+jsonNum(sid)+"/releases?episodeId="+jsonNum(ep["id"].(float64)), nil, &res), http.StatusOK)
	seen := false
	for _, d := range res.Decisions {
		if d.Candidate.Title != repack {
			continue
		}
		seen = true
		if len(d.Rejections) != 0 {
			t.Errorf("GRP's own repack of the episode grabbed from GRP: rejections %+v; the file's group is recorded as %q", d.Rejections, group)
		}
	}
	if !seen {
		t.Fatalf("the repack isn't in the search: %+v", res.Decisions)
	}
}
