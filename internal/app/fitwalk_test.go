package app_test

// Whether a file fits its profile, why not, what a replace took out and the
// file's score are the owner's and admins' business: the household sees no
// scores, formats or profiles. TestAMemberIsToldNothingOfFit walks every
// read a household member may make, as openapi.yaml lists them, and the
// member's live event stream, over a library where each of those things is
// there to tell.

import (
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/events"
	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
	"github.com/stayarrwhile/stayarrwhile/internal/users"
)

// fitKeys are the fields that tell whether a file fits its profile, and the
// score behind it.
var fitKeys = []string{"misfit", "misfits", "misfitEpisodes", "fit", "replaced", "kept", "reasons", "fromReasons", "fromRelease",
	"fileScore", "cfScore"}

// fitTitle is one title of the walked library.
type fitTitle struct {
	kind, title string
	id, tmdb    int64
}

// A film whose file doesn't fit and is kept as it is, a film whose file was
// replaced by a copy that fits, and a series with an episode that doesn't
// fit. The owner, on the reads a member may make, is told each fit field;
// the member, with every page, is told none of them, on any read or on the
// live stream.
func TestAMemberIsToldNothingOfFit(t *testing.T) {
	t.Parallel()
	big, small := "Northlight.2024.1080p.BluRay.DTS-HD.MA.7.1.x264-GRP", "Northlight.2024.1080p.BluRay.x264-SPARKS"
	pack := "Undertow.S01.1080p.WEB-DL.DDP5.1.H.264-GRP"
	var files []testfakes.TorrentFile
	for n := 1; n <= 6; n++ {
		size := int64(1 << 30)
		if n == 3 {
			size = 20 << 30
		}
		files = append(files, testfakes.TorrentFile{Path: fmt.Sprintf("Undertow.S01E%02d.1080p.WEB-DL.DDP5.1.H.264-GRP.mkv", n), Size: size})
	}
	w := newSeriesWorld(t, []testfakes.Release{
		sized(big, 42_390_678_232, 812001),
		sized(small, 8<<30, 812001),
		sized("Glass.Harbour.2025.1080p.BluRay.DTS-HD.MA.7.1.x264-GRP", 42_390_678_232, 812002),
		{Title: pack, Size: 25 << 30, Age: 72 * time.Hour, Seeders: 50, TVDbID: 401001, Files: files},
	})
	// The member, with every page, and their stream from the start.
	sam, samID := invite(t, w.h, w.c, "Sam", "member")
	expect(t, w.c.do("PATCH", fmt.Sprintf("/api/v1/users/%d", samID), map[string]any{"pages": users.AllPages}, nil), http.StatusOK)
	theirs, ours := gather(t, stream(t, w.h, sam), "test.marker"), gather(t, stream(t, w.h, w.c), "test.marker")

	w.torznab.Hide(map[int]bool{1: true}) // only the big copy is out at first
	tvMax(t, w, "WEBDL-1080p", 0)         // no limit while the pack comes in
	northlight := addWithFile(t, w.filmWorld, 812001, "HD-1080p")
	harbour := addWithFile(t, w.filmWorld, 812002, "HD-1080p")
	sr := w.addSeries(t, map[string]any{"tmdbId": 91001, "monitor": "firstSeason", "profileId": w.profiles["TV HD-1080p"], "search": true})
	series := sr["id"].(float64)
	waitFor(t, "the season imported", 30*time.Second, func() bool {
		eps := w.episodes(t, series)
		for n := 1; n <= 6; n++ {
			if eps[fmt.Sprintf("S01E%02d", n)]["state"] != "ondisk" {
				return false
			}
		}
		return true
	})
	w.torznab.Hide(nil)

	// Both films stop fitting; Glass Harbour's file is kept as it is, and
	// Northlight's is replaced by a copy that fits.
	sizeFormatScore(t, w.filmWorld, "HD-1080p", -10000)
	waitMisfits(t, w.filmWorld, 2)
	expect(t, w.c.do("POST", "/api/v1/fit/keep", map[string]any{"kind": "film", "id": harbour, "kept": true}, nil), http.StatusOK)
	var rs replaceSearch
	expect(t, w.c.do("GET", fmt.Sprintf("/api/v1/films/%d/releases?replace=true", northlight), nil, &rs), http.StatusOK)
	guid, idx, title := rs.pick()
	if title != small {
		t.Fatalf("setup: the replace search offers %q", title)
	}
	expect(t, w.c.do("POST", fmt.Sprintf("/api/v1/films/%d/releases/grab", northlight), map[string]any{"guid": guid, "indexerId": idx, "replace": true}, nil), http.StatusCreated)
	waitFor(t, "the copy that fits in place", 30*time.Second, func() bool {
		file, _ := fileFitOf(t, w.filmWorld, northlight)
		return file["sceneName"] == small && file["replaced"] != nil
	})
	// An episode stops fitting.
	tvMax(t, w, "WEBDL-1080p", 130)
	waitFor(t, "S01E03 flagged", 15*time.Second, func() bool {
		f, _ := w.episodes(t, series)["S01E03"]["file"].(map[string]any)
		return f != nil && f["fit"] != nil
	})

	titles := []fitTitle{
		{kind: "film", title: "Northlight", id: northlight, tmdb: 812001},
		{kind: "film", title: "Glass Harbour", id: harbour, tmdb: 812002},
		{kind: "series", title: "Undertow", id: int64(series), tmdb: int64(sr["tmdbId"].(float64))},
	}
	member := matrixCaller{name: "Sam", role: "member", pages: users.AllPages, perms: users.DefaultPerms(users.RoleMember), signedIn: true}
	ownerTold := map[string]string{} // a fit field → where the owner was told it
	walked := 0
	for _, op := range matrixOps(t) {
		if op.method != http.MethodGet || op.id == "streamEvents" || !allowedFor(op, member) {
			continue
		}
		for _, target := range fitTargets(op, titles) {
			_, body := getJSON(t, w.c, target)
			told := fitTold(body)
			for k, at := range told {
				if _, ok := ownerTold[k]; !ok {
					ownerTold[k] = target + " " + at
				}
			}
			theirStatus, theirBody := getJSON(t, sam, target)
			walked++
			if len(told) > 0 && theirStatus != http.StatusOK {
				t.Errorf("setup: the member, with every page, can't read %s (%d), where the owner is told %v", target, theirStatus, slices.Sorted(maps.Keys(told)))
			}
			leaked := fitTold(theirBody)
			for _, k := range slices.Sorted(maps.Keys(leaked)) {
				t.Errorf("%s (%s) tells a member %q: %s", target, op.id, k, leaked[k])
			}
		}
	}
	// The walk reached every field: the owner was told each one somewhere.
	for _, k := range fitKeys {
		if _, ok := ownerTold[k]; !ok {
			t.Errorf("setup: no read told the owner %q, so the walk can't tell whether a member is told it", k)
		}
	}
	t.Logf("walked %d reads; the owner was told: %v", walked, ownerTold)

	// The live stream: the owner hears that fit changed, the member nothing
	// of it.
	w.h.app.Bus.Publish("test.marker", events.Everyone, nil)
	heard := false
	for _, ev := range ours() {
		heard = heard || ev.Type == "fit.changed"
	}
	if !heard {
		t.Error("setup: the owner's stream heard no fit.changed")
	}
	for _, ev := range theirs() {
		var data any
		_ = json.Unmarshal(ev.Data, &data)
		if strings.HasPrefix(ev.Type, "fit.") || len(fitTold(data)) > 0 {
			t.Errorf("the member's stream carries %s: %s", ev.Type, ev.Data)
		}
	}
}

// fitTargets are the addresses a GET operation is walked at: for each kind
// it takes (or none), once for each title of that kind, with the title's
// ids and name in the parameters that take them, and the matrix's samples
// in the rest; and again with each fit filter it has.
func fitTargets(op matrixOp, titles []fitTitle) []string {
	kinds := []string{""}
	for _, p := range op.params {
		if p.name == "kind" && len(p.enum) > 0 {
			kinds = p.enum
		}
	}
	section, _, _ := strings.Cut(strings.TrimPrefix(op.tmpl, "/"), "/")
	seen := map[string]bool{}
	var out []string
	for _, kind := range kinds {
		want := kind
		if want == "" {
			want = map[string]string{"films": "film", "series": "series"}[section]
		}
		var these []fitTitle
		for _, ti := range titles {
			if want == "" || ti.kind == want {
				these = append(these, ti)
			}
		}
		if len(these) == 0 {
			these = []fitTitle{{kind: kind}} // nothing of its kind in the library
		}
		for _, ti := range these {
			path := op.tmpl
			q := url.Values{}
			var filters []string
			for _, p := range op.params {
				v := p.sample
				switch {
				case p.name == "kind" && kind != "":
					v = kind
				case p.name == "tmdbId" && ti.tmdb != 0:
					v = fmt.Sprint(ti.tmdb)
				case p.name == "id" && ti.id != 0 && want != "":
					v = fmt.Sprint(ti.id)
				case (p.name == "q" || p.name == "term" || p.name == "title") && ti.title != "":
					v = ti.title
				}
				switch {
				case p.in == "path":
					path = strings.ReplaceAll(path, "{"+p.name+"}", url.PathEscape(v))
				case p.in == "query" && p.required:
					q.Set(p.name, v)
				case p.in == "query" && p.name == "fit" && len(p.enum) > 0:
					filters = append(filters, p.enum...)
				}
			}
			variants := []url.Values{q}
			for _, f := range filters {
				fq := url.Values{}
				for k, v := range q {
					fq[k] = v
				}
				fq.Set("fit", f)
				variants = append(variants, fq)
			}
			for _, v := range variants {
				target := "/api/v1" + path
				if len(v) > 0 {
					target += "?" + v.Encode()
				}
				if !seen[target] {
					seen[target] = true
					out = append(out, target)
				}
			}
		}
	}
	return out
}

// gather reads a stream as it comes, so a long test never leaves it full,
// and returns what waits for the marker event and gives what came before.
func gather(t *testing.T, ch <-chan sseEvent, marker string) func() []sseEvent {
	t.Helper()
	done := make(chan []sseEvent, 1)
	go func() {
		var out []sseEvent
		for ev := range ch {
			if ev.Type == marker {
				done <- out
				return
			}
			out = append(out, ev)
		}
		close(done) // the stream ended first
	}()
	return func() []sseEvent {
		t.Helper()
		select {
		case out, ok := <-done:
			if !ok {
				t.Fatalf("the stream ended before %s", marker)
			}
			return out
		case <-time.After(20 * time.Second):
			t.Fatalf("no %s on the stream", marker)
		}
		return nil
	}
}

// getJSON reads path as c, and its answer when that is JSON (nil when it
// isn't: an image, a calendar, a problem).
func getJSON(t *testing.T, c *client, path string) (int, any) {
	t.Helper()
	resp, err := c.http.Get(c.h.srv.URL + path)
	if err != nil {
		t.Fatalf("GET %s: %v", path, err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	var v any
	if !strings.HasPrefix(resp.Header.Get("Content-Type"), "application/json") || json.Unmarshal(b, &v) != nil {
		return resp.StatusCode, nil
	}
	return resp.StatusCode, v
}

// fitTold maps each fit field an answer tells to where it first does: a fit
// key with a value that says something (true, a number but 0, some text,
// an object, a list with something in it).
func fitTold(v any) map[string]string {
	out := map[string]string{}
	var walk func(at string, v any)
	walk = func(at string, v any) {
		switch x := v.(type) {
		case map[string]any:
			keys := make([]string, 0, len(x))
			for k := range x {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			for _, k := range keys {
				if _, done := out[k]; !done && slices.Contains(fitKeys, k) && says(x[k]) {
					out[k] = fmt.Sprintf("%s.%s = %.120v", at, k, x[k])
				}
				walk(at+"."+k, x[k])
			}
		case []any:
			for i, e := range x {
				walk(fmt.Sprintf("%s[%d]", at, i), e)
			}
		}
	}
	walk("", v)
	return out
}

// says reports whether a JSON value tells anything.
func says(v any) bool {
	switch x := v.(type) {
	case nil:
		return false
	case bool:
		return x
	case float64:
		return x != 0
	case string:
		return x != ""
	case []any:
		return len(x) > 0
	}
	return true
}
