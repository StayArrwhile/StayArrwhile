package app_test

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
)

// TestInteractiveSearchJudgesAnUntaggedReleaseByWhatsKnown is item 174 as
// the owner saw it: Snowpiercer's interactive search refused nearly every
// release with "Wrong language: Korean, profile wants English", Blu-ray
// rips certainly in English among them, because its TMDB original
// language is Korean. Ironwake stands for it here (Korean original, spoken
// mostly in English), Tidehouse for a film really in Korean. With the
// owner's English profile, an untagged Ironwake release is taken, one that
// says KOREAN is refused as before, and an untagged Tidehouse release is
// refused in words that say what's known rather than state a guess.
func TestInteractiveSearchJudgesAnUntaggedReleaseByWhatsKnown(t *testing.T) {
	rel := func(title string) testfakes.Release {
		return testfakes.Release{Title: title, Size: 9 << 30, Age: 200 * time.Hour, Seeders: 40}
	}
	w := newFilmWorld(t, []testfakes.Release{
		rel("Ironwake.2013.1080p.BluRay.x264-SPARKS"),
		rel("Ironwake.2013.KOREAN.1080p.BluRay.x264-HANDJOB"),
		rel("Tidehouse.2019.1080p.BluRay.x264-SPARKS"),
	}, nil)
	t.Parallel()
	var prof map[string]any
	pid := jsonNum(float64(w.profiles["HD-1080p"]))
	expect(t, w.c.do("GET", "/api/v1/profiles/"+pid, nil, &prof), http.StatusOK)
	prof["language"] = "english"
	expect(t, w.c.do("PUT", "/api/v1/profiles/"+pid, prof, nil), http.StatusOK)

	reasons := func(id int64) map[string]string {
		t.Helper()
		var res struct {
			Decisions []struct {
				Candidate  struct{ Title string }
				Rejections []struct{ Code, Message string }
			}
		}
		expect(t, w.c.do("GET", "/api/v1/films/"+jsonNum(float64(id))+"/releases", nil, &res), http.StatusOK)
		out := map[string]string{}
		for _, d := range res.Decisions {
			out[d.Candidate.Title] += ""
			for _, r := range d.Rejections {
				out[d.Candidate.Title] += r.Code + ": " + r.Message + ";"
			}
		}
		return out
	}

	iron := reasons(w.addFilm(t, testfakes.IronwakeID))
	if r, ok := iron["Ironwake.2013.1080p.BluRay.x264-SPARKS"]; !ok || r != "" {
		t.Errorf("Ironwake, untagged: shown %v, rejections %q; want taken", ok, r)
	}
	if r := iron["Ironwake.2013.KOREAN.1080p.BluRay.x264-HANDJOB"]; !strings.Contains(r, "Wrong language: Korean, profile wants English") {
		t.Errorf("Ironwake, KOREAN: rejections %q", r)
	}
	tide := reasons(w.addFilm(t, testfakes.TidehouseID))
	if r := tide["Tidehouse.2019.1080p.BluRay.x264-SPARKS"]; !strings.Contains(r, "Names no language, and Tidehouse is in Korean; profile wants English") ||
		strings.Contains(r, "Wrong language") {
		t.Errorf("Tidehouse, untagged: rejections %q", r)
	}
}
