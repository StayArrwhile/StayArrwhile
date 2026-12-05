package sonarrfmt

import (
	"encoding/json"
	"testing"

	"github.com/stayarrwhile/stayarrwhile/internal/decision"
	"github.com/stayarrwhile/stayarrwhile/internal/parser"
	"github.com/stayarrwhile/stayarrwhile/internal/quality"
)

// Field notes item 133, R9-7: Sonarr's Bluray Raw (7) was stored as
// Bluray, so a Recyclarr-synced remux format matched every Bluray encode,
// Sonarr's Bluray (6, no remuxes) matched remuxes, and Bluray Raw read back
// as Bluray, so Recyclarr saw a change on every sync.
func TestSonarrRawSourcesSurviveTheRoundTrip(t *testing.T) {
	remux := `{"name":"Remux Tier 01","includeCustomFormatWhenRenaming":false,"specifications":[
 {"name":"Remux","implementation":"SourceSpecification","negate":false,"required":true,"fields":[{"name":"value","value":7}]},
 {"name":"FraMeSToR","implementation":"ReleaseGroupSpecification","negate":false,"required":false,"fields":[{"name":"value","value":"^(FraMeSToR)$"}]}]}`
	hd := `{"name":"HD Bluray Tier 01","includeCustomFormatWhenRenaming":false,"specifications":[
 {"name":"Bluray","implementation":"SourceSpecification","negate":false,"required":true,"fields":[{"name":"value","value":6}]},
 {"name":"FraMeSToR","implementation":"ReleaseGroupSpecification","negate":false,"required":false,"fields":[{"name":"value","value":"^(FraMeSToR)$"}]}]}`
	encode := decision.FormatInput{Title: "Show.S01E01.1080p.BluRay.x264-FraMeSToR", Parsed: parser.Release{ReleaseGroup: "FraMeSToR"}, Quality: quality.Bluray1080p}
	remuxRel := decision.FormatInput{Title: "Show.S01E01.1080p.BluRay.REMUX.AVC-FraMeSToR", Parsed: parser.Release{ReleaseGroup: "FraMeSToR"}, Quality: quality.Remux1080p}
	for _, c := range []struct {
		name, body          string
		encodeHit, remuxHit bool
	}{
		{"Remux Tier 01 (Bluray Raw)", remux, false, true},
		{"HD Bluray Tier 01 (Bluray)", hd, true, false},
	} {
		stored := convert(t, []byte(c.body), true)
		cf, err := decision.ParseFormatJSON(stored)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if got := cf.Matches(encode); got != c.encodeHit {
			t.Errorf("%s matches a Bluray encode: %v, want %v (stored %s)", c.name, got, c.encodeHit, stored)
		}
		if got := cf.Matches(remuxRel); got != c.remuxHit {
			t.Errorf("%s matches a remux: %v, want %v (stored %s)", c.name, got, c.remuxHit, stored)
		}
		back := convert(t, stored, false)
		if !sameJSON(t, back, []byte(c.body)) {
			t.Errorf("%s reads back changed:\n%s\nwant\n%s", c.name, back, c.body)
		}
	}
}

func sameJSON(t *testing.T, a, b []byte) bool {
	t.Helper()
	var x, y any
	if json.Unmarshal(a, &x) != nil || json.Unmarshal(b, &y) != nil {
		t.Fatalf("bad JSON: %s / %s", a, b)
	}
	ja, _ := json.Marshal(x)
	jb, _ := json.Marshal(y)
	return string(ja) == string(jb)
}

// convert translates a format's conditions as the Sonarr API does.
func convert(t *testing.T, body []byte, toRadarr bool) []byte {
	t.Helper()
	var cf map[string]any
	if err := json.Unmarshal(body, &cf); err != nil {
		t.Fatal(err)
	}
	specs, _ := cf["specifications"].([]any)
	if toRadarr {
		cf["specifications"] = SpecsToRadarr(specs)
	} else {
		cf["specifications"] = SpecsToSonarr(specs)
	}
	out, _ := json.Marshal(cf)
	return out
}
