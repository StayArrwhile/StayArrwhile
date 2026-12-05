package importer

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"

	"github.com/stayarrwhile/stayarrwhile/internal/decision"
	"github.com/stayarrwhile/stayarrwhile/internal/mediainfo"
)

// TestWrongAudio is item 174's import check, case by case: it holds only
// when every audio track names a language and none is wanted, never on a
// guess (a profile that wants the original audio of a title whose spoken
// languages aren't known yet), and its card says what the file is and
// what the release said.
func TestWrongAudio(t *testing.T) {
	tide := decision.Item{Kind: "film", Title: "Tidehouse", OriginalLanguage: "korean", SpokenLanguages: []string{"korean"}}
	iron := decision.Item{Kind: "film", Title: "Ironwake", OriginalLanguage: "korean", SpokenLanguages: []string{"english", "korean", "japanese", "french"}}
	// As a title from before v0.4.4 is until its next refresh.
	tideNotKnown := decision.Item{Kind: "film", Title: "Tidehouse", OriginalLanguage: "korean"}
	ironNotKnown := decision.Item{Kind: "film", Title: "Ironwake", OriginalLanguage: "korean"}
	english := decision.Profile{Language: "english"}
	original := decision.Profile{Language: "original"}
	track := func(lang string) mediainfo.AudioTrack { return mediainfo.AudioTrack{Lang: lang} }
	const untagged = "Tidehouse.2019.1080p.BluRay.x264-SPARKS"
	guessed := " The release named no language, so it was taken on a guess."
	for _, c := range []struct {
		name    string
		p       decision.Profile
		it      decision.Item
		tracks  []mediainfo.AudioTrack
		release string
		title   string // "" = not held
		detail  string
	}{
		{"Korean audio, untagged release, English wanted", english, tide, []mediainfo.AudioTrack{track("ko")}, untagged,
			"Import held: the audio isn't English", "Its audio is Korean, and Tidehouse's profile wants English." + guessed},
		{"an English commentary doesn't count", english, tide, []mediainfo.AudioTrack{track("ko"), {Lang: "en", Commentary: true}}, untagged,
			"Import held: the audio isn't English", "Its audio is Korean, and Tidehouse's profile wants English." + guessed},
		{"a release that said English", english, tide, []mediainfo.AudioTrack{track("ko"), track("fr")}, "Tidehouse.2019.ENGLISH.1080p.BluRay.x264-DUBBED",
			"Import held: the audio isn't English", "Its audio is Korean and French, and Tidehouse's profile wants English. The release said it was in English."},
		{"an English track among others", english, tide, []mediainfo.AudioTrack{track("ko"), track("en")}, untagged, "", ""},
		{"a track that isn't tagged says nothing", english, tide, []mediainfo.AudioTrack{track("ko"), track("")}, untagged, "", ""},
		{"no audio tracks: not this check's business", english, tide, nil, untagged, "", ""},
		{"a regional code is its language", decision.Profile{Language: "portuguese"}, tide, []mediainfo.AudioTrack{track("pt-BR")}, untagged, "", ""},
		{"original: Snowpiercer-like English audio is its original audio", original, iron, []mediainfo.AudioTrack{track("en")}, "Ironwake.2013.1080p.BluRay.x264-SPARKS", "", ""},
		{"original: an English dub of a Korean film", original, tide, []mediainfo.AudioTrack{track("en")}, untagged,
			"Import held: the audio isn't the original language", "Its audio is English, and Tidehouse's profile wants its original language (Korean)." + guessed},
		// Spoken languages not known yet: what the original audio is can't be
		// told, so nothing is held on the guess (a review of
		// 6112b50: Snowpiercer's English file would have been).
		{"original, spoken not known: Snowpiercer-like English audio", original, ironNotKnown, []mediainfo.AudioTrack{track("en")}, "Ironwake.2013.1080p.BluRay.x264-SPARKS", "", ""},
		{"original, spoken not known: nothing to judge a dub by", original, tideNotKnown, []mediainfo.AudioTrack{track("en")}, untagged, "", ""},
		{"a named language, spoken not known: the audio is a fact", english, tideNotKnown, []mediainfo.AudioTrack{track("ko")}, untagged,
			"Import held: the audio isn't English", "Its audio is Korean, and Tidehouse's profile wants English." + guessed},
		{"any language will do", decision.Profile{Language: "any"}, tide, []mediainfo.AudioTrack{track("ko")}, untagged, "", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			probed := 0
			im := &Importer{Log: slog.New(slog.NewTextHandler(io.Discard, nil)), Probe: func(context.Context, string) (mediainfo.Facts, error) {
				probed++
				return mediainfo.Facts{AudioTracks: c.tracks}, nil
			}}
			read, b := im.audioCheck(context.Background(), c.p, c.it, "video.mkv", c.release, false)
			switch {
			case c.title == "" && b != nil:
				t.Fatalf("held: %s: %s", b.Title, b.Detail)
			case c.title != "" && b == nil:
				t.Fatal("not held")
			case b != nil && (b.Code != CodeWrongAudio || b.Title != c.title || b.Detail != c.detail):
				t.Fatalf("held as %s:\n  %s\n  %s", b.Code, b.Title, b.Detail)
			}
			// Nothing to check, nothing read: no ffprobe run for nothing.
			if want := decision.WantedAudio(c.p, c.it); (len(want) == 0) != (probed == 0) || (read == nil) != (probed == 0) {
				t.Fatalf("wanted %v, probed %d times, kept %v", want, probed, read != nil)
			}
		})
	}

	// Import anyway, no ffprobe, and a file ffprobe can't read: never held.
	im := &Importer{Log: slog.New(slog.NewTextHandler(io.Discard, nil)), Probe: func(context.Context, string) (mediainfo.Facts, error) {
		return mediainfo.Facts{AudioTracks: []mediainfo.AudioTrack{track("ko")}}, nil
	}}
	if _, b := im.audioCheck(context.Background(), english, tide, "video.mkv", untagged, true); b != nil {
		t.Fatal("Import anyway was held")
	}
	im.Probe = nil
	if _, b := im.audioCheck(context.Background(), english, tide, "video.mkv", untagged, false); b != nil {
		t.Fatal("held without ffprobe")
	}
	im.Probe = func(context.Context, string) (mediainfo.Facts, error) {
		return mediainfo.Facts{}, errors.New("moov atom not found")
	}
	if read, b := im.audioCheck(context.Background(), english, tide, "video.mkv", untagged, false); b != nil || read != nil {
		t.Fatal("a file ffprobe couldn't read was held, or its failure kept as its facts")
	}
}
