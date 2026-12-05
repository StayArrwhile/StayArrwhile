package library

import (
	"slices"
	"testing"

	"github.com/stayarrwhile/stayarrwhile/internal/metadata/tmdb"
)

// TestSpokenLanguagesKeepNotKnownApart: a title's spoken languages (item
// 174) are stored as names, without repeats or codes nobody knows, and "not
// fetched yet" (a title from the *arr import) stays apart from "TMDB lists
// none", so a guess is never made on a list that was never read.
func TestSpokenLanguagesKeepNotKnownApart(t *testing.T) {
	codes := func(cs ...string) []tmdb.SpokenLanguage {
		out := []tmdb.SpokenLanguage{}
		for _, c := range cs {
			out = append(out, tmdb.SpokenLanguage{ISO: c})
		}
		return out
	}
	for _, tc := range []struct {
		name string
		in   []tmdb.SpokenLanguage
		js   string
		back []string
	}{
		{"no list in the answer: not known", nil, "", nil},
		{"TMDB lists none", codes(), "[]", []string{}},
		{"names, in TMDB's order", codes("en", "ko", "ja"), `["english","korean","japanese"]`, []string{"english", "korean", "japanese"}},
		{"repeats and unknown codes left out", codes("fr", "xx", "FR", "en"), `["french","english"]`, []string{"french", "english"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			js := spokenJSON(tc.in)
			if js != tc.js {
				t.Fatalf("stored %q, want %q", js, tc.js)
			}
			back := SpokenLanguages(js)
			if (back == nil) != (tc.back == nil) || !slices.Equal(back, tc.back) {
				t.Fatalf("read back %#v, want %#v", back, tc.back)
			}
		})
	}
	if SpokenLanguages("not json") != nil {
		t.Fatal("a broken column reads as known")
	}
}
