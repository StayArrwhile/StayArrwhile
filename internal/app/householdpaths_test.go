package app_test

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// pathsIn lists every string in a decoded JSON answer that names a place
// under root, with where in the answer it sits.
func pathsIn(v any, root string, at string) []string {
	var out []string
	switch x := v.(type) {
	case map[string]any:
		for k, e := range x {
			out = append(out, pathsIn(e, root, at+"."+k)...)
		}
	case []any:
		for i, e := range x {
			out = append(out, pathsIn(e, root, fmt.Sprintf("%s[%d]", at, i))...)
		}
	case string:
		if strings.Contains(filepath.ToSlash(x), filepath.ToSlash(root)) {
			out = append(out, at+" = "+x)
		}
	}
	return out
}

// Where titles are on disk is the owner's and admins' (v0.3.2, R7-5): a
// member's answers for a film and a series carry no path at all, even
// while they move to another root folder (item 159 A-4: movingTo named the
// destination root).
func TestTheHouseholdSeesNoPathWhileATitleMoves(t *testing.T) {
	w := newMoveWorld(t)
	film, _ := w.filmOnDisk(t, 812001)
	tv2 := filepath.Join(w.media, "tv2")
	var rf, sr map[string]any
	expect(t, w.c.do("POST", "/api/v1/root-folders", map[string]any{"kind": "tv", "path": tv2, "createMissing": true}, &rf), http.StatusCreated)
	expect(t, w.c.do("POST", "/api/v1/series", map[string]any{"tmdbId": 91011, "monitored": true, "search": false}, &sr), http.StatusCreated)
	series := int64(sr["id"].(float64))
	if err := os.MkdirAll(filepath.FromSlash(sr["path"].(string)), 0o755); err != nil {
		t.Fatal(err)
	}

	hold := make(chan struct{})
	w.d.set(func(d *moveDisk) { d.hold = hold })
	defer close(hold)
	w.bulk(t, "/api/v1/films/bulk", map[string]any{"ids": []int64{film}, "change": map[string]any{"action": "rootFolder", "rootFolderId": w.root2}}, http.StatusOK)
	w.bulk(t, "/api/v1/series/bulk", map[string]any{"ids": []int64{series}, "change": map[string]any{"action": "rootFolder", "rootFolderId": rf["id"]}}, http.StatusOK)
	waitFor(t, "both moves to start", 10*time.Second, func() bool {
		var f, s map[string]any
		w.c.do("GET", fmt.Sprintf("/api/v1/films/%d", film), nil, &f)
		w.c.do("GET", fmt.Sprintf("/api/v1/series/%d", series), nil, &s)
		return f["movingTo"] != nil && s["movingTo"] != nil
	})

	member, samID := invite(t, w.h, w.c, "Sam", "member")
	expect(t, w.c.do("PATCH", fmt.Sprintf("/api/v1/users/%d", samID), map[string]any{"pages": []string{"overview", "films", "series"}}, nil), http.StatusOK)
	for _, p := range []string{
		fmt.Sprintf("/api/v1/films/%d", film),
		fmt.Sprintf("/api/v1/series/%d", series),
		fmt.Sprintf("/api/v1/series/%d/episodes", series),
	} {
		var v any
		expect(t, member.do("GET", p, nil, &v), http.StatusOK)
		if leaks := pathsIn(v, w.media, ""); len(leaks) > 0 {
			t.Errorf("GET %s tells a member where things are on disk:\n%s", p, strings.Join(leaks, "\n"))
		}
	}
}
