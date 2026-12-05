package parser

import "testing"

// FileQuality over every way an import can read a file's quality (audit
// R1-4, v0.4.4 Q-2): what the file's name says outright stands; a source
// it only guesses gives way to a named one of the same resolution (the
// grabbed release's, its folder's), never to another resolution; a name
// that says nothing, or only its extension, takes the first that says
// anything.
func TestFileQuality(t *testing.T) {
	film, ep := ParseQuality, ParseEpisodeQuality
	for _, tc := range []struct {
		why   string
		own   QualityResult
		known []QualityResult
		want  string
	}{
		{"the name says it", film("Northlight.2024.1080p.WEB-DL.mkv"), []QualityResult{film("Northlight.2024.1080p.BluRay.x264-SPARKS")}, "WEBDL-1080p"},
		{"a film's guessed source (Q-2)", film("Northlight.2024.1080p"), []QualityResult{film("Northlight.2024.1080p.BluRay.x264-SPARKS")}, "Bluray-1080p"},
		{"a scene name's guessed source (R1-4)", film("sparks-northlight-1080p.mkv"), []QualityResult{film("Northlight.2024.1080p.BluRay.x264-SPARKS")}, "Bluray-1080p"},
		{"an episode's guessed source (Q-2)", ep("Undertow.S01E05.1080p.mkv"), []QualityResult{ep("Undertow.S01.1080p.WEB-DL.DDP5.1.H.264-NTb")}, "WEBDL-1080p"},
		{"another resolution isn't this file", film("Northlight.2024.1080p.mkv"), []QualityResult{film("Northlight.2024.2160p.BluRay.REMUX")}, "WEBDL-1080p"},
		{"the first named one of its resolution", film("Northlight.2024.1080p.mkv"), []QualityResult{film("Northlight.2024.2160p.BluRay"), film("Northlight (2024) [Bluray-1080p]")}, "Bluray-1080p"},
		{"only the extension", film("northlight.mkv"), []QualityResult{film("Northlight.2024.2160p.BluRay.REMUX")}, "Remux-2160p"},
		{"nothing at all", film("northlight"), []QualityResult{film("Northlight.2024.720p.HDTV")}, "HDTV-720p"},
		{"nothing known beside it", film("Northlight.2024.1080p.mkv"), nil, "WEBDL-1080p"},
		{"what is known says nothing either", film("Northlight.2024.1080p.mkv"), []QualityResult{film("Northlight (2024)")}, "WEBDL-1080p"},
	} {
		if got := FileQuality(tc.own, tc.known...).Quality.Name; got != tc.want {
			t.Errorf("%s: %s, want %s", tc.why, got, tc.want)
		}
	}
}
