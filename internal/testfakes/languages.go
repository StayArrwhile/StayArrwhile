package testfakes

// Films whose original language isn't the one most of their releases
// carry (item 174), quiet like the long title:
//   - Ironwake: Korean original, spoken mostly in English (as
//     Snowpiercer is): an untagged release is plausibly English.
//   - Tidehouse: Korean original, spoken in Korean (as Parasite is).
//   - Les Brisants: French original, spoken in French.
const (
	IronwakeID    = 812040
	TidehouseID   = 812041
	LesBrisantsID = 812042
)

func init() {
	Films = append(Films,
		Film{ID: IronwakeID, IMDb: "tt9120400", Title: "Ironwake", Year: 2013, Runtime: 126, Language: "ko", Spoken: []string{"en", "ko", "ja", "fr"},
			Overview: "A cable ship lays the last line across a frozen strait.", Digital: "2014-06-27", Status: "Released", Quiet: true},
		Film{ID: TidehouseID, IMDb: "tt9120410", Title: "Tidehouse", Year: 2019, Runtime: 132, Language: "ko", Spoken: []string{"ko"},
			Overview: "A boathouse at the spring tide, and the family who mind it.", Digital: "2019-10-11", Status: "Released", Quiet: true},
		Film{ID: LesBrisantsID, IMDb: "tt9120420", Title: "Les Brisants", Year: 2022, Runtime: 101, Language: "fr", Spoken: []string{"fr"},
			Overview: "A breakwater keeper and the storm season.", Digital: "2022-11-08", Status: "Released", Quiet: true})
}

// spokenJSON is TMDB's spoken_languages for codes (the original language
// alone when there are none).
func spokenJSON(codes []string, original string) []map[string]any {
	if codes == nil {
		codes = []string{original}
	}
	out := []map[string]any{}
	for _, c := range codes {
		out = append(out, map[string]any{"iso_639_1": c, "english_name": c, "name": c})
	}
	return out
}
