package parser

import (
	"encoding/json"
	"os"
	"testing"
)

// TestDebugOne prints how one title parses: DBG="Some.Title.S01E01" go test -run TestDebugOne -v.
// DBG_KIND=tv or film narrows it, as the corpus does.
func TestDebugOne(t *testing.T) {
	title := os.Getenv("DBG")
	if title == "" {
		t.Skip()
	}
	clean := preClean(title)
	release := RemoveFileExtension(clean)
	for _, sub := range episodePreSubstitutions {
		release, _ = sub.apply(release)
	}
	simple := episodeSimpleTitleRe.replace(release, "")
	t.Logf("episode simple title %q", simple)
	n := 0
	for i, rx := range reportTitleRes {
		if ms := rx.findAll(simple); len(ms) > 0 {
			t.Logf("tv pattern %d matched %q title=%q season=%v episode=%v abs=%v",
				i, ms[0].String(), ms[0].group("title"), ms[0].all("season"), ms[0].all("episode"), ms[0].all("absoluteepisode"))
			if n++; n == 3 {
				break
			}
		}
	}
	var r Release
	switch os.Getenv("DBG_KIND") {
	case "tv":
		r, _ = parse(title, true, false)
	case "film":
		r, _ = parse(title, false, true)
	default:
		r = Parse(title)
	}
	b, _ := json.MarshalIndent(r, "", " ")
	t.Log(string(b))
}
