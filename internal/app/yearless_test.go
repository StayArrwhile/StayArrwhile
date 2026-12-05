package app_test

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
)

// Item 149 (audit R1-10's remainder): a film release with no year in its
// name ("Dune.2160p…") was taken for the library's only film of that title
// even when TMDB knows another (a remake), and imported as it. It's now
// taken only when TMDB knows no other film of that title, or the indexer's
// id says which; the importer asks the same of a download grabbed before.
func TestYearlessFilmNameNeedsAnOnlyTitle(t *testing.T) {
	file := func(name string) []testfakes.TorrentFile {
		return []testfakes.TorrentFile{{Path: name + ".mkv", Size: 2 << 20}}
	}
	searched := "Northlight.1080p.BluRay.x264-GRP"
	beforeUpgrade := "Northlight.1080p.WEB-DL.DDP5.1.H.264-GRP"
	only := "Kestrel.1080p.BluRay.x264-GRP"
	w := newFilmWorld(t, []testfakes.Release{
		{Title: searched, Size: 2 << 20, Age: 48 * time.Hour, Seeders: 40, Files: file(searched)},
		{Title: beforeUpgrade, Size: 2 << 20, Age: 48 * time.Hour, Seeders: 40, Files: file(beforeUpgrade)},
		{Title: only, Size: 2 << 20, Age: 48 * time.Hour, Seeders: 40, Files: file(only)},
	}, nil)
	northlight := jsonNum(float64(w.addFilm(t, 812001)))
	kestrel := jsonNum(float64(w.addFilm(t, 812003)))

	// Grabbed while TMDB knew one Northlight (or by v0.4.3, which didn't ask).
	w.qbit.Stick(beforeUpgrade, testfakes.Stuck{State: "downloading", Seeds: 12, Speed: 1 << 20})
	expect(t, w.c.do("GET", "/api/v1/films/"+northlight+"/releases", nil, nil), http.StatusOK)
	expect(t, w.c.do("POST", "/api/v1/films/"+northlight+"/releases/grab", map[string]any{"guid": w.torznab.URL + "/details/1"}, nil), http.StatusCreated)

	// Then TMDB learns of an older Northlight (and its answer is read anew);
	// the library holds only 2024's.
	w.tmdb.AddFilm(testfakes.Film{ID: 401987, IMDb: "tt4019870", Title: "Northlight", Year: 1987, Runtime: 95, Language: "en",
		Overview: "A trawler's crew and a lighthouse that shouldn't be lit.", Digital: "1988-02-01", Status: "Released"})
	if _, err := w.h.app.DB.SQL.Exec(`DELETE FROM metadata_cache WHERE key LIKE 'tmdb:/search/movie%'`); err != nil {
		t.Fatal(err)
	}

	reasons := func(id string) map[string]string {
		t.Helper()
		var res struct {
			Decisions []struct {
				Candidate  struct{ Title, GUID string }
				Rejections []struct{ Code, Message string }
			}
		}
		expect(t, w.c.do("GET", "/api/v1/films/"+id+"/releases", nil, &res), http.StatusOK)
		out := map[string]string{}
		for _, d := range res.Decisions {
			out[d.Candidate.Title] += ""
			for _, r := range d.Rejections {
				if r.Code == "unknown_item" {
					out[d.Candidate.Title] += r.Message
				}
			}
		}
		return out
	}
	const ambiguous = "No year in the name, and there's more than one film called Northlight (1987, 2024)"
	if got := reasons(northlight)[searched]; !strings.Contains(got, ambiguous) {
		t.Fatalf("%s for Northlight (2024): %q, want %q", searched, got, ambiguous)
	}
	if got, ok := reasons(kestrel)[only]; !ok || got != "" {
		t.Fatalf("%s for the only Kestrel: %q (listed %v), want it taken", only, got, ok)
	}

	// The download grabbed before is blocked at import, with the reason and
	// Import anyway.
	w.qbit.Unstick(beforeUpgrade)
	var blocked string
	waitFor(t, "the import to wait in Needs you", 20*time.Second, func() bool {
		var status string
		_ = w.h.app.DB.SQL.QueryRow(`SELECT status, blocked_json FROM downloads WHERE title = ?`, beforeUpgrade).Scan(&status, &blocked)
		return status == "blocked" || status == "imported"
	})
	if !strings.Contains(blocked, ambiguous) || !strings.Contains(blocked, `"import_anyway"`) {
		t.Fatalf("the import wasn't blocked with the reason: %s", blocked)
	}

	// TMDB can't be asked: the only Kestrel can't be told from another, so
	// its year-less name is refused in words, never taken on a guess.
	if _, err := w.h.app.DB.SQL.Exec(`DELETE FROM metadata_cache WHERE key LIKE 'tmdb:/search/movie%'`); err != nil {
		t.Fatal(err)
	}
	w.tmdb.SetFailWith(http.StatusServiceUnavailable)
	const unasked = "No year in the name, and TMDB couldn't be asked whether another film is called Kestrel"
	if got := reasons(kestrel)[only]; !strings.Contains(got, unasked) {
		t.Fatalf("%s with TMDB down: %q, want %q", only, got, unasked)
	}
}
