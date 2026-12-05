package decision

import (
	"testing"
)

// TestMinSeedersHighestOfThree: a torrent needs the highest of the
// profile's, the indexer's and the Media management minimum (v0.2.1,
// field notes items 23 and 24).
func TestMinSeedersHighestOfThree(t *testing.T) {
	const title = "Northlight.2024.2160p.WEB-DL.DDP5.1.H.265-FLUX"
	cases := []struct {
		name             string
		profile, indexer int
		global           int
		seeders          int
		want             string // "" = accepted
	}{
		{name: "profile is highest", profile: 20, indexer: 5, global: 1, seeders: 3,
			want: "Only 3 seeders; profile UHD-2160p needs at least 20"},
		{name: "indexer is highest", profile: 2, indexer: 10, global: 1, seeders: 3,
			want: "Only 3 seeders; indexer Lighthouse needs at least 10"},
		{name: "global is highest", profile: 0, indexer: 1, global: 4, seeders: 3,
			want: "Only 3 seeders; needs at least 4"},
		{name: "profile ties indexer: the profile is named", profile: 10, indexer: 10, global: 1, seeders: 9,
			want: "Only 9 seeders; profile UHD-2160p needs at least 10"},
		{name: "exactly the minimum passes", profile: 20, indexer: 5, global: 1, seeders: 20},
		{name: "well seeded passes", profile: 20, indexer: 25, global: 1, seeders: 300},
		{name: "every minimum off", profile: 0, indexer: 0, global: 0, seeders: 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := profile("UHD-2160p")
			p.MinSeeders = tc.profile
			ctx := ctxFor(t, p)
			ctx.Settings.MinSeeders = tc.global
			ctx.IndexerMinSeeders = func(id int) int {
				if id != 3 {
					t.Errorf("asked for indexer %d, want 3", id)
				}
				return tc.indexer
			}
			d := one(t, ctx, northlight, cand(title, torrent(tc.seeders)))
			got := ""
			for _, r := range d.Rejections {
				if r.Code == CodeMinSeeders {
					got = r.Message
					if r.Permanent {
						t.Error("min seeders must stay temporary, so a manual search can override it")
					}
				}
			}
			if got != tc.want {
				t.Errorf("rejection:\n got %q\nwant %q (all: %v)", got, tc.want, d.Rejections)
			}
			if n, _ := ctx.MinSeedersFor(d.Candidate); tc.want == "" && n > tc.seeders {
				t.Errorf("MinSeedersFor = %d, more than the %d seeders that passed", n, tc.seeders)
			}
		})
	}
}

// TestMinSeedersUsenetExempt: Usenet releases have no seeders, so none of
// the three minimums applies to them.
func TestMinSeedersUsenetExempt(t *testing.T) {
	p := profile("UHD-2160p")
	p.MinSeeders = 50
	ctx := ctxFor(t, p)
	ctx.Settings.MinSeeders = 10
	ctx.IndexerMinSeeders = func(int) int { return 30 }
	d := one(t, ctx, northlight, cand("Northlight.2024.2160p.WEB-DL.DDP5.1.H.265-FLUX"))
	if d.Candidate.Protocol != Usenet {
		t.Fatalf("fixture is %s, want usenet", d.Candidate.Protocol)
	}
	if d.Has(CodeMinSeeders) {
		t.Errorf("a Usenet release was held for seeders: %v", d.Rejections)
	}
	if !d.Accepted() {
		t.Errorf("rejected: %v", d.Rejections)
	}
}

// TestMinSeedersBlocksAutoButManualCanOverride: the automatic search grabs
// nothing under the minimum, while a manual search still lists the release,
// with the reason, as temporarily rejected (the Override button).
func TestMinSeedersBlocksAutoButManualCanOverride(t *testing.T) {
	p := profile("UHD-2160p")
	p.MinSeeders = 20
	cands := []Candidate{
		cand("Northlight.2024.2160p.WEB-DL.DDP5.1.H.265-FLUX", torrent(3)),
		cand("Northlight.2024.2160p.WEB-DL.DDP5.1.H.265-NTb", torrent(1)),
	}
	auto := ctxFor(t, p)
	if best, ok := Best(Evaluate(auto, northlight, cands)); ok {
		t.Fatalf("automatic search grabbed %s with %d seeders", best.Candidate.Title, best.Candidate.Seeders)
	}
	manual := ctxFor(t, p)
	manual.Search = "manual"
	ds := Evaluate(manual, northlight, cands)
	if len(ds) != 2 {
		t.Fatalf("manual search lists %d releases, want 2", len(ds))
	}
	for _, d := range ds {
		if !d.TemporarilyRejected() || !d.Has(CodeMinSeeders) {
			t.Errorf("%s: want a temporary min_seeders rejection, got %v", d.Candidate.Title, d.Rejections)
		}
	}
	if ds[0].Candidate.Seeders != 3 {
		t.Errorf("the better-seeded release should rank first, got %d seeders", ds[0].Candidate.Seeders)
	}
}

func TestSearchNote(t *testing.T) {
	p := profile("UHD-2160p")
	p.MinSeeders = 20
	ctx := ctxFor(t, p)
	ds := Evaluate(ctx, northlight, []Candidate{
		cand("Northlight.2024.2160p.WEB-DL.DDP5.1.H.265-FLUX", torrent(3)),
		cand("Northlight.2024.2160p.WEB-DL.DDP5.1.H.265-NTb", torrent(7)),
		cand("Northlight.2024.1080p.BluRay.x264-SPARKS", size(12), torrent(90)),
	})
	if got, want := SearchNote(ds), "needs 20+ seeders · the best had 7"; got != want {
		t.Errorf("note %q, want %q", got, want)
	}
	if ds[0].MinSeeders != 20 {
		t.Errorf("decision min seeders %d, want 20", ds[0].MinSeeders)
	}
	ds = Evaluate(ctx, northlight, []Candidate{cand("Northlight.2024.1080p.BluRay.x264-SPARKS", size(12), torrent(90))})
	if got, want := SearchNote(ds), "Bluray-1080p isn't allowed in profile UHD-2160p"; got != want {
		t.Errorf("note %q, want %q", got, want)
	}
	ds = Evaluate(ctx, northlight, []Candidate{cand("Northlight.2024.2160p.WEB-DL.DDP5.1.H.265-FLUX", torrent(30))})
	if got := SearchNote(ds); got != "" {
		t.Errorf("an accepted release left a note: %q", got)
	}
	if SearchNote(nil) != "" {
		t.Error("no releases should leave no note")
	}
}
