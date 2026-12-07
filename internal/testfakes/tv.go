package testfakes

import (
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Show is a fake TMDB series.
type Show struct {
	ID       int
	TVDbID   int
	IMDb     string
	Name     string
	First    string // first air date
	Status   string // Returning Series | Ended
	Type     string // Scripted | Talk Show | ...
	Language string
	Country  string
	Network  string
	Runtime  int
	Genres   []string
	Overview string
	Seasons  []Season
	// Cert is the GB content rating ("" = 15).
	Cert string
	// AbsoluteGroup, when set, is served as a type-2 episode group.
	AbsoluteGroup string
	AltTitles     []string
	// Quiet series are found by id and by search, but are in no list
	// (v0.3.2), so adding one changes no row.
	Quiet bool
	// Spoken are the ISO codes of its spoken languages (item 174); nil
	// serves the original language alone, as TMDB lists most titles.
	Spoken []string
}

// Season is a fake season.
type Season struct {
	Number   int
	Episodes []Ep
}

// Ep is a fake episode.
type Ep struct {
	Number  int
	Title   string
	AirDate string
	Type    string // standard | finale | mid_season
	// ID is the episode's TMDB id; 0 derives it from the show, season and
	// number. TMDB keeps an episode's id when it renumbers a season (a pilot
	// split in two shifts the rest), so a test that renumbers sets it to
	// the id the episode had (item 150).
	ID int
}

func weekly(first string, titles ...string) []Ep {
	d, _ := time.Parse("2006-01-02", first)
	out := make([]Ep, len(titles))
	for i, t := range titles {
		out[i] = Ep{Number: i + 1, Title: t, AirDate: d.AddDate(0, 0, 7*i).Format("2006-01-02"), Type: "standard"}
	}
	if len(out) > 0 {
		out[len(out)-1].Type = "finale"
	}
	return out
}

func numbered(first string, n int) []Ep {
	d, _ := time.Parse("2006-01-02", first)
	out := make([]Ep, n)
	for i := range out {
		out[i] = Ep{Number: i + 1, Title: fmt.Sprintf("Episode %d", i+1), AirDate: d.AddDate(0, 0, 7*i).Format("2006-01-02"), Type: "standard"}
	}
	out[n-1].Type = "finale"
	return out
}

// Shows are the fixture series (docs/design/fixtures.md; all invented). Today in
// the fixtures is Friday 20 November 2026.
var Shows = []Show{
	{ID: 91001, TVDbID: 401001, IMDb: "tt9910010", Name: "Undertow", First: "2025-10-03", Status: "Returning Series", Type: "Scripted",
		Language: "en", Country: "GB", Network: "Harbour One", Runtime: 52, Genres: []string{"Drama", "Mystery"},
		Overview: "A harbour town, a missing trawler and a family that keeps its secrets below the waterline.",
		Seasons: []Season{
			{1, weekly("2025-10-03", "Slipway", "The Lamp Room", "Neap", "Ground Swell", "Lee Shore", "Wreck Mark")},
			{2, weekly("2026-10-23", "Spring Tide", "The Breakwater", "Salt in the Wiring", "Harbour Lights", "Low Water", "Fog Bell", "Dead Reckoning", "Slack Water")},
		}},
	{ID: 91002, TVDbID: 401002, Name: "Paper Planets", First: "2026-10-02", Status: "Returning Series", Type: "Scripted", Language: "en",
		Country: "US", Network: "Kite Network", Runtime: 30, Genres: []string{"Comedy"}, Overview: "A paper-plane club takes itself far too seriously.",
		Seasons: []Season{{1, weekly("2026-10-02", "Fold One", "Dihedral", "Glide Ratio", "Trim", "Stall", "Crosswind", "Updraft", "Landfall")}}},
	{ID: 91003, TVDbID: 401003, Name: "Eleven Bells", First: "2023-11-02", Status: "Returning Series", Type: "Scripted", Language: "en",
		Country: "GB", Network: "Harbour One", Runtime: 58, Genres: []string{"Drama"}, Overview: "A clockmaker's family, a town that runs on time.",
		Seasons: []Season{
			{1, weekly("2023-11-02", "Chime", "Escapement", "Mainspring", "Pallet", "Strike", "Repeater")},
			{2, weekly("2024-11-07", "Quarter", "Half", "Hour", "Minute", "Second", "Midnight")},
			{3, weekly("2025-11-06", "Verge", "Anchor", "Detent", "Fusee", "Crown", "Hand")},
			{4, weekly("2026-11-26", "Toll", "Peal", "Knell", "Carillon", "Change", "Round", "Plain Hunt", "Grandsire")},
		}},
	{ID: 91004, TVDbID: 401004, Name: "Saltwater Kings", First: "2025-11-01", Status: "Returning Series", Type: "Scripted", Language: "en",
		Country: "GB", Network: "Harbour One", Runtime: 45, Genres: []string{"Drama"}, Overview: "Rival fishing families on a shrinking coast.",
		Seasons: []Season{
			{1, weekly("2025-11-01", "Net", "Line", "Hook", "Weight", "Float", "Catch")},
			{2, weekly("2026-11-21", "High Tide", "Undertow", "Riptide", "Ebb", "Flow", "Slack")},
		}},
	{ID: 91005, TVDbID: 401005, Name: "Signal Fires", First: "2025-09-21", Status: "Returning Series", Type: "Scripted", Language: "en",
		Country: "US", Network: "Kite Network", Runtime: 44, Genres: []string{"Drama"}, Overview: "Lighthouse keepers along a dark coast.",
		Seasons: []Season{
			{1, numbered("2025-09-21", 10)},
			{2, weekly("2026-09-27", "Kindling", "Tinder", "Spark", "Flint", "Steel", "Smoke", "Flare", "Beacon", "Ember", "Ash")},
		}},
	{ID: 91006, TVDbID: 401006, Name: "Low Orbit", First: "2026-10-12", Status: "Returning Series", Type: "Scripted", Language: "en",
		Country: "US", Network: "Kite Network", Runtime: 42, Genres: []string{"Science Fiction"}, Overview: "A crew that never quite leaves.",
		Seasons: []Season{{1, weekly("2026-10-12", "Liftoff", "Apogee", "Perigee", "Burn", "Drift", "Tether", "Deorbit", "Splashdown")}}},
	{ID: 91007, TVDbID: 401007, Name: "The Evening Tide", First: "2019-01-07", Status: "Returning Series", Type: "Talk Show", Language: "en",
		Country: "GB", Network: "Harbour One", Runtime: 30, Genres: []string{"Talk"}, Overview: "Guests, news and the tide times, weeknights.",
		Seasons: []Season{{2026, []Ep{
			{Number: 227, Title: "Mia Okafor", AirDate: "2026-11-16", Type: "standard"},
			{Number: 228, Title: "The Breakwater Band", AirDate: "2026-11-17", Type: "standard"},
			{Number: 229, Title: "Theo Marsh", AirDate: "2026-11-18", Type: "standard"},
			{Number: 230, Title: "Gale Warning", AirDate: "2026-11-19", Type: "standard"},
			{Number: 231, Title: "Harbour Lights Special", AirDate: "2026-11-20", Type: "standard"},
			{Number: 232, Title: "Sam Reyes", AirDate: "2026-11-23", Type: "standard"},
		}}}},
	{ID: 91008, TVDbID: 401008, Name: "Kite Runner Hana", First: "2024-04-06", Status: "Returning Series", Type: "Scripted", Language: "ja",
		Country: "JP", Network: "Tokyo Wind", Runtime: 24, Genres: []string{"Animation", "Action & Adventure"},
		Overview: "A girl who races kites across the rooftops of a windy city.", AbsoluteGroup: "kite-absolute",
		AltTitles: []string{"Tako Hashiri Hana"},
		Seasons: []Season{
			{1, numbered("2024-04-06", 12)},
			{2, numbered("2026-08-08", 12)},
		}},
	// Phase 6: a series to ask for on the phone (D2Phone), and a kids series.
	{ID: 91010, TVDbID: 401010, Name: "Salt Flats Radio", First: "2026-10-05", Status: "Returning Series", Type: "Scripted", Language: "en",
		Country: "GB", Network: "Harbour One", Runtime: 40, Genres: []string{"Drama"}, Overview: "A pirate radio station broadcasts from the salt flats.",
		Cert: "12", Seasons: []Season{{1, weekly("2026-10-05", "Carrier", "Static", "Squelch", "Sideband", "Call Sign", "Dead Air")}}},
	{ID: 91011, TVDbID: 401011, Name: "Paper Boats", First: "2025-04-02", Status: "Ended", Type: "Scripted", Language: "en",
		Country: "GB", Network: "Harbour Kids", Runtime: 11, Genres: []string{"Kids"}, Overview: "Folded boats sail the gutters after rain.",
		Cert: "U", Seasons: []Season{{1, weekly("2025-04-02", "Puddle", "Drain", "Stream", "River", "Estuary", "Sea")}}},
	// v0.3.2: a long-running series (15 seasons and specials) for the title
	// page's Season menu. Quiet: in no list, so no row or count changes.
	{ID: LongShowID, TVDbID: 401020, IMDb: "tt9910200", Name: "The Long Watch", First: "2012-09-07", Status: "Returning Series", Type: "Scripted",
		Language: "en", Country: "GB", Network: "Harbour One", Runtime: 47, Genres: []string{"Drama", "Crime"},
		Overview: "A coastguard station through fifteen winters: the calls that come in, and the ones that don't.",
		Quiet:    true, Seasons: longWatchSeasons()},
}

// LongShowID is the fake TMDB's id of The Long Watch.
const LongShowID = 91020

func longWatchSeasons() []Season {
	out := []Season{{0, []Ep{
		{Number: 1, Title: "The First Watch (pilot)", AirDate: "2012-06-01", Type: "standard"},
		{Number: 2, Title: "Christmas at the Station", AirDate: "2018-12-25", Type: "standard"},
		{Number: 3, Title: "Ten Winters", AirDate: "2022-09-02", Type: "standard"},
	}}}
	for n := 1; n <= 14; n++ {
		out = append(out, Season{n, numbered(fmt.Sprintf("%d-09-07", 2011+n), 8)})
	}
	// Season 15 is airing: seven of eight have aired by the fixtures' today.
	return append(out, Season{15, numbered("2026-10-09", 8)})
}

// episodeOverviews are the fixture summaries (Undertow's second season, as
// drawn in the F25 proposal); other episodes have none, as on TMDB.
var episodeOverviews = map[string]string{
	"Spring Tide":        "The trawler Maren fails to come home, and the harbour closes ranks.",
	"The Breakwater":     "Ffion finds the logbook, and a page that has been cut out of it.",
	"Salt in the Wiring": "The power fails across the quay on the night the insurers arrive.",
	"Harbour Lights":     "A light that should be dark is seen from the breakwater.",
}

func (sh Show) resultJSON() map[string]any {
	return map[string]any{
		"id": sh.ID, "name": sh.Name, "original_name": sh.Name, "original_language": sh.Language, "first_air_date": sh.First,
		"overview": sh.Overview, "poster_path": fmt.Sprintf("/tvp%d.jpg", sh.ID), "backdrop_path": fmt.Sprintf("/tvb%d.jpg", sh.ID),
		"popularity": 40.0, "vote_average": 7.8, "origin_country": []string{sh.Country},
	}
}

func (sh Show) detailJSON() map[string]any {
	m := sh.resultJSON()
	var seasons []map[string]any
	for _, s := range sh.Seasons {
		name := fmt.Sprintf("Season %d", s.Number)
		if s.Number == 0 {
			name = "Specials"
		}
		seasons = append(seasons, map[string]any{"season_number": s.Number, "episode_count": len(s.Episodes), "air_date": s.Episodes[0].AirDate, "name": name})
	}
	var genres []map[string]any
	for _, g := range sh.Genres {
		genres = append(genres, map[string]any{"id": tvGenreIDs[g], "name": g})
	}
	var alts []map[string]any
	for _, a := range sh.AltTitles {
		alts = append(alts, map[string]any{"title": a, "iso_3166_1": sh.Country})
	}
	groups := []map[string]any{}
	if sh.AbsoluteGroup != "" {
		groups = append(groups, map[string]any{"id": sh.AbsoluteGroup, "name": "Absolute", "type": 2, "episode_count": 24, "group_count": 1})
	}
	m["status"], m["type"], m["episode_run_time"], m["seasons"], m["genres"] = sh.Status, sh.Type, []int{sh.Runtime}, seasons, genres
	m["networks"] = []map[string]any{{"id": NetworkID(sh.Network), "name": sh.Network, "origin_country": sh.Country}}
	m["external_ids"] = map[string]any{"tvdb_id": sh.TVDbID, "imdb_id": sh.IMDb}
	m["alternative_titles"] = map[string]any{"results": nonNil(alts)}
	m["content_ratings"] = map[string]any{"results": []map[string]any{{"iso_3166_1": "GB", "rating": certOr(sh.Cert, "15")}}}
	m["episode_groups"] = map[string]any{"results": groups}
	m["tagline"] = ""
	m["spoken_languages"] = spokenJSON(sh.Spoken, sh.Language)
	m["created_by"] = []map[string]any{{"id": CreatorID, "name": "Wyn Carrow", "profile_path": "/c-creator.jpg", "credit_id": fmt.Sprintf("6d%06d", sh.ID)}}
	if last := sh.lastAired(); last != "" {
		m["last_air_date"] = last
	}
	return m
}

// serveTV answers the TV endpoints; false means "not a TV path".
func (t *TMDB) serveTV(w http.ResponseWriter, r *http.Request, p string) bool {
	q := r.URL.Query()
	switch {
	case p == "/search/tv":
		term := strings.ToLower(q.Get("query"))
		year, _ := strconv.Atoi(q.Get("first_air_date_year"))
		var res []map[string]any
		for _, sh := range t.Shows {
			if strings.Contains(strings.ToLower(sh.Name), term) && (year == 0 || strings.HasPrefix(sh.First, strconv.Itoa(year))) {
				res = append(res, sh.resultJSON())
			}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"results": nonNil(res)})
		return true
	case strings.HasPrefix(p, "/tv/episode_group/"):
		id := strings.TrimPrefix(p, "/tv/episode_group/")
		for _, sh := range t.Shows {
			if sh.AbsoluteGroup != id {
				continue
			}
			var eps []map[string]any
			n := 0
			for _, s := range sh.Seasons {
				for _, e := range s.Episodes {
					eps = append(eps, map[string]any{"id": sh.ID*1000 + n, "season_number": s.Number, "episode_number": e.Number, "order": n})
					n++
				}
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"id": id, "name": "Absolute", "type": 2,
				"groups": []map[string]any{{"name": "Absolute", "order": 0, "episodes": eps}}})
			return true
		}
	case strings.HasPrefix(p, "/tv/"):
		parts := strings.Split(strings.TrimPrefix(p, "/tv/"), "/")
		id, _ := strconv.Atoi(parts[0])
		for _, sh := range t.Shows {
			if sh.ID != id {
				continue
			}
			if len(parts) == 3 && parts[1] == "season" {
				n, _ := strconv.Atoi(parts[2])
				for _, s := range sh.Seasons {
					if s.Number != n {
						continue
					}
					var eps []map[string]any
					for _, e := range s.Episodes {
						epID := sh.ID*10000 + s.Number*100 + e.Number
						if e.ID != 0 {
							epID = e.ID
						}
						eps = append(eps, map[string]any{"id": epID, "season_number": s.Number,
							"episode_number": e.Number, "name": e.Title, "overview": episodeOverviews[e.Title], "air_date": e.AirDate, "runtime": sh.Runtime,
							"episode_type": e.Type, "still_path": fmt.Sprintf("/s%d-%d-%d.jpg", sh.ID, s.Number, e.Number)})
					}
					_ = json.NewEncoder(w).Encode(map[string]any{"season_number": n, "name": fmt.Sprintf("Season %d", n), "episodes": eps})
					return true
				}
				break
			}
			m := sh.detailJSON()
			titleExtras(m, q.Get("append_to_response"), sh.ID, true, sh.Name)
			_ = json.NewEncoder(w).Encode(m)
			return true
		}
		if len(parts) == 1 && extrasOnly(w, q.Get("append_to_response"), id, true) {
			return true
		}
	case strings.HasPrefix(p, "/find/") && q.Get("external_source") != "imdb_id" && q.Get("external_source") != "":
		id := strings.TrimPrefix(p, "/find/")
		var res []map[string]any
		for _, sh := range t.Shows {
			if strconv.Itoa(sh.TVDbID) == id || sh.IMDb == id {
				res = append(res, sh.resultJSON())
			}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"tv_results": nonNil(res), "movie_results": []any{}})
		return true
	}
	return false
}

// singleEpisode matches a name with an episode number ("S01E04").
var singleEpisode = regexp.MustCompile(`(?i)s\d{1,4}e\d{1,4}`)

var tvNumbering = regexp.MustCompile(`(?i)(?:^|[ ._-])s\d{1,4}(?:e\d{1,4})?(?:[ ._-]|$)|\b\d{4}[ ._-]\d{2}[ ._-]\d{2}\b|\s-\s\d{1,4}\s`)

func categoryOf(r Release) int {
	switch {
	case r.Category != 0:
		return r.Category
	case tvNumbering.MatchString(r.Title):
		return 5040
	}
	return 2045
}

// tvMatch filters a tv-search by season and episode the way an indexer
// does: "S02E05" names, "S02" packs, and season=2026 ep=11/20 for daily
// shows ("2026.11.20").
func tvMatch(title, season, ep string) bool {
	t := strings.ToLower(strings.NewReplacer(" ", ".", "_", ".", "-", ".").Replace(title))
	if season == "" {
		return true
	}
	if len(season) == 4 && strings.Contains(ep, "/") {
		md := strings.Split(ep, "/")
		return strings.Contains(t, season+"."+md[0]+"."+md[1])
	}
	n, err := strconv.Atoi(season)
	if err != nil {
		return true
	}
	s := fmt.Sprintf("s%02d", n)
	if !strings.Contains(t, s) {
		return false
	}
	if ep == "" {
		return true
	}
	e, _ := strconv.Atoi(ep)
	// A pack covers every episode of its season.
	if !regexp.MustCompile(s + `e\d`).MatchString(t) {
		return true
	}
	return regexp.MustCompile(fmt.Sprintf(`%s(?:e\d{2,3}[-.e]*)*e%02d(?:\D|$)`, s, e)).MatchString(t) ||
		regexp.MustCompile(fmt.Sprintf(`%se(\d{2})-?e?(\d{2})`, s)).MatchString(t) && inRange(t, s, e)
}

func inRange(t, s string, e int) bool {
	m := regexp.MustCompile(s + `e(\d{2})-?e?(\d{2})`).FindStringSubmatch(t)
	if m == nil {
		return false
	}
	a, _ := strconv.Atoi(m[1])
	b, _ := strconv.Atoi(m[2])
	return e >= a && e <= b
}
