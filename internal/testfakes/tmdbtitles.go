package testfakes

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
)

// What a title's page asks TMDB for (v0.3.2, F24): crew beside the cast,
// the trailer, logo art, a person and their titles. All invented.

// The fixture people: the same six actors, one director, one writer and
// one creator on every title, each with one id.
const (
	CastID     = 7000000 // Ada Marsh; the other five follow
	DirectorID = 7900001 // Morgan Quill
	WriterID   = 7900002 // Corin Vale
	CreatorID  = 7900003 // Wyn Carrow (series)
)

// Today is the fixtures' day (docs/design/fixtures.md), for "last aired".
const Today = "2026-11-20"

// LightLogo and DarkLogo are the two fixture titles with logo art: Glass
// Harbour's is pale (it reads on a dark ground), Kestrel's is nearly black
// (it doesn't, so the page keeps the text title).
const (
	LightLogo = "/l812002.png"
	DarkLogo  = "/l812003.png"
)

// Listed is how many fixture titles TMDB's lists show (the quiet ones are
// found by id and by search only).
func Listed() int {
	n := 0
	for _, f := range Films {
		if !f.Quiet {
			n++
		}
	}
	for _, sh := range Shows {
		if !sh.Quiet {
			n++
		}
	}
	return n
}

// discDate is a film's disc release: seven weeks after digital.
func discDate(digital string) string {
	if len(digital) < 10 {
		return digital
	}
	y, m, d := 0, 0, 0
	_, _ = fmt.Sscanf(digital, "%d-%d-%d", &y, &m, &d)
	m += 2
	if m > 12 {
		m -= 12
		y++
	}
	if d > 28 {
		d = 28
	}
	return fmt.Sprintf("%04d-%02d-%02d", y, m, d)
}

// lastAired is the latest episode that has aired by Today.
func (sh Show) lastAired() string {
	last := ""
	for _, s := range sh.Seasons {
		for _, e := range s.Episodes {
			if e.AirDate <= Today && e.AirDate > last {
				last = e.AirDate
			}
		}
	}
	return last
}

// titleExtras adds what append_to_response asked for: credits, videos
// (the trailer) and images (logo art).
func titleExtras(m map[string]any, appendTo string, id int, tv bool, title string) {
	want := func(k string) bool {
		for _, p := range strings.Split(appendTo, ",") {
			if strings.TrimSpace(p) == k {
				return true
			}
		}
		return false
	}
	if want("credits") {
		m["credits"] = map[string]any{"cast": cast(id, tv), "crew": crew(id)}
	}
	if want("videos") {
		vids := []map[string]any{}
		// Every fifth title has no trailer, as on TMDB.
		if id%5 != 0 {
			vids = append(vids,
				map[string]any{"iso_639_1": "en", "iso_3166_1": "US", "name": title + " | Behind the scenes", "key": fmt.Sprintf("bts%08d", id%100000000),
					"site": "YouTube", "size": 1080, "type": "Featurette", "official": true, "published_at": "2024-01-10T15:00:00.000Z", "id": fmt.Sprintf("v0%d", id)},
				map[string]any{"iso_639_1": "en", "iso_3166_1": "US", "name": title + " | Official trailer", "key": fmt.Sprintf("trl%08d", id%100000000),
					"site": "YouTube", "size": 1080, "type": "Trailer", "official": true, "published_at": "2024-01-02T15:00:00.000Z", "id": fmt.Sprintf("v1%d", id)},
			)
		}
		m["videos"] = map[string]any{"results": vids}
	}
	if want("images") {
		logos := []map[string]any{}
		for _, l := range []string{LightLogo, DarkLogo} {
			if l == fmt.Sprintf("/l%d.png", id) {
				logos = append(logos, map[string]any{"aspect_ratio": 3.0, "height": 200, "width": 600, "iso_639_1": "en", "file_path": l, "vote_average": 5.3, "vote_count": 3})
			}
		}
		m["images"] = map[string]any{"logos": logos, "posters": []any{}, "backdrops": []any{}}
	}
}

// extrasOnly answers a title page's extras (cast and crew, the trailer)
// for a title the fake has no details of: the fixture *arr library's own
// films and series, whose ids are the old apps'. Their details stay
// unknown (a metadata refresh still finds nothing, as before v0.3.2), but
// their pages have a cast. It reports whether it answered.
func extrasOnly(w http.ResponseWriter, appendTo string, id int, tv bool) bool {
	if id <= 0 || !strings.Contains(appendTo, "credits") {
		return false
	}
	m := map[string]any{"id": id}
	titleExtras(m, appendTo, id, tv, "This title")
	if tv {
		m["created_by"] = []map[string]any{{"id": CreatorID, "name": "Wyn Carrow", "profile_path": "/c-creator.jpg", "credit_id": fmt.Sprintf("6d%06d", id)}}
	}
	_ = json.NewEncoder(w).Encode(m)
	return true
}

type fakePerson struct {
	id          int
	name, dept  string
	profilePath any
	job, role   string
}

func fixturePeople() []fakePerson {
	names := []string{"Ada Marsh", "Tom Reed", "Ivy Cole", "Owen Hart", "June Vale", "Rex Dunmore"}
	roles := []string{"Keeper", "Harbourmaster", "Navigator", "The Stranger", "Cook", "Radio Operator"}
	var out []fakePerson
	for i, n := range names {
		out = append(out, fakePerson{id: CastID + i, name: n, dept: "Acting", profilePath: fmt.Sprintf("/c-actor-%d.jpg", i), role: roles[i]})
	}
	return append(out,
		fakePerson{id: DirectorID, name: "Morgan Quill", dept: "Directing", job: "Director"},
		fakePerson{id: WriterID, name: "Corin Vale", dept: "Writing", profilePath: "/c-writer.jpg", job: "Screenplay"},
		fakePerson{id: CreatorID, name: "Wyn Carrow", dept: "Writing", profilePath: "/c-creator.jpg", job: "Creator"},
	)
}

// servePerson answers /person/{id} with combined_credits: the fixture
// people are on every fixture title, so a person's page has titles the
// library has and titles it doesn't.
func (t *TMDB) servePerson(w http.ResponseWriter, id int) {
	for _, p := range fixturePeople() {
		if p.id != id {
			continue
		}
		var castOf, crewOf []map[string]any
		add := func(m map[string]any) {
			if p.job == "" {
				m["character"] = p.role
				castOf = append(castOf, m)
				return
			}
			m["job"], m["department"] = p.job, p.dept
			crewOf = append(crewOf, m)
		}
		if p.id != CreatorID {
			for i, f := range t.Films {
				add(t.filmListItem(f, i, true))
			}
		}
		for i, sh := range t.Shows {
			add(sh.listItem(i, true))
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id": p.id, "name": p.name, "known_for_department": p.dept, "profile_path": p.profilePath,
			"biography": p.name + " has worked along the same invented coast for twenty years, on both sides of the camera.\n\nA second paragraph that the page doesn't need.",
			"birthday":  "1978-04-12", "deathday": nil, "place_of_birth": "Porthmoor", "popularity": 12.5,
			"combined_credits": map[string]any{"cast": nonNil(castOf), "crew": nonNil(crewOf)},
		})
		return
	}
	w.WriteHeader(http.StatusNotFound)
	_, _ = w.Write([]byte(`{"success":false,"status_code":34,"status_message":"The resource you requested could not be found."}`))
}
