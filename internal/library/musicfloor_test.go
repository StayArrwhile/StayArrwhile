package library

import (
	"context"
	"testing"

	"github.com/stayarrwhile/stayarrwhile/internal/decision"
)

// TestFactoryMusicProfilesLetVinylThrough is audit R1-11 (field notes item
// 125) on an install from before v0.4.3: an untouched Lossless profile gets
// the minimum score that lets vinyl rips through; one the owner changed is
// left as it is.
func TestFactoryMusicProfilesLetVinylThrough(t *testing.T) {
	ctx := context.Background()
	p := testProfiles(t)
	if err := p.EnsureDefaults(ctx); err != nil {
		t.Fatal(err)
	}
	byName := func() map[string]decision.Profile {
		ps, err := p.MusicProfiles(ctx)
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]decision.Profile{}
		for _, pr := range ps {
			out[pr.Name] = pr
		}
		return out
	}
	ps := byName()
	if ps[decision.ProfileLossless].MinFormatScore != decision.MusicVinylFloor {
		t.Fatalf("a new install's Lossless minimum = %d", ps[decision.ProfileLossless].MinFormatScore)
	}
	// As v0.4.2 seeded them; the owner then raised Lossless 24-bit's CD score.
	l := ps[decision.ProfileLossless]
	l.MinFormatScore = 0
	if _, err := p.Save(ctx, l); err != nil {
		t.Fatal(err)
	}
	l24 := ps[decision.ProfileLossless24]
	l24.MinFormatScore = 0
	for id := range l24.FormatScores {
		if l24.FormatScores[id] == 5 { // CD
			l24.FormatScores[id] = 20
		}
	}
	if _, err := p.Save(ctx, l24); err != nil {
		t.Fatal(err)
	}
	if err := p.EnsureDefaults(ctx); err != nil {
		t.Fatal(err)
	}
	ps = byName()
	if got := ps[decision.ProfileLossless].MinFormatScore; got != decision.MusicVinylFloor {
		t.Errorf("the untouched Lossless profile's minimum = %d, want %d", got, decision.MusicVinylFloor)
	}
	if got := ps[decision.ProfileLossless24].MinFormatScore; got != 0 {
		t.Errorf("the owner's changed Lossless 24-bit was changed too: minimum %d", got)
	}
}
