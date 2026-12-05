package app_test

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
)

// TestSeasonPackImport: a season pack is split into its episodes, each
// renamed into the season folder; the sample and the extras are left
// alone, and a subtitle follows its episode.
func TestSeasonPackImport(t *testing.T) {
	t.Parallel()
	pack := "Undertow.S01.1080p.BluRay.x264-GROUP"
	var files []testfakes.TorrentFile
	for i := 1; i <= 6; i++ {
		files = append(files, testfakes.TorrentFile{Path: fmt.Sprintf("Undertow.S01E%02d.1080p.BluRay.x264-GROUP.mkv", i), Size: 2 << 20})
	}
	files = append(files,
		testfakes.TorrentFile{Path: "Undertow.S01E03.1080p.BluRay.x264-GROUP.en.srt", Size: 4 << 10},
		testfakes.TorrentFile{Path: "Sample/undertow.s01e01.sample.mkv", Size: 200 << 10},
		testfakes.TorrentFile{Path: "Extras/Undertow.S01.Behind.the.Breakwater.1080p.BluRay.x264-GROUP.mkv", Size: 2 << 20},
		testfakes.TorrentFile{Path: "undertow-s01.nfo", Size: 1 << 10},
	)
	w := newSeriesWorld(t, []testfakes.Release{
		{Title: pack, Size: 6 * 3700 << 20, Age: 30 * 24 * time.Hour, Seeders: 50, Files: files},
		{Title: "Undertow.S01E02.1080p.WEB-DL.DDP5.1.H.264-NTb", Size: 2200 << 20, Age: 40 * 24 * time.Hour, Seeders: 20},
	})
	sr := w.addSeries(t, map[string]any{"tmdbId": 91001, "monitor": "firstSeason", "airTime": "21:00"})
	id := sr["id"].(float64)

	// Season 1 is 6 of 6 missing: one season search, and the pack wins.
	var job map[string]any
	expect(t, w.c.do("POST", "/api/v1/series/"+jsonNum(id)+"/search", map[string]any{"season": 1}, &job), http.StatusAccepted)
	folder := filepath.Join(w.media, "tv", "Undertow (2025)", "Season 01")
	titles := []string{"Slipway", "The Lamp Room", "Neap", "Ground Swell", "Lee Shore", "Wreck Mark"}
	want := func(i int) string {
		return filepath.Join(folder, fmt.Sprintf("Undertow - S01E%02d - %s [Bluray-1080p].mkv", i+1, titles[i]))
	}
	waitFor(t, "the season pack import", 20*time.Second, func() bool {
		_, err := os.Stat(want(5))
		return err == nil
	})
	if got := w.qbit.Added(); len(got) != 1 || got[0] != pack {
		t.Fatalf("grabbed %v, want only the pack", got)
	}
	entries, err := os.ReadDir(folder)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	if len(names) != 7 {
		t.Fatalf("season folder = %v (want 6 episodes and 1 subtitle)", names)
	}
	if _, err := os.Stat(strings.TrimSuffix(want(2), ".mkv") + ".en.srt"); err != nil {
		t.Fatalf("subtitle for E03: %v (folder %v)", err, names)
	}
	for _, n := range names {
		if strings.Contains(strings.ToLower(n), "sample") || strings.Contains(n, "Behind") {
			t.Fatalf("a sample or extra was imported: %s", n)
		}
	}
	waitFor(t, "every episode on disk", 5*time.Second, func() bool {
		eps := w.episodes(t, id)
		for i := range 6 {
			if eps[fmt.Sprintf("S01E%02d", i+1)]["state"] != "ondisk" {
				return false
			}
		}
		return true
	})
	eps := w.episodes(t, id)
	for i := range 6 {
		e := eps[fmt.Sprintf("S01E%02d", i+1)]
		f, _ := e["file"].(map[string]any)
		if f == nil || f["path"] != filepath.ToSlash(want(i)) || f["quality"] != "Bluray-1080p" {
			t.Fatalf("S01E%02d = %v", i+1, e)
		}
	}
	var hist []map[string]any
	expect(t, w.c.do("GET", "/api/v1/series/"+jsonNum(id)+"/history", nil, &hist), http.StatusOK)
	imported := 0
	for _, h := range hist {
		if h["event"] == "imported" {
			imported++
		}
	}
	if imported != 6 {
		t.Fatalf("history has %d imports, want 6: %v", imported, hist)
	}
}

// TestDailyAndAnimeImport: a daily show imports by air date and an anime
// release by its absolute number (the absolute episode group on TMDB),
// each named with its own pattern; a scene title maps too.
func TestDailyAndAnimeImport(t *testing.T) {
	t.Parallel()
	w := newSeriesWorld(t, []testfakes.Release{
		{Title: "The.Evening.Tide.2026.11.19.Gale.Warning.1080p.WEB.h264-GRP", Size: 1200 << 20, Age: 20 * time.Hour, Seeders: 30},
		{Title: "The.Evening.Tide.2026.11.18.Theo.Marsh.1080p.WEB.h264-GRP", Size: 1200 << 20, Age: 44 * time.Hour, Seeders: 30},
		{Title: "[SubsPlease] Kite Runner Hana - 19 (1080p) [ABCD1234].mkv", Size: 1400 << 20, Age: 10 * 24 * time.Hour, Seeders: 300},
		{Title: "[SubsPlease] Kite Runner Hana - 18 (1080p) [EF015678].mkv", Size: 1400 << 20, Age: 17 * 24 * time.Hour, Seeders: 280},
		{Title: "[Erai-raws] Tako Hashiri Hana - 20 [1080p][Multiple Subtitle].mkv", Size: 1400 << 20, Age: 3 * 24 * time.Hour, Seeders: 90},
	})

	daily := w.addSeries(t, map[string]any{"tmdbId": 91007, "monitor": "missing", "airTime": "23:00"})
	if daily["seriesType"] != "daily" {
		t.Fatalf("The Evening Tide should be daily, got %v", daily["seriesType"])
	}
	dID := daily["id"].(float64)
	ep := w.episodes(t, dID)["S2026E230"]
	if ep == nil || ep["airDate"] != "2026-11-19" {
		t.Fatalf("daily episode = %v", ep)
	}
	grabEpisode(t, w, dID, ep["id"].(float64), "The.Evening.Tide.2026.11.19.Gale.Warning.1080p.WEB.h264-GRP")
	dailyDest := filepath.Join(w.media, "tv", "The Evening Tide (2019)", "Season 2026", "The Evening Tide - 2026-11-19 - Gale Warning [WEBDL-1080p].mkv")
	waitFor(t, "the daily import", 20*time.Second, func() bool { _, err := os.Stat(dailyDest); return err == nil })

	anime := w.addSeries(t, map[string]any{"tmdbId": 91008, "monitor": "all", "profileId": w.profiles["Anime 1080p"]})
	if anime["seriesType"] != "anime" {
		t.Fatalf("Kite Runner Hana should be anime, got %v", anime["seriesType"])
	}
	aID := anime["id"].(float64)
	eps := w.episodes(t, aID)
	if eps["S02E07"]["absoluteNumber"].(float64) != 19 || eps["S01E12"]["absoluteNumber"].(float64) != 12 {
		t.Fatalf("absolute numbers: S02E07=%v S01E12=%v", eps["S02E07"]["absoluteNumber"], eps["S01E12"]["absoluteNumber"])
	}
	grabEpisode(t, w, aID, eps["S02E07"]["id"].(float64), "[SubsPlease] Kite Runner Hana - 19 (1080p) [ABCD1234].mkv")
	animeDir := filepath.Join(w.media, "tv", "Kite Runner Hana (2024)", "Season 02")
	animeDest := filepath.Join(animeDir, "Kite Runner Hana - S02E07 - 019 - Episode 7 [HDTV-1080p].mkv")
	waitFor(t, "the anime import", 20*time.Second, func() bool { _, err := os.Stat(animeDest); return err == nil })
	// The scene title (an alternative title on TMDB) maps absolute 20 to S2E8.
	grabEpisode(t, w, aID, eps["S02E08"]["id"].(float64), "[Erai-raws] Tako Hashiri Hana - 20 [1080p][Multiple Subtitle].mkv")
	sceneDest := filepath.Join(animeDir, "Kite Runner Hana - S02E08 - 020 - Episode 8 [HDTV-1080p].mkv")
	waitFor(t, "the scene-titled import", 20*time.Second, func() bool { _, err := os.Stat(sceneDest); return err == nil })
	waitFor(t, "the anime episodes on disk", 5*time.Second, func() bool {
		eps = w.episodes(t, aID)
		return eps["S02E07"]["state"] == "ondisk" && eps["S02E08"]["state"] == "ondisk"
	})
	if eps["S02E06"]["state"] == "ondisk" {
		t.Fatal("S02E06 should still be wanted")
	}
}

// grabEpisode runs a manual episode search and grabs the named release.
func grabEpisode(t *testing.T, w *seriesWorld, seriesID, episodeID float64, title string) {
	t.Helper()
	var res struct {
		Label     string `json:"label"`
		Decisions []struct {
			Candidate struct {
				GUID      string `json:"guid"`
				Title     string `json:"title"`
				IndexerID int    `json:"indexerId"`
			} `json:"candidate"`
			Label      string           `json:"label"`
			Rejections []map[string]any `json:"rejections"`
		} `json:"decisions"`
	}
	expect(t, w.c.do("GET", "/api/v1/series/"+jsonNum(seriesID)+"/releases?episodeId="+jsonNum(episodeID), nil, &res), http.StatusOK)
	for _, d := range res.Decisions {
		if d.Candidate.Title != title {
			continue
		}
		if len(d.Rejections) > 0 {
			t.Fatalf("%s rejected: %v", title, d.Rejections)
		}
		expect(t, w.c.do("POST", "/api/v1/series/"+jsonNum(seriesID)+"/releases/grab",
			map[string]any{"guid": d.Candidate.GUID, "indexerId": d.Candidate.IndexerID}, nil), http.StatusCreated)
		return
	}
	t.Fatalf("%s not in the manual search for %s: %+v", title, res.Label, res.Decisions)
}
