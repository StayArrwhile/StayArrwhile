package api

import "testing"

// TestUpgradeWord is item 92: an upgrade says what it was. A word of the
// title isn't a proper or a repack, as the engine reads it.
func TestUpgradeWord(t *testing.T) {
	for _, c := range []struct {
		release, quality string
		episode          bool
		want             string
	}{
		{"Northlight.2024.REPACK.1080p.WEB-DL.DDP5.1.H.264-GULL", "WEBDL-1080p", false, "REPACK"},
		{"Northlight.2024.PROPER.1080p.WEB-DL.DDP5.1.H.264-GULL", "WEBDL-1080p", false, "PROPER"},
		{"Northlight.2024.2160p.UHD.BluRay.x265-LANTERN", "Bluray-2160p", false, "2160p"},
		{"Northlight.2024.1080p.BluRay.REMUX.AVC-LANTERN", "Remux-1080p", false, "REMUX"},
		{"The.Proper.Film.2024.1080p.BluRay.x264-GRP", "Bluray-1080p", false, "1080p"},
		{"The.Proper.Film.2024.PROPER.1080p.BluRay.x264-GRP", "Bluray-1080p", false, "PROPER"},
		{"Undertow.S01E02.A.Proper.Send.Off.1080p.WEB-DL.DDP5.1.H.264-GRP", "WEBDL-1080p", true, "1080p"},
		{"Undertow.S01E02.A.Proper.Send.Off.REPACK.1080p.WEB-DL.DDP5.1.H.264-GRP", "WEBDL-1080p", true, "REPACK"},
	} {
		if got := upgradeWord(c.release, c.quality, c.episode); got != c.want {
			t.Errorf("upgradeWord(%q) = %q, want %q", c.release, got, c.want)
		}
	}
}
