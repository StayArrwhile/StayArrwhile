package decision

import (
	"testing"

	"github.com/stayarrwhile/stayarrwhile/internal/quality"
)

// TestAnAnimeVersionIsItsOwnGroupsFix is Sonarr's anime version rule with
// absolute numbering: [SubsPlease]'s 19v2 replaces its own 19, and
// [Erai-raws]' 19v2 doesn't, as a v2 is a group's fix of its own release.
func TestAnAnimeVersionIsItsOwnGroupsFix(t *testing.T) {
	p, fs := defaultProfile(t, ProfileAny)
	ctx := &Context{Now: now, Profile: p, Definitions: map[int]QualityDefinition{}, Formats: fs,
		DelayProfiles: []DelayProfile{DefaultDelayProfile()}, Settings: DefaultSettings(), Search: "manual", FreeSpace: -1}
	it := Item{Kind: "episode", SeriesType: "anime", Title: "Kite Runner Hana", Season: 2, Episodes: []int{7}, EpisodeIDs: []int64{207},
		Label: "S02E07", OriginalLanguage: "japanese"}
	it.Existing = &ExistingFile{QualityID: quality.HDTV1080p.ID, Revision: quality.Revision{Version: 1}, ReleaseGroup: "SubsPlease"}

	own := one(t, ctx, it, cand("[SubsPlease] Kite Runner Hana - 19v2 (1080p) [ABCD1234].mkv", size(1.4)))
	if own.Revision.Version != 2 || own.Revision.IsRepack || own.Parsed.ReleaseGroup != "SubsPlease" {
		t.Fatalf("setup: the v2 reads as revision %+v, group %q", own.Revision, own.Parsed.ReleaseGroup)
	}
	if !own.Accepted() {
		t.Errorf("SubsPlease's own v2 should replace its episode: %v", messages(own))
	}
	other := one(t, ctx, it, cand("[Erai-raws] Kite Runner Hana - 19v2 (1080p) [0F0F0F0F].mkv", size(1.4)))
	if other.Accepted() {
		t.Errorf("Erai-raws' v2 (revision %+v) replaces SubsPlease's episode of the same quality", other.Revision)
	}
}
