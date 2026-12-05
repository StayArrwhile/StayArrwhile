package acquire

import (
	"reflect"
	"testing"
)

// TestUpgradeSearchRotates is audit R1-9 (field notes item 125): the
// series upgrade search spent its whole batch on the alphabetically first
// series on every run. It now takes the episodes searched longest ago,
// across every series.
func TestUpgradeSearchRotates(t *testing.T) {
	// Series 1 (first by title) has 3 stuck episodes searched last run;
	// series 2 and 3 have never been upgrade-searched.
	below := []upgradeEpisode{
		{1, 11, 500}, {1, 12, 500}, {1, 13, 500},
		{2, 21, 0}, {2, 22, 0},
		{3, 31, 0},
	}
	got := pickUpgradeEpisodes(below, 4)
	want := []upgradeBatch{{2, []int64{21, 22}}, {3, []int64{31}}, {1, []int64{11}}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("picked %v, want %v", got, want)
	}
	if got := pickUpgradeEpisodes(nil, 20); len(got) != 0 {
		t.Errorf("nothing below cutoff: %v", got)
	}
}
