package naming

import "testing"

func TestRender(t *testing.T) {
	tests := []struct {
		pattern string
		values  Values
		want    string
	}{
		{
			"{Series Title} ({Year})/Season {season:00}/{Series Title} - S{season:00}E{episode:00} - {Episode Title} [{Quality Full}]",
			SampleSeries,
			"Undertow (2025)/Season 02/Undertow - S02E04 - Harbour Lights [WEBDL-1080p]",
		},
		{
			"{Movie Title} ({Release Year})/{Movie Title} ({Release Year}) [{Quality Full}]",
			SampleFilm,
			"Glass Harbour (2025)/Glass Harbour (2025) [Bluray-1080p]",
		},
		{"{series title} S{SEASON:000}", SampleSeries, "Undertow S002"},
		{"{Unknown Token} x", SampleSeries, "{Unknown Token} x"},
		{"broken {Series Title", SampleSeries, "broken {Series Title"},
		{"no tokens", nil, "no tokens"},
	}
	for _, tt := range tests {
		if got := Render(tt.pattern, tt.values); got != tt.want {
			t.Errorf("Render(%q) = %q, want %q", tt.pattern, got, tt.want)
		}
	}
}
