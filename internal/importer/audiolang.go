package importer

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/stayarrwhile/stayarrwhile/internal/decision"
	"github.com/stayarrwhile/stayarrwhile/internal/mediainfo"
	"github.com/stayarrwhile/stayarrwhile/internal/parser"
)

// CodeWrongAudio holds an import whose audio is in none of the languages
// the profile wants (item 174).
const CodeWrongAudio = "wrong_audio"

// audioCheck reads a video's streams before it is placed (item 174). A
// release that names no language is grabbed on a guess (the title's
// original language, a language it is spoken in, or English by scene
// convention), and the file's own audio tags say whether the guess was
// right. It holds the import (b) only when every audio track names a
// language and none is one the profile wants: a track that isn't tagged
// ("und") says nothing, commentary doesn't count, and a file ffprobe
// can't read (or no ffprobe) isn't held. Its own card's answer (settled) skips it.
// release is the grabbed release's name, for what it said.
//
// What it read (read) is the file's facts, stored for it once it is
// placed (Importer.KnownFacts), so a file is still read once per version.
func (im *Importer) audioCheck(ctx context.Context, p decision.Profile, it decision.Item, video, release string, settled bool) (read *mediainfo.Facts, b *Blocked) {
	want := decision.WantedAudio(p, it)
	if settled || im.Probe == nil || len(want) == 0 {
		return nil, nil
	}
	facts, err := im.Probe(ctx, video)
	if err != nil {
		im.Log.Debug("import: the audio's languages weren't read", "path", video, "err", err)
		return nil, nil
	}
	return &facts, wrongAudio(facts, p, it, want, release)
}

// wrongAudio is the card for facts whose audio is in none of want, or nil.
func wrongAudio(facts mediainfo.Facts, p decision.Profile, it decision.Item, want []string, release string) *Blocked {
	var heard []string
	for _, a := range facts.AudioTracks {
		if a.Commentary {
			continue
		}
		base, _, _ := strings.Cut(a.Lang, "-") // pt-BR is Portuguese
		lang := decision.LanguageFromISO(base)
		if base == "" || lang == "unknown" {
			return nil // a track that doesn't say: nothing to go on
		}
		if slices.Contains(want, lang) {
			return nil
		}
		if !slices.Contains(heard, lang) {
			heard = append(heard, lang)
		}
	}
	if len(heard) == 0 {
		return nil // no audio tracks at all: not this check's business
	}
	title, detail := "Import held: the audio isn't "+decision.LanguageTitle(want[0]),
		fmt.Sprintf("Its audio is %s, and %s's profile wants %s.", names(heard), it.Title, decision.LanguageTitle(want[0]))
	if strings.EqualFold(p.Language, "original") {
		title = "Import held: the audio isn't the original language"
		detail = fmt.Sprintf("Its audio is %s, and %s's profile wants its original language (%s).", names(heard), it.Title, names(want))
	}
	switch said := parser.ParseLanguages(release); {
	case len(said) == 1 && said[0] == parser.LangUnknown:
		detail += " The release named no language, so it was taken on a guess."
	case slices.Contains(said, want[0]):
		detail += fmt.Sprintf(" The release said it was in %s.", decision.LanguageTitle(want[0]))
	}
	return &Blocked{Code: CodeWrongAudio, Title: title, Detail: detail,
		Choices: []Choice{{Action: "blocklist_search", Label: "Block and search again", Primary: true},
			{Action: "import_anyway", Label: "Import anyway"}, {Action: "remove", Label: "Remove download"}}}
}

// known hands what audioCheck read to KnownFacts for the file now placed
// and recorded as id.
func (im *Importer) known(ctx context.Context, id int64, read *mediainfo.Facts) {
	if read != nil && im.KnownFacts != nil {
		im.KnownFacts(context.WithoutCancel(ctx), id, *read)
	}
}

// names is "Korean", "Korean and French" or "German, French and Korean".
func names(langs []string) string {
	words := make([]string, len(langs))
	for i, l := range langs {
		words[i] = decision.LanguageTitle(l)
	}
	if len(words) < 2 {
		return strings.Join(words, "")
	}
	return strings.Join(words[:len(words)-1], ", ") + " and " + words[len(words)-1]
}
