package api

import "testing"

// TestUpgradeWord is item 92: an upgrade says what it was.
func TestUpgradeWord(t *testing.T) {
	for _, c := range []struct{ release, quality, want string }{
		{"Northlight.2024.REPACK.1080p.WEB-DL.DDP5.1.H.264-GULL", "WEBDL-1080p", "REPACK"},
		{"Northlight.2024.PROPER.1080p.WEB-DL.DDP5.1.H.264-GULL", "WEBDL-1080p", "PROPER"},
		{"Northlight.2024.2160p.UHD.BluRay.x265-LANTERN", "Bluray-2160p", "2160p"},
		{"Northlight.2024.1080p.BluRay.REMUX.AVC-LANTERN", "Remux-1080p", "REMUX"},
	} {
		if got := upgradeWord(c.release, c.quality); got != c.want {
			t.Errorf("upgradeWord(%q) = %q, want %q", c.release, got, c.want)
		}
	}
}
