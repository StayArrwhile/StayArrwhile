package decision

import (
	"strings"
	"testing"
)

// Field notes item 117: The X-Files' search found 1,845 results and its
// line said only `Couldn't match "The School Nurse Files 2020"`. Releases
// for other titles rank above the right title at a quality the profile
// doesn't allow, so the reason came from a title nobody asked for. It
// comes from the closest candidates now, with the counts.
func TestTheReasonComesFromTheRightTitle(t *testing.T) {
	ctx := ctxFor(t, profile("UHD-2160p"))
	ds := Evaluate(ctx, northlight, []Candidate{
		cand("The.School.Nurse.Files.2020.2160p.NF.WEB-DL.DDP5.1.HDR.H.265-FLUX", size(14)),
		cand("Halcyon.Road.2021.2160p.WEB-DL.DDP5.1.H.265-FLUX", size(16)),
		cand("Northlight.2024.1080p.BluRay.x264-SPARKS", size(12)),
		cand("Northlight.2024.1080p.WEB-DL.DDP5.1.H.264-FLUX", size(6)),
	})
	if !ds[0].mismatched() {
		t.Fatalf("the case isn't set up: %s ranks first", ds[0].Candidate.Title)
	}
	if got := Reason(ds); !strings.HasSuffix(got, "-1080p isn't allowed in profile UHD-2160p · 2 turned down for quality, 2 for another title") {
		t.Fatalf("reason: %q", got)
	}
	if note := SearchNote(ds); !strings.Contains(note, "isn't allowed") {
		t.Fatalf("the title page's note still names another title: %q", note)
	}
}

// When nothing was this title, the mismatch is the reason, alone.
func TestATitleMismatchIsTheReasonOnlyWhenNothingMatched(t *testing.T) {
	ctx := ctxFor(t, profile("UHD-2160p"))
	ds := Evaluate(ctx, northlight, []Candidate{
		cand("The.School.Nurse.Files.2020.2160p.NF.WEB-DL.DDP5.1.HDR.H.265-FLUX", size(14)),
		cand("Halcyon.Road.2021.2160p.WEB-DL.DDP5.1.H.265-FLUX", size(16)),
	})
	if got := Reason(ds); got != ds[0].Rejections[0].Message || !ds[0].mismatched() {
		t.Fatalf("reason = %q", got)
	}
}

// One candidate: its reason, no counts; something accepted: no reason.
func TestTheReasonForOneOrAnAcceptedRelease(t *testing.T) {
	ctx := ctxFor(t, profile("UHD-2160p"))
	ds := Evaluate(ctx, northlight, []Candidate{cand("Northlight.2024.1080p.BluRay.x264-SPARKS", size(12))})
	if got := Reason(ds); got != "Bluray-1080p isn't allowed in profile UHD-2160p" {
		t.Fatalf("one: %q", got)
	}
	ds = Evaluate(ctx, northlight, []Candidate{
		cand("Northlight.2024.1080p.BluRay.x264-SPARKS", size(12)),
		cand("Northlight.2024.2160p.WEB-DL.DDP5.1.H.265-FLUX", size(18)),
	})
	if got := Reason(ds); got != "" {
		t.Fatalf("accepted: %q", got)
	}
}

// The counts take the commonest groups first.
func TestTheCountsSayWhatTurnedThemDown(t *testing.T) {
	ctx := ctxFor(t, profile("UHD-2160p"))
	ds := Evaluate(ctx, northlight, []Candidate{
		cand("Northlight.2024.2160p.WEB-DL.DDP5.1.H.265-FLUX", size(18), torrent(0)),
		cand("Northlight.2024.2160p.WEB-DL.DDP5.1.H.265-NTb", size(18), torrent(0)),
		cand("Northlight.2024.1080p.BluRay.x264-SPARKS", size(12)),
		cand("Halcyon.Road.2021.2160p.WEB-DL.DDP5.1.H.265-FLUX", size(16)),
	})
	if got := Reason(ds); !strings.HasSuffix(got, " · 2 turned down for seeders, 1 for quality, 1 for another title") {
		t.Fatalf("reason: %q", got)
	}
}
