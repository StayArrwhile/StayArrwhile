package naming

import "testing"

func TestRenderFilmPaths(t *testing.T) {
	pattern := "{Movie Title} ({Release Year})/{Movie Title} ({Release Year}) {Edition Tags} [{Quality Full}]"
	cases := []struct {
		film   Film
		o      PathOptions
		folder string
		file   string
	}{
		{Film{Title: "Northlight", Year: 2024, Quality: "Remux-2160p"}, PathOptions{Colon: "spaceDash"},
			"Northlight (2024)", "Northlight (2024) [Remux-2160p]"},
		{Film{Title: "Kestrel: Second Flight", Year: 2024, Quality: "Bluray-1080p", Proper: true, Edition: "IMAX"}, PathOptions{Colon: "spaceDash"},
			"Kestrel - Second Flight (2024)", "Kestrel - Second Flight (2024) IMAX [Bluray-1080p Proper]"},
		{Film{Title: "What? A/B <Test>", Year: 0, Quality: "WEBDL-1080p"}, PathOptions{Colon: "delete"},
			"What AB Test", "What AB Test [WEBDL-1080p]"},
		{Film{Title: "Glass Harbour", Year: 2025, Quality: "Bluray-1080p"}, PathOptions{Colon: "dash", Dots: true},
			"Glass Harbour (2025)", "Glass.Harbour.(2025).[Bluray-1080p]"},
		{Film{Title: "Low Water...", Year: 0, Quality: "DVD"}, PathOptions{},
			"Low Water", "Low Water... [DVD]"},
	}
	for _, c := range cases {
		v := FilmValues(c.film)
		if got := FilmFolder(pattern, v, c.o); got != c.folder {
			t.Errorf("folder %q, want %q", got, c.folder)
		}
		if got := FilmFile(pattern, v, c.o); got != c.file {
			t.Errorf("file %q, want %q", got, c.file)
		}
	}
	if got := UnknownTokens("{Movie Title} {Bogus} {Quality Full}", FilmTokens); len(got) != 1 || got[0] != "{Bogus}" {
		t.Errorf("unknown tokens %v", got)
	}
}
