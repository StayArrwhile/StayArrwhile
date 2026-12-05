package musicbrainz

import (
	"context"
	"errors"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Various Artists (item 161) is MusicBrainz's special artist for
// compilations. Its catalogue is enormous: browsing it paged through 2,000
// near-random release groups and up to 5,000 releases at one request a
// second, and the library showed 2,000 compilations, almost none of them
// the owner's. So it is never browsed: a compilation is looked up on its
// own, by its title (SearchReleaseGroups), and only the albums chosen are
// held.

// VariousArtistsMBID is MusicBrainz's Various Artists.
const VariousArtistsMBID = "89ad4ac3-39f7-470e-963a-56509c546377"

// VariousArtistsName is how the library names it.
const VariousArtistsName = "Various Artists"

// ErrVariousArtists refuses to browse Various Artists' catalogue.
var ErrVariousArtists = errors.New("the catalogue of Various Artists is never read whole: each compilation is looked up on its own")

// IsVariousArtists says whether an artist id or name is Various Artists:
// its MusicBrainz id, or a name folders and tags give it ("Various
// Artists", "Various", "VA", "V.A.", "V/A").
func IsVariousArtists(mbid, name string) bool {
	if strings.EqualFold(strings.TrimSpace(mbid), VariousArtistsMBID) {
		return true
	}
	n := strings.NewReplacer(".", "", "/", "", "_", " ").Replace(strings.ToLower(name))
	switch strings.Join(strings.Fields(n), " ") {
	case "various artists", "various", "va":
		return true
	}
	return false
}

// SearchReleaseGroups finds release groups by title, credited to the artist
// (artistMBID; "" for any), best first.
func (c *Client) SearchReleaseGroups(ctx context.Context, title, artistMBID string, limit int) ([]ReleaseGroup, error) {
	if limit <= 0 || limit > 25 {
		limit = 10
	}
	query := "releasegroup:" + luceneQuote(title)
	if artistMBID != "" {
		if !validMBID(artistMBID) {
			return nil, ErrNotFound
		}
		query += " AND arid:" + strings.ToLower(artistMBID)
	}
	var out struct {
		Groups []ReleaseGroup `json:"release-groups"`
	}
	q := url.Values{"query": {query}, "limit": {strconv.Itoa(limit)}}
	if err := c.get(ctx, "/release-group", q, time.Hour, &out); err != nil {
		return nil, err
	}
	return out.Groups, nil
}
