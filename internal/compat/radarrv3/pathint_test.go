package radarrv3

import (
	"math"
	"net/http/httptest"
	"strconv"
	"testing"
)

// TestPathInt: an {id} is read at an int's own size, so one an int can't
// hold is refused rather than wrapped round to another id.
func TestPathInt(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, in string
		want     int
		ok       bool
	}{
		{"an id", "7", 7, true},
		{"zero", "0", 0, true},
		{"negative", "-1", -1, true},
		{"the largest int", strconv.Itoa(math.MaxInt), math.MaxInt, true},
		{"the smallest int", strconv.Itoa(math.MinInt), math.MinInt, true},
		{"one past the largest int", strconv.FormatUint(uint64(math.MaxInt)+1, 10), 0, false},
		{"one below the smallest int", "-" + strconv.FormatUint(uint64(math.MaxInt)+2, 10), 0, false},
		{"not a number", "abc", 0, false},
		{"a decimal", "7.0", 0, false},
		{"none (a POST that creates)", "", 0, false},
	} {
		r := httptest.NewRequest("PUT", "/api/v3/qualityprofile/x", nil)
		r.SetPathValue("id", tc.in)
		got, ok := pathInt(r)
		if ok != tc.ok || (ok && got != tc.want) {
			t.Errorf("%s: pathInt(%q) = %d, %v; want %d, %v", tc.name, tc.in, got, ok, tc.want, tc.ok)
		}
	}
}
