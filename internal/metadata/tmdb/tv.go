package tmdb

import (
	"context"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

// TVResult is one series from a search.
type TVResult struct {
	ID               int      `json:"id"`
	Name             string   `json:"name"`
	OriginalName     string   `json:"original_name"`
	OriginalLanguage string   `json:"original_language"`
	FirstAirDate     string   `json:"first_air_date"`
	Overview         string   `json:"overview"`
	PosterPath       string   `json:"poster_path"`
	BackdropPath     string   `json:"backdrop_path"`
	Popularity       float64  `json:"popularity"`
	VoteAverage      float64  `json:"vote_average"`
	OriginCountry    []string `json:"origin_country"`
}

// Year the series started (0 if unknown).
func (r TVResult) Year() int { return yearOf(r.FirstAirDate) }

// SearchTV finds series by title, optionally narrowed to the first year.
func (c *Client) SearchTV(ctx context.Context, query string, year int) ([]TVResult, error) {
	q := url.Values{"query": {query}, "include_adult": {"false"}}
	if year > 0 {
		q.Set("first_air_date_year", strconv.Itoa(year))
	}
	var out struct {
		Results []TVResult `json:"results"`
	}
	if err := c.get(ctx, "/search/tv", q, 6*time.Hour, &out); err != nil {
		return nil, err
	}
	return out.Results, nil
}

// FindTV resolves a TVDB or IMDb id to TMDB series.
func (c *Client) FindTV(ctx context.Context, id, source string) ([]TVResult, error) {
	var out struct {
		TVResults []TVResult `json:"tv_results"`
	}
	if err := c.get(ctx, "/find/"+url.PathEscape(id), url.Values{"external_source": {source}}, 24*time.Hour, &out); err != nil {
		return nil, err
	}
	return out.TVResults, nil
}

// TVSeasonSummary is a season as the series details list it.
type TVSeasonSummary struct {
	SeasonNumber int    `json:"season_number"`
	EpisodeCount int    `json:"episode_count"`
	AirDate      string `json:"air_date"`
	Name         string `json:"name"`
}

// EpisodeGroupSummary is an alternative episode ordering (TMDB types: 1
// original air date, 2 absolute, 3 DVD, 4 digital, 5 story arc, 6
// production, 7 TV).
type EpisodeGroupSummary struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	Type         int    `json:"type"`
	EpisodeCount int    `json:"episode_count"`
	GroupCount   int    `json:"group_count"`
}

// TV is a series' details.
type TV struct {
	ID               int               `json:"id"`
	Name             string            `json:"name"`
	OriginalName     string            `json:"original_name"`
	OriginalLanguage string            `json:"original_language"`
	Overview         string            `json:"overview"`
	Tagline          string            `json:"tagline"`
	Status           string            `json:"status"` // Returning Series, Ended, Canceled, In Production, Planned, Pilot
	Type             string            `json:"type"`   // Scripted, Reality, Documentary, News, Talk Show, Miniseries, Video
	FirstAirDate     string            `json:"first_air_date"`
	LastAirDate      string            `json:"last_air_date"`
	PosterPath       string            `json:"poster_path"`
	BackdropPath     string            `json:"backdrop_path"`
	Popularity       float64           `json:"popularity"`
	VoteAverage      float64           `json:"vote_average"`
	EpisodeRunTime   []int             `json:"episode_run_time"`
	OriginCountry    []string          `json:"origin_country"`
	Seasons          []TVSeasonSummary `json:"seasons"`
	Genres           []struct {
		Name string `json:"name"`
	} `json:"genres"`
	Networks []struct {
		ID            int    `json:"id"`
		Name          string `json:"name"`
		OriginCountry string `json:"origin_country"`
	} `json:"networks"`
	ExternalIDs struct {
		TVDbID int    `json:"tvdb_id"`
		IMDbID string `json:"imdb_id"`
	} `json:"external_ids"`
	AlternativeTitles struct {
		Results []struct {
			Title   string `json:"title"`
			Country string `json:"iso_3166_1"`
		} `json:"results"`
	} `json:"alternative_titles"`
	ContentRatings struct {
		Results []struct {
			Country string `json:"iso_3166_1"`
			Rating  string `json:"rating"`
		} `json:"results"`
	} `json:"content_ratings"`
	EpisodeGroups struct {
		Results []EpisodeGroupSummary `json:"results"`
	} `json:"episode_groups"`
	// SpokenLanguages are the languages spoken in it (item 174); nil when
	// the answer had no list.
	SpokenLanguages []SpokenLanguage `json:"spoken_languages"`
}

// TV fetches a series' details with external ids, alternative titles,
// ratings and episode groups.
func (c *Client) TV(ctx context.Context, id int) (*TV, error) {
	var t TV
	q := url.Values{"append_to_response": {"external_ids,alternative_titles,content_ratings,episode_groups"}}
	if err := c.get(ctx, "/tv/"+strconv.Itoa(id), q, 6*time.Hour, &t); err != nil {
		return nil, err
	}
	return &t, nil
}

// Year the series started.
func (t *TV) Year() int { return yearOf(t.FirstAirDate) }

// Network is the first network's name.
func (t *TV) Network() string {
	if len(t.Networks) > 0 {
		return t.Networks[0].Name
	}
	return ""
}

// NetworkID is the first network's TMDB id (0 when none).
func (t *TV) NetworkID() int {
	if len(t.Networks) > 0 {
		return t.Networks[0].ID
	}
	return 0
}

// Country is where the series is broadcast: the network's country, else
// the first origin country.
func (t *TV) Country() string {
	if len(t.Networks) > 0 && t.Networks[0].OriginCountry != "" {
		return t.Networks[0].OriginCountry
	}
	if len(t.OriginCountry) > 0 {
		return t.OriginCountry[0]
	}
	return ""
}

// Runtime is the typical episode length in minutes.
func (t *TV) Runtime() int {
	if len(t.EpisodeRunTime) > 0 {
		return t.EpisodeRunTime[0]
	}
	return 0
}

// GenreNames lists the genres.
func (t *TV) GenreNames() []string {
	out := make([]string, 0, len(t.Genres))
	for _, g := range t.Genres {
		out = append(out, g.Name)
	}
	return out
}

// AltTitles returns the original name and alternative titles, de-duplicated.
func (t *TV) AltTitles() []string {
	seen := map[string]bool{strings.ToLower(t.Name): true}
	var out []string
	add := func(s string) {
		if s == "" || seen[strings.ToLower(s)] {
			return
		}
		seen[strings.ToLower(s)] = true
		out = append(out, s)
	}
	add(t.OriginalName)
	for _, a := range t.AlternativeTitles.Results {
		add(a.Title)
	}
	sort.Strings(out)
	return out
}

// Certification for a country, falling back to the US rating.
func (t *TV) Certification(country string) string {
	for _, try := range []string{country, "US"} {
		for _, r := range t.ContentRatings.Results {
			if r.Country == try && r.Rating != "" {
				return r.Rating
			}
		}
	}
	return ""
}

// AbsoluteGroup returns the series' absolute-order episode group, if any.
func (t *TV) AbsoluteGroup() (EpisodeGroupSummary, bool) {
	for _, g := range t.EpisodeGroups.Results {
		if g.Type == 2 {
			return g, true
		}
	}
	return EpisodeGroupSummary{}, false
}

// TVEpisode is one episode of a season.
type TVEpisode struct {
	ID            int    `json:"id"`
	SeasonNumber  int    `json:"season_number"`
	EpisodeNumber int    `json:"episode_number"`
	Name          string `json:"name"`
	Overview      string `json:"overview"`
	AirDate       string `json:"air_date"`
	Runtime       int    `json:"runtime"`
	EpisodeType   string `json:"episode_type"` // standard | finale | mid_season
	StillPath     string `json:"still_path"`   // v0.3.2: the episode rows' still
}

// TVSeason is a season with its episodes.
type TVSeason struct {
	SeasonNumber int         `json:"season_number"`
	Name         string      `json:"name"`
	AirDate      string      `json:"air_date"`
	Episodes     []TVEpisode `json:"episodes"`
}

// Season fetches one season's episodes.
func (c *Client) Season(ctx context.Context, id, season int) (*TVSeason, error) {
	var s TVSeason
	if err := c.get(ctx, "/tv/"+strconv.Itoa(id)+"/season/"+strconv.Itoa(season), nil, 6*time.Hour, &s); err != nil {
		return nil, err
	}
	return &s, nil
}

// EpisodeGroup is an alternative ordering of a series' episodes.
type EpisodeGroup struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Type   int    `json:"type"`
	Groups []struct {
		Name     string `json:"name"`
		Order    int    `json:"order"`
		Episodes []struct {
			ID            int `json:"id"`
			SeasonNumber  int `json:"season_number"`
			EpisodeNumber int `json:"episode_number"`
			Order         int `json:"order"`
		} `json:"episodes"`
	} `json:"groups"`
}

// EpisodeGroup fetches an episode group (anime absolute ordering).
func (c *Client) EpisodeGroup(ctx context.Context, id string) (*EpisodeGroup, error) {
	var g EpisodeGroup
	if err := c.get(ctx, "/tv/episode_group/"+url.PathEscape(id), nil, 24*time.Hour, &g); err != nil {
		return nil, err
	}
	return &g, nil
}

// countryZones maps a broadcast country to its main time zone, for when
// episodes air (TMDB gives dates, not times or zones).
var countryZones = map[string]string{
	"GB": "Europe/London", "IE": "Europe/Dublin", "US": "America/New_York", "CA": "America/Toronto",
	"AU": "Australia/Sydney", "NZ": "Pacific/Auckland", "DE": "Europe/Berlin", "AT": "Europe/Vienna",
	"CH": "Europe/Zurich", "FR": "Europe/Paris", "BE": "Europe/Brussels", "NL": "Europe/Amsterdam",
	"ES": "Europe/Madrid", "IT": "Europe/Rome", "SE": "Europe/Stockholm", "NO": "Europe/Oslo",
	"DK": "Europe/Copenhagen", "FI": "Europe/Helsinki", "PL": "Europe/Warsaw", "JP": "Asia/Tokyo",
	"KR": "Asia/Seoul", "CN": "Asia/Shanghai", "TW": "Asia/Taipei", "IN": "Asia/Kolkata", "BR": "America/Sao_Paulo",
	"MX": "America/Mexico_City", "AR": "America/Argentina/Buenos_Aires", "ZA": "Africa/Johannesburg",
}

// ZoneFor returns the time zone for a broadcast country ("" if unknown).
func ZoneFor(country string) string { return countryZones[strings.ToUpper(country)] }
