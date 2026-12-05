package decision

import "testing"

// TestOriginalLanguageFormats is audit R1-1 (field notes item 125):
// TRaSH's "Language: Not Original" (a negated language condition with the
// value -2, "Original"), as migrated from Radarr or synced by Recyclarr,
// matched every release, so with its usual -10000 score every release on
// that profile was rejected; "Language: Original" never matched. -2 now
// means the title's own original language, as in Radarr.
func TestOriginalLanguageFormats(t *testing.T) {
	notOrig, err := ParseFormatJSON([]byte(`{"name":"Language: Not Original","specifications":[{"name":"Not Original Language","implementation":"LanguageSpecification","negate":true,"required":false,"fields":{"value":-2}}]}`))
	if err != nil {
		t.Fatal(err)
	}
	notOrig.ID = 1
	orig, err := ParseFormatJSON([]byte(`{"name":"Language: Original","specifications":[{"name":"Original Language","implementation":"LanguageSpecification","negate":false,"required":false,"fields":{"value":-2}}]}`))
	if err != nil {
		t.Fatal(err)
	}
	orig.ID = 2
	p := profile("HD-1080p")
	p.FormatScores = map[int]int{1: -10000, 2: 10}
	ctx := &Context{Now: now, Profile: p, Definitions: defs(), Formats: []CustomFormat{notOrig, orig},
		DelayProfiles: []DelayProfile{DefaultDelayProfile()}, Settings: DefaultSettings(), Search: "auto", FreeSpace: -1}
	matched := func(d Decision) (bool, bool) {
		var n, o bool
		for _, f := range d.Formats {
			n = n || f.ID == 1
			o = o || f.ID == 2
		}
		return n, o
	}
	for _, c := range []struct {
		name, original, release string
		notOriginal, original_  bool
	}{
		{"an English release of an English film", "english", "Inception.2010.1080p.BluRay.x264-SPARKS", false, true},
		{"a German-only release of an English film", "english", "Inception.2010.German.1080p.BluRay.x264-WeTeam", true, false},
		{"a German DL release (German and the original) of an English film", "english", "Inception.2010.German.DL.1080p.BluRay.x264-WeTeam", false, true},
		{"a French release of a French film", "french", "Amelie.2001.FRENCH.1080p.BluRay.x264-LOST", false, true},
		{"a title whose original language isn't known", "", "Inception.2010.1080p.BluRay.x264-SPARKS", false, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			title := "Inception"
			year := 2010
			if c.original == "french" {
				title, year = "Amelie", 2001
			}
			d := one(t, ctx, Item{Kind: "film", ID: 7, Title: title, Year: year, OriginalLanguage: c.original}, cand(c.release, size(12)))
			n, o := matched(d)
			if n != c.notOriginal || o != c.original_ {
				t.Errorf("languages %v: Not Original %v (want %v), Original %v (want %v); score %d, %v", d.Languages, n, c.notOriginal, o, c.original_, d.Score, codes(d))
			}
		})
	}
}

// TestResolveLanguages: what a release's languages mean for a title, the
// same in the engine and the importer's re-scoring.
func TestResolveLanguages(t *testing.T) {
	for _, c := range []struct {
		in       []string
		original string
		want     []string
	}{
		{[]string{"unknown"}, "english", []string{"english"}},
		{[]string{"german", "original"}, "english", []string{"german", "english"}},
		{[]string{"original"}, "", []string{"unknown"}},
		{[]string{"french"}, "english", []string{"french"}},
		{[]string{"unknown"}, "", []string{"unknown"}},
	} {
		got := ResolveLanguages(c.in, c.original)
		if len(got) != len(c.want) {
			t.Errorf("%v (%q) = %v, want %v", c.in, c.original, got, c.want)
			continue
		}
		for i := range got {
			if got[i] != c.want[i] {
				t.Errorf("%v (%q) = %v, want %v", c.in, c.original, got, c.want)
			}
		}
	}
}
