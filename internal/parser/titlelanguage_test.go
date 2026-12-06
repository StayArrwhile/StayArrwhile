package parser

import "testing"

// A language word in a title ("The French Lantern", an episode called "The
// French Connection") isn't the release's language: the parse masks the
// title (and reads an episode's languages after its numbering), as the
// grab and the import guard both read names.
func TestATitleWordIsntTheReleasesLanguage(t *testing.T) {
	for _, n := range []string{
		"The.French.Lantern.2021.1080p.BluRay.x264-GRP",
		"The.Italian.Harbour.2003.1080p.BluRay.x264-GRP",
		"The.Good.German.2006.1080p.BluRay.x264-GRP",
		"Northlight.2024.1080p.BluRay.x264-FRENCHiES",
	} {
		if got := ParseFilm(n).Languages; len(got) != 1 || got[0] != LangUnknown {
			t.Errorf("film %s: languages %v", n, got)
		}
	}
	for _, n := range []string{
		"Russian.Harbour.S01E02.1080p.WEB.h264-GRP",
		"The.Spanish.Lantern.S01E02.1080p.WEB.h264-GRP",
		"Harbour.Lights.S01E05.The.French.Connection.1080p.WEB.h264-GRP",
	} {
		if got := ParseEpisode(n).Languages; len(got) != 1 || got[0] != LangUnknown {
			t.Errorf("episode %s: languages %v", n, got)
		}
	}
}
