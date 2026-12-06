package app_test

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/app"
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
				if r.Code == "unknown_item" || r.Code == "ambiguous_item" {
					out[d.Candidate.Title] += r.Code + ": " + r.Message
				}
			}
		}
		return out
	}
	// Can't tell which: ambiguous_item, which Override may take. It isn't
	// another film (unknown_item), which nothing may.
	const ambiguous = "No year in the name, and there's more than one film called Northlight (1987, 2024)"
	if got := reasons(northlight)[searched]; !strings.Contains(got, "ambiguous_item: "+ambiguous) || strings.Contains(got, "unknown_item") {
		t.Fatalf("%s for Northlight (2024): %q, want ambiguous_item alone: %q", searched, got, ambiguous)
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
	// its year-less name is refused in words, never taken on a guess; but
	// the owner may still take it with Override.
	if _, err := w.h.app.DB.SQL.Exec(`DELETE FROM metadata_cache WHERE key LIKE 'tmdb:/search/movie%'`); err != nil {
		t.Fatal(err)
	}
	w.tmdb.SetFailWith(http.StatusServiceUnavailable)
	const unasked = "ambiguous_item: No year in the name, and TMDB couldn't be asked whether another film is called Kestrel"
	if got := reasons(kestrel)[only]; !strings.Contains(got, unasked) || strings.Contains(got, "unknown_item") {
		t.Fatalf("%s with TMDB down: %q, want %q alone", only, got, unasked)
	}

	// No TMDB key at all: there's no TMDB to ask, so the library's own
	// films are the whole check, and the only Kestrel takes its name.
	w.tmdb.SetFailWith(0)
	if err := w.h.app.Secrets.Delete(context.Background(), app.TMDBKeyRef); err != nil {
		t.Fatal(err)
	}
	if _, err := w.h.app.DB.SQL.Exec(`DELETE FROM metadata_cache WHERE key LIKE 'tmdb:/search/movie%'`); err != nil {
		t.Fatal(err)
	}
	if got, ok := reasons(kestrel)[only]; !ok || got != "" {
		t.Fatalf("%s with no TMDB key: %q (listed %v), want it taken on the library's check", only, got, ok)
	}
}

// A year-less film name that can't be told from another film is never
// grabbed by itself, but the owner knows which it is: Override grabs it,
// and the import takes it for the film it was grabbed for, without asking
// the same question again. (It was unknown_item, which nothing overrides.)
func TestAYearlessFilmNameCanBeOverridden(t *testing.T) {
	t.Parallel()
	name := "Northlight.1080p.BluRay.x264-GRP"
	w := newFilmWorld(t, []testfakes.Release{{Title: name, Size: 2 << 20, Age: 48 * time.Hour, Seeders: 40,
		Files: []testfakes.TorrentFile{{Path: name + ".mkv", Size: 2 << 20}}}}, nil)
	w.tmdb.AddFilm(testfakes.Film{ID: 401987, IMDb: "tt4019870", Title: "Northlight", Year: 1987, Runtime: 95, Language: "en",
		Overview: "A trawler's crew and a lighthouse that shouldn't be lit.", Digital: "1988-02-01", Status: "Released"})
	id := w.addFilm(t, 812001)

	var res struct {
		Decisions []struct {
			Candidate  struct{ Title, GUID string }
			Rejections []struct{ Code, Message string }
		}
	}
	expect(t, w.c.do("GET", "/api/v1/films/"+jsonNum(float64(id))+"/releases", nil, &res), http.StatusOK)
	guid := ""
	for _, d := range res.Decisions {
		if d.Candidate.Title != name {
			continue
		}
		guid = d.Candidate.GUID
		var codes []string
		for _, r := range d.Rejections {
			codes = append(codes, r.Code)
		}
		if !slices.Contains(codes, "ambiguous_item") || slices.Contains(codes, "unknown_item") {
			t.Fatalf("%s: %v, want ambiguous_item, which Override may take", name, codes)
		}
	}
	if guid == "" {
		t.Fatalf("%s wasn't listed", name)
	}
	expect(t, w.c.do("POST", "/api/v1/films/"+jsonNum(float64(id))+"/releases/grab", map[string]any{"guid": guid}, nil), http.StatusCreated)
	waitFor(t, "the overridden release imported for Northlight (2024)", 20*time.Second, func() bool {
		var status, blocked string
		_ = w.h.app.DB.SQL.QueryRow(`SELECT status, COALESCE(blocked_json, '') FROM downloads WHERE title = ?`, name).Scan(&status, &blocked)
		if status == "blocked" {
			t.Fatalf("the import asked again which film it is: %s", blocked)
		}
		return status == "imported"
	})
}
