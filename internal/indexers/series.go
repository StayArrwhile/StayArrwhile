package indexers

import (
	"fmt"
	"strconv"

	"github.com/stayarrwhile/stayarrwhile/internal/indexers/newznab"
)

// SeriesQuery describes what to search for: one episode, a whole season,
// a daily episode (AirDate) or an anime episode by absolute number.
type SeriesQuery struct {
	Title    string
	Year     int
	TVDbID   int
	TMDbID   int
	IMDbID   string
	Type     string // standard | daily | anime
	Season   int
	Episode  int    // 0 = the whole season
	AirDate  string // YYYY-MM-DD (daily)
	Absolute int    // anime
	Tags     []int
	// SceneTitles are other names release groups use (anime).
	SceneTitles []string
}

// Describe names the query in plain words for logs and job messages.
func (q SeriesQuery) Describe() string {
	switch {
	case q.Type == "daily" && q.AirDate != "":
		return fmt.Sprintf("%s %s", q.Title, q.AirDate)
	case q.Type == "anime" && q.Absolute > 0:
		return fmt.Sprintf("%s %02d", q.Title, q.Absolute)
	case q.Episode == 0:
		return fmt.Sprintf("%s season %d", q.Title, q.Season)
	}
	return fmt.Sprintf("%s S%02dE%02d", q.Title, q.Season, q.Episode)
}

// tvQuery builds the Newznab query for one indexer (DECISION-ENGINE §8):
// tv-search by id where the indexer supports it, else by title; daily
// shows by date; anime by absolute number with a free-text search.
func tvQuery(caps newznab.Caps, cats []int, sq SeriesQuery) newznab.Query {
	q := newznab.Query{Type: "search", Categories: cats}
	switch {
	case sq.Type == "anime" && sq.Absolute > 0:
		q.Q = fmt.Sprintf("%s %02d", sq.Title, sq.Absolute)
		return q
	case sq.Type == "daily" && len(sq.AirDate) == 10:
		if caps.TVSearch {
			q.Type = "tvsearch"
			q.Season = sq.AirDate[:4]
			q.Ep = sq.AirDate[5:7] + "/" + sq.AirDate[8:10]
			q.Q = sq.Title
			if caps.SupportsTV("tvdbid") && sq.TVDbID > 0 {
				q.TVDbID, q.Q = sq.TVDbID, ""
			}
			return q
		}
		q.Q = fmt.Sprintf("%s %s %s %s", sq.Title, sq.AirDate[:4], sq.AirDate[5:7], sq.AirDate[8:10])
		return q
	}
	if caps.TVSearch {
		q.Type = "tvsearch"
		q.Q = sq.Title
		switch {
		case caps.SupportsTV("tvdbid") && sq.TVDbID > 0:
			q.TVDbID, q.Q = sq.TVDbID, ""
		case caps.SupportsTV("tmdbid") && sq.TMDbID > 0:
			q.TMDbID, q.Q = sq.TMDbID, ""
		case caps.SupportsTV("imdbid") && sq.IMDbID != "":
			q.IMDbID, q.Q = sq.IMDbID, ""
		}
		q.Season = strconv.Itoa(sq.Season)
		if sq.Episode > 0 {
			q.Ep = strconv.Itoa(sq.Episode)
		}
		return q
	}
	if sq.Episode > 0 {
		q.Q = fmt.Sprintf("%s S%02dE%02d", sq.Title, sq.Season, sq.Episode)
	} else {
		q.Q = fmt.Sprintf("%s S%02d", sq.Title, sq.Season)
	}
	return q
}
