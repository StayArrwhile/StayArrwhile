package app_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
)

type lunaSea struct {
	Base     string `json:"base"`
	Requests []struct {
		Name   string            `json:"name"`
		Path   string            `json:"path"`
		Query  map[string]string `json:"query"`
		Array  json.RawMessage   `json:"array"`
		Object json.RawMessage   `json:"object"`
	} `json:"requests"`
	Shapes map[string][]string `json:"shapes"`
	Enums  map[string][]string `json:"enums"`
}

// need checks obj has every key, and the nested objects their keys too.
func need(t *testing.T, spec lunaSea, where, shape string, obj map[string]any) {
	t.Helper()
	var missing []string
	for _, k := range spec.Shapes[shape] {
		if _, ok := obj[k]; !ok {
			missing = append(missing, k)
		}
	}
	if len(missing) > 0 {
		keys := keysOf(obj)
		sort.Strings(keys)
		t.Errorf("%s (%s): missing %v (has %v)", where, shape, missing, keys)
	}
	sub := func(key, shape string) {
		if m, ok := obj[key].(map[string]any); ok {
			need(t, spec, where+"."+key, shape, m)
		}
	}
	list := func(key, shape string) {
		if l, ok := obj[key].([]any); ok {
			for _, x := range l {
				if m, ok := x.(map[string]any); ok {
					need(t, spec, where+"."+key+"[]", shape, m)
				}
			}
		}
	}
	switch shape {
	case "series":
		list("seasons", "season")
		list("images", "image")
		sub("statistics", "seriesStatistics")
		enum(t, spec, where+".seriesType", "seriesType", obj["seriesType"])
	case "season":
		sub("statistics", "seasonStatistics")
	case "calendar":
		sub("series", "series")
	case "queuePage":
		list("records", "queueRecord")
	case "queueRecord":
		sub("series", "series")
		sub("episode", "episode")
		sub("quality", "quality")
		sub("language", "language")
		enum(t, spec, where+".status", "queueStatus", obj["status"])
		enum(t, spec, where+".trackedDownloadState", "trackedDownloadState", obj["trackedDownloadState"])
		enum(t, spec, where+".trackedDownloadStatus", "trackedDownloadStatus", obj["trackedDownloadStatus"])
		enum(t, spec, where+".protocol", "protocol", obj["protocol"])
	case "quality":
		sub("quality", "qualityQuality")
		sub("revision", "revision")
	case "episodeFile":
		sub("quality", "quality")
	}
}

func enum(t *testing.T, spec lunaSea, where, name string, v any) {
	t.Helper()
	s, _ := v.(string)
	if !slices.Contains(spec.Enums[name], s) {
		t.Errorf("%s = %v, which LunaSea doesn't know (%v)", where, v, spec.Enums[name])
	}
}

// TestSonarrCompatLunaSea replays LunaSea's Sonarr requests (with the key
// as ?apikey=, as LunaSea sends it) and checks it can list the series, the
// calendar and the queue correctly.
func TestSonarrCompatLunaSea(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "testdata", "compat", "sonarr", "lunasea.json"))
	if err != nil {
		t.Fatal(err)
	}
	var spec lunaSea
	if err := json.Unmarshal(b, &spec); err != nil {
		t.Fatal(err)
	}
	w := newSeriesWorld(t, []testfakes.Release{
		{Title: "Undertow.S02E04.Harbour.Lights.1080p.WEB-DL.DDP5.1.H.264-NTb", Size: 2300 << 20, Age: 2 * time.Hour, Seeders: 140},
	})
	t.Parallel()
	w.qbit.Step = 0.0001 // stays downloading
	sr := w.addSeries(t, map[string]any{"tmdbId": 91001, "monitor": "all", "airTime": "21:00"})
	sid := sr["id"].(float64)
	eps := w.episodes(t, sid)
	var job map[string]any
	expect(t, w.c.do("POST", "/api/v1/series/"+jsonNum(sid)+"/search", map[string]any{"episodeIds": []float64{eps["S02E04"]["id"].(float64)}}, &job), http.StatusAccepted)
	// Downloading as StayArrwhile sees it, not only added to qBittorrent: the
	// queue says "queued" (with no time left) until the first poll after the
	// grab, and a busy machine read it before that poll (v0.4.0).
	waitFor(t, "S2E4 to be downloading", 15*time.Second, func() bool {
		var q struct{ Items []struct{ Status string } }
		w.c.do("GET", "/api/v1/queue", nil, &q)
		return len(w.qbit.Added()) == 1 && len(q.Items) == 1 && q.Items[0].Status == "downloading"
	})
	key := apiKey(t, w.c)

	get := func(name, p string, q map[string]string) any {
		t.Helper()
		v := url.Values{"apikey": {key}}
		for k, x := range q {
			v.Set(k, strings.ReplaceAll(x, "{seriesId}", jsonNum(sid)))
		}
		resp, err := http.Get(w.h.srv.URL + spec.Base + strings.ReplaceAll(p, "{seriesId}", jsonNum(sid)) + "?" + v.Encode())
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(resp.Body)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("%s: %d %s", name, resp.StatusCode, body)
		}
		var out any
		if err := json.Unmarshal(body, &out); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		return out
	}
	got := map[string]any{}
	for _, rq := range spec.Requests {
		out := get(rq.Name, rq.Path, rq.Query)
		got[rq.Name] = out
		var shape string
		switch {
		case len(rq.Array) > 0:
			_ = json.Unmarshal(rq.Array, &shape)
			list, ok := out.([]any)
			if !ok {
				t.Fatalf("%s: want an array, got %T", rq.Name, out)
			}
			for i, x := range list {
				need(t, spec, rq.Name+"["+jsonNum(float64(i))+"]", shape, x.(map[string]any))
			}
		default:
			obj, ok := out.(map[string]any)
			if !ok {
				t.Fatalf("%s: want an object, got %T", rq.Name, out)
			}
			var keys []string
			if json.Unmarshal(rq.Object, &keys) == nil {
				spec.Shapes["_"+rq.Name] = keys
				shape = "_" + rq.Name
			} else {
				_ = json.Unmarshal(rq.Object, &shape)
			}
			need(t, spec, rq.Name, shape, obj)
		}
	}

	// The series list: Undertow with both seasons and real counts.
	list := got["series"].([]any)
	if len(list) != 1 {
		t.Fatalf("series = %v", list)
	}
	s := list[0].(map[string]any)
	st := s["statistics"].(map[string]any)
	if s["title"] != "Undertow" || s["tvdbId"].(float64) != 401001 || s["seriesType"] != "standard" || len(s["seasons"].([]any)) != 2 ||
		st["totalEpisodeCount"].(float64) != 14 || st["episodeFileCount"].(float64) != 0 || s["airTime"] != "21:00" || s["network"] != "Harbour One" {
		t.Fatalf("series = %v", s)
	}
	if got["status"].(map[string]any)["appName"] != "Sonarr" {
		t.Fatalf("status = %v", got["status"])
	}
	// The calendar: this week's episodes, each with its series.
	cal := got["calendar"].([]any)
	var titles []string
	for _, x := range cal {
		e := x.(map[string]any)
		titles = append(titles, e["series"].(map[string]any)["title"].(string)+" "+jsonNum(e["seasonNumber"].(float64))+"x"+jsonNum(e["episodeNumber"].(float64))+" "+e["title"].(string))
	}
	if strings.Join(titles, "; ") != "Undertow 2x5 Low Water; Undertow 2x6 Fog Bell" {
		t.Fatalf("calendar = %v", titles)
	}
	if cal[0].(map[string]any)["airDateUtc"] != "2026-11-20T21:00:00Z" {
		t.Fatalf("S2E5 airs %v", cal[0].(map[string]any)["airDateUtc"])
	}
	// The queue: the S2E4 download, with its series and episode.
	q := got["queue"].(map[string]any)
	recs := q["records"].([]any)
	if q["totalRecords"].(float64) != 1 || len(recs) != 1 {
		t.Fatalf("queue = %v", q)
	}
	rec := recs[0].(map[string]any)
	ep := rec["episode"].(map[string]any)
	if rec["title"] != "Undertow.S02E04.Harbour.Lights.1080p.WEB-DL.DDP5.1.H.264-NTb" || ep["episodeNumber"].(float64) != 4 ||
		ep["title"] != "Harbour Lights" || rec["series"].(map[string]any)["title"] != "Undertow" || rec["status"] != "downloading" ||
		rec["quality"].(map[string]any)["quality"].(map[string]any)["name"] != "WEBDL-1080p" || rec["downloadClient"] != "qBittorrent" {
		t.Fatalf("queue record = %v", rec)
	}
	if len(got["queueDetails"].([]any)) != 1 {
		t.Fatalf("queue/details = %v", got["queueDetails"])
	}
	// Missing: the aired episodes without files, newest first.
	missing := got["missing"].(map[string]any)
	// S1E1–6 and S2E1–4 (S2E4 is downloading but has no file yet, as in Sonarr).
	if missing["totalRecords"].(float64) != 10 {
		t.Fatalf("wanted/missing = %v", missing["totalRecords"])
	}
	first := missing["records"].([]any)[0].(map[string]any)
	if first["seasonNumber"].(float64) != 2 || first["episodeNumber"].(float64) != 4 || first["series"] == nil {
		t.Fatalf("newest missing = %v", first)
	}
	// Commands work as LunaSea sends them.
	tool := w.h.client()
	tool.key = key
	var cmd map[string]any
	expect(t, tool.do("POST", "/sonarr/api/v3/command", map[string]any{"name": "SeriesSearch", "seriesId": sid}, &cmd), http.StatusCreated)
	if cmd["name"] != "SeriesSearch" || cmd["status"] == nil {
		t.Fatalf("command = %v", cmd)
	}
	expect(t, tool.do("GET", "/sonarr/api/v3/command/"+jsonNum(cmd["id"].(float64)), nil, nil), http.StatusOK)
	// The series paths answer at the /api/v3 root too; calendar there is Radarr's.
	expect(t, tool.do("GET", "/api/v3/series", nil, &list), http.StatusOK)
	if len(list) != 1 {
		t.Fatalf("root /api/v3/series = %v", list)
	}
	// Without a key: Sonarr's 401.
	expect(t, w.h.client().do("GET", "/sonarr/api/v3/series", nil, nil), http.StatusUnauthorized)
}
