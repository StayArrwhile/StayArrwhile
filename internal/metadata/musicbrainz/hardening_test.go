package musicbrainz_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/metadata/musicbrainz"
	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
)

// TestSpacingCountsFromTheAnswer (v0.2.3, hardening F1): the client let a
// request go one interval after the previous one *left*. A request that is
// slow to arrive (the first on a new connection pays for DNS, TCP and TLS;
// on a busy machine, any of them) is then followed too closely at the
// server: here the first takes 400 ms to get there, so the second arrived
// about 0.6 s after it, and MusicBrainz answered 503. Under load that made
// TestRateLimitIsGlobal, TestClientAgainstFake and
// TestScanIsReadOnlyAndMatches fail now and then. The next request now
// waits a full interval from when the previous answer came back.
func TestSpacingCountsFromTheAnswer(t *testing.T) {
	fake := testfakes.NewMusicBrainz()
	defer fake.Close()
	var n atomic.Int64
	slowStart := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if n.Add(1) == 1 {
			time.Sleep(400 * time.Millisecond) // the first request is slow to reach MusicBrainz
		}
		fake.Config.Handler.ServeHTTP(w, r)
	}))
	defer slowStart.Close()

	c := musicbrainz.New(slowStart.URL)
	c.UserAgent = func() string { return musicbrainz.UserAgentFor("1.2.3", "") }
	ctx := context.Background()
	for i := 1; i <= 3; i++ {
		if _, err := c.Artist(ctx, testfakes.ArtistMBID(i)); err != nil {
			t.Fatal(err)
		}
	}
	rs := fake.Requests()
	if len(rs) != 3 {
		t.Errorf("%d requests reached MusicBrainz, want 3 (a 503 and a retry?)", len(rs))
	}
	for i := 1; i < len(rs); i++ {
		if gap := rs[i].At.Sub(rs[i-1].At); gap < time.Second {
			t.Errorf("request %d reached MusicBrainz %s after the one before, want at least 1 s", i+1, gap.Round(time.Millisecond))
		}
	}
	if st := c.Stats(); st.BackOffs != 0 {
		t.Errorf("MusicBrainz made the client back off %d times", st.BackOffs)
	}
}
