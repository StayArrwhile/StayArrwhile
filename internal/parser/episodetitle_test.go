package parser

import "testing"

// TestEpisodeTitleIsNotASample is audit R1-5 (field notes item 125): an
// episode called "Free Sample" was flagged as a sample and rejected for
// good; a real sample still is.
func TestEpisodeTitleIsNotASample(t *testing.T) {
	for _, c := range []struct {
		title  string
		sample bool
	}{
		{"Undertow.S01E05.Free.Sample.1080p.WEB.h264-GRP", false},
		{"Undertow.S01E05.1080p.WEB.h264-GRP-sample", true},
		{"Undertow.S01E05.1080p.WEB.h264-GRP.sample", true},
		{"Undertow.S01E05.Sample.1080p.WEB.h264-GRP", true},
	} {
		if got := ParseEpisode(c.title).Flags.Sample; got != c.sample {
			t.Errorf("%s: sample %v, want %v", c.title, got, c.sample)
		}
	}
}
