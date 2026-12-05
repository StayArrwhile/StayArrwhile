package testfakes

import "fmt"

func (t *TMDB) movieJSON(f Film) map[string]any {
	var collection any
	if c, ok := collectionOf(f.ID); ok {
		collection = c.summaryJSON()
	}
	return map[string]any{
		"tagline": f.Tagline, "belongs_to_collection": collection,
		"id": f.ID, "imdb_id": f.IMDb, "title": f.Title, "original_title": f.Title, "original_language": f.Language,
		"overview": f.Overview, "runtime": f.Runtime, "status": f.Status, "release_date": fmt.Sprintf("%d-03-01", f.Year),
		"poster_path": fmt.Sprintf("/p%d.jpg", f.ID), "backdrop_path": fmt.Sprintf("/b%d.jpg", f.ID),
		"popularity": 50.0, "vote_average": 7.4,
		"genres":               genreObjects(MovieGenres, f.genreIDs()),
		"production_companies": []map[string]any{{"id": StudioID, "name": "Harbour Pictures"}},
		"release_dates": map[string]any{"results": []map[string]any{{
			"iso_3166_1": "GB", "release_dates": []map[string]any{
				{"type": 3, "release_date": fmt.Sprintf("%d-03-01T00:00:00.000Z", f.Year), "certification": certOr(f.Cert, "12A")},
				{"type": 4, "release_date": f.Digital + "T00:00:00.000Z", "certification": ""},
				{"type": 5, "release_date": discDate(f.Digital) + "T00:00:00.000Z", "certification": ""},
			},
		}}},
		"alternative_titles": map[string]any{"titles": []map[string]any{}},
		"spoken_languages":   spokenJSON(f.Spoken, f.Language),
	}
}
