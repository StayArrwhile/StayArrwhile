package app_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
)

// Item 163: a grab by hand the decision refuses (the release is another
// film's) answered 502 "Couldn't grab the release … Check the download
// client", sending the owner the wrong way. Class: every way a grab by
// hand can fail, on each of the three grab endpoints, each with its own
// status and next step. Only a client that failed is told to check the
// client.

// grabProblem grabs by hand and returns the problem answered.
func grabProblem(t *testing.T, c *client, path string, body map[string]any, status int) map[string]any {
	t.Helper()
	var prob map[string]any
	expect(t, c.do("POST", path, body, &prob), status)
	return prob
}

func wantProblem(t *testing.T, what string, prob map[string]any, title, detail, fix string) {
	t.Helper()
	if prob["title"] != title || !strings.Contains(fmt.Sprint(prob["detail"]), detail) || !strings.Contains(fmt.Sprint(prob["fix"]), fix) {
		t.Errorf("%s: %v; want %q, a detail with %q and a fix with %q", what, prob, title, detail, fix)
	}
	if strings.Contains(fmt.Sprint(prob["fix"]), "Check the download client") {
		t.Errorf("%s blames the download client: %v", what, prob)
	}
}

func TestEveryFilmGrabFailureSaysWhatToDo(t *testing.T) {
	t.Parallel()
	rels := append([]testfakes.Release{}, northlightReleases...)
	// Another film, by its name.
	rels = append(rels, testfakes.Release{Title: "Southlight.2024.2160p.WEB-DL.DDP5.1.H.265-FLUX", Size: 18 << 30, Age: time.Hour, Seeders: 5})
	w := newFilmWorld(t, rels, nil)
	var film map[string]any
	expect(t, w.c.do("POST", "/api/v1/films", map[string]any{"tmdbId": 812001, "profileId": w.profiles["Any"], "monitored": false}, &film), http.StatusCreated)
	id := jsonNum(film["id"].(float64))
	var res struct {
		Decisions []struct {
			Candidate struct {
				GUID  string `json:"guid"`
				Title string `json:"title"`
			} `json:"candidate"`
		} `json:"decisions"`
	}
	expect(t, w.c.do("GET", "/api/v1/films/"+id+"/releases", nil, &res), http.StatusOK)
	guid := map[string]string{}
	for _, d := range res.Decisions {
		guid[d.Candidate.Title] = d.Candidate.GUID
	}
	path := "/api/v1/films/" + id + "/releases/grab"
	grab := func(title string, status int) map[string]any {
		t.Helper()
		g, ok := guid[title]
		if !ok {
			t.Fatalf("%s isn't in the search: %v", title, guid)
		}
		return grabProblem(t, w.c, path, map[string]any{"guid": g}, status)
	}

	wantProblem(t, "another film's release", grab("Southlight.2024.2160p.WEB-DL.DDP5.1.H.265-FLUX", http.StatusUnprocessableEntity),
		"Not for this film", `Couldn't match "Southlight" (2024) to Northlight (2024)`, "Pick another release")
	wantProblem(t, "not in the search", grabProblem(t, w.c, path, map[string]any{"guid": "nope"}, http.StatusConflict),
		"Search again", "isn't in the latest search", "Run the search again")

	w.qbit.SetRefuseAdds(true)
	wantProblem(t, "the client turns it down", grab(northlightReleases[0].Title, http.StatusBadGateway),
		"The download client turned it down", "refused the release", "Pick another release")
	w.qbit.SetRefuseAdds(false)

	// And a grab that works still works.
	expect(t, w.c.do("POST", path, map[string]any{"guid": guid[northlightReleases[0].Title]}, nil), http.StatusCreated)
	wantProblem(t, "already grabbed", grab(northlightReleases[0].Title, http.StatusConflict), "Already downloading", "already in the queue", "Activity")

	// The indexer doesn't hand the release over (it rests after that).
	w.torznab.Set(http.StatusInternalServerError, 0)
	wantProblem(t, "the indexer doesn't hand it over", grab(northlightReleases[1].Title, http.StatusBadGateway),
		"Couldn't fetch the release", "couldn't fetch the release from Lighthouse", "under Indexers")
	w.torznab.Set(0, 0)

	// With no client switched on, the owner adds one.
	if _, err := w.h.app.DB.SQL.Exec(`UPDATE download_clients SET enabled = 0`); err != nil {
		t.Fatal(err)
	}
	wantProblem(t, "no download client", grab(northlightReleases[1].Title, http.StatusUnprocessableEntity), "No download client", "", "Add a client")
}

func TestASeriesGrabForAnotherSeriesSaysWhy(t *testing.T) {
	t.Parallel()
	w := newSeriesWorld(t, []testfakes.Release{
		{Title: "Undertow.S01E01.Pilot.1080p.WEB-DL.DDP5.1.H.264-NTb", Size: 2300 << 20, Age: 200 * 24 * time.Hour, Seeders: 140, TVDbID: 401001},
		// The indexer says this one is another series.
		{Title: "Undertow.S01E01.1080p.WEB-DL.DDP5.1.H.264-ODD", Size: 2300 << 20, Age: 200 * 24 * time.Hour, Seeders: 140, TVDbID: 499999},
	})
	sr := w.addSeries(t, map[string]any{"tmdbId": 91001, "monitor": "all"})
	sid := sr["id"].(float64)
	ep := w.episodes(t, sid)["S01E01"]
	var res struct {
		Decisions []struct {
			Candidate struct {
				GUID  string `json:"guid"`
				Title string `json:"title"`
			} `json:"candidate"`
		} `json:"decisions"`
	}
	expect(t, w.c.do("GET", "/api/v1/series/"+jsonNum(sid)+"/releases?episodeId="+jsonNum(ep["id"].(float64)), nil, &res), http.StatusOK)
	for _, d := range res.Decisions {
		if d.Candidate.Title != "Undertow.S01E01.1080p.WEB-DL.DDP5.1.H.264-ODD" {
			continue
		}
		prob := grabProblem(t, w.c, "/api/v1/series/"+jsonNum(sid)+"/releases/grab", map[string]any{"guid": d.Candidate.GUID}, http.StatusUnprocessableEntity)
		wantProblem(t, "another series' release", prob, "Not for this series", "", "Pick another release")
		return
	}
	t.Fatalf("the other series' release isn't in the search: %+v", res.Decisions)
}

func TestAnAlbumGrabForAnotherAlbumSaysWhy(t *testing.T) {
	t.Parallel()
	// Another album whose name holds this one's.
	rels := append(testfakes.AlbumReleases(), testfakes.Release{Title: "The Northern Arc - Glass Weather Sessions (2023) [FLAC]",
		Size: 300 << 20, Age: 10 * time.Hour, Seeders: 9, Category: 3040})
	w := newMusicWorld(t, rels)
	ar := w.addArtist(t, testfakes.ArtistMBID(1), map[string]any{"monitor": "none"})
	ar = w.waitArtistReady(t, ar["id"].(float64), 30*time.Second)
	gw := albumsByTitle(ar)["Glass Weather"]
	id := jsonNum(gw["id"].(float64))
	var res map[string]any
	expect(t, w.c.do("GET", "/api/v1/music/albums/"+id+"/releases", nil, &res), http.StatusOK)
	for _, d := range res["decisions"].([]any) {
		dm := d.(map[string]any)
		c := dm["candidate"].(map[string]any)
		rej := jsonText(dm["rejections"])
		if !strings.Contains(rej, "unknown_item") {
			continue
		}
		prob := grabProblem(t, w.c, "/api/v1/music/albums/"+id+"/releases/grab", map[string]any{"guid": c["guid"]}, http.StatusUnprocessableEntity)
		wantProblem(t, "another album's release", prob, "Not for this album", "", "Pick another release")
		return
	}
	t.Fatalf("no release in Glass Weather's search is another album's: %v", res["decisions"])
}
