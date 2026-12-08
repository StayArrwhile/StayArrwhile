package musicbrainz_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stayarrwhile/stayarrwhile/internal/httpx"
	"github.com/stayarrwhile/stayarrwhile/internal/metadata/musicbrainz"
)

// The owner types the MusicBrainz address (Settings · General), so its
// client is guarded like every typed address: it never calls a link-local
// or cloud metadata address.
func TestTheMusicBrainzClientIsGuarded(t *testing.T) {
	t.Parallel()
	c := musicbrainz.New("http://169.254.169.254")
	c.UserAgent = func() string { return musicbrainz.UserAgentFor("1.2.3", "") }
	if _, err := c.Artist(context.Background(), "b1a9c0e0-0000-4000-8000-000000000001"); !errors.Is(err, httpx.ErrBlockedAddress) {
		t.Fatalf("a lookup at a cloud metadata address: %v, want it refused", err)
	}
}
