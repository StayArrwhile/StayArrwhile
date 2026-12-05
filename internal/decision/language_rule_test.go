package decision

import "testing"

// TestTheLanguageRuleLeavesFormatsAsRadarrHasThem is item 174's point 4:
// only the profile's rejection changes. For a Korean original spoken mostly
// in English (as Snowpiercer is), an untagged release now passes an English
// profile's language rule, and a custom format's Language: Original still
// takes it to be in the original language, as Radarr does, so TRaSH's
// formats score as they do there.
func TestTheLanguageRuleLeavesFormatsAsRadarrHasThem(t *testing.T) {
	orig, err := ParseFormatJSON([]byte(`{"name":"Language: Original","specifications":[{"name":"Original Language","implementation":"LanguageSpecification","negate":false,"required":false,"fields":{"value":-2}}]}`))
	if err != nil {
		t.Fatal(err)
	}
	orig.ID = 1
	notOrig, err := ParseFormatJSON([]byte(`{"name":"Language: Not Original","specifications":[{"name":"Not Original Language","implementation":"LanguageSpecification","negate":true,"required":false,"fields":{"value":-2}}]}`))
	if err != nil {
		t.Fatal(err)
	}
	notOrig.ID = 2
	p := profile("HD-1080p")
	p.Language = "english"
	p.FormatScores = map[int]int{1: 10, 2: -10000}
	ctx := &Context{Now: now, Profile: p, Definitions: defs(), Formats: []CustomFormat{orig, notOrig},
		DelayProfiles: []DelayProfile{DefaultDelayProfile()}, Settings: DefaultSettings(), Search: "auto", FreeSpace: -1}
	it := Item{Kind: "film", ID: 9, Title: "Ironwake", Year: 2013, RuntimeMin: 126, OriginalLanguage: "korean",
		SpokenLanguages: []string{"english", "korean", "japanese", "french"}}

	d := one(t, ctx, it, cand("Ironwake.2013.1080p.BluRay.x264-SPARKS", size(9)))
	if d.Has(CodeWrongLanguage) {
		t.Fatalf("an untagged release was refused: %v", messages(d))
	}
	var original, notOriginal bool
	for _, f := range d.Formats {
		original = original || f.ID == 1
		notOriginal = notOriginal || f.ID == 2
	}
	if !original || notOriginal || d.Score != 10 {
		t.Fatalf("formats: Original %v, Not Original %v, score %d; want Radarr's reading (the original language)", original, notOriginal, d.Score)
	}
	if len(d.Languages) != 1 || d.Languages[0] != "korean" {
		t.Fatalf("the formats' languages %v, want Radarr's [korean]", d.Languages)
	}
}
