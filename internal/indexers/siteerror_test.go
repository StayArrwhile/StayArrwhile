package indexers

import (
	"fmt"
	"testing"

	"github.com/stayarrwhile/stayarrwhile/internal/indexers/cardigann"
)

// A site's own "too many requests" page (a definition's search error) is a
// rate limit: the indexer rests at once, as after a 429, instead of being
// asked twice more before its third failure rests it. Other pages a site
// shows instead of results are plain errors, as before.
func TestASitesTooManyRequestsPageRestsAtOnce(t *testing.T) {
	for _, c := range []struct {
		msg  string
		want string
	}{
		{"Too many requests. Try again in a minute.", ReasonRateLimited},
		{"You have hit the rate limit", ReasonRateLimited},
		{"Слишком много запросов. Попробуйте позже.", ReasonRateLimited},
		{"RuTracker says: too many requests. StayArrwhile waits before asking again", ReasonRateLimited},
		{"Nothing was found", ReasonError},
		{"Search is switched off for maintenance", ReasonError},
	} {
		err := fmt.Errorf("search: %w", &cardigann.SiteError{Msg: c.msg})
		reason, rest := classify(err, 1)
		if reason != c.want || rest <= 0 {
			t.Errorf("%q: %s for %s, want %s", c.msg, reason, rest, c.want)
		}
		if restsAtOnce(reason) != (c.want == ReasonRateLimited) {
			t.Errorf("%q: rests at once = %v", c.msg, restsAtOnce(reason))
		}
	}
}
