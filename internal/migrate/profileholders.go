package migrate

import (
	"context"
	"fmt"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
)

// profileHolders counts what holds a StayArrwhile profile: films, series,
// artists, open requests and people allowed it. A profile held by any of
// them keeps the owner's settings; counting films only let an import
// overwrite one that held series (field notes item 133, R9-5). Being a
// default doesn't count: an untouched default takes the imported settings.
func profileHolders(ctx context.Context, q *dbgen.Queries, id int64) (int64, error) {
	var n int64
	for what, f := range map[string]func(context.Context, int64) (int64, error){
		"films": q.CountFilmsWithProfile, "series": q.CountSeriesWithProfile, "artists": q.CountArtistsWithProfile,
		"requests": func(ctx context.Context, id int64) (int64, error) { return q.CountOpenRequestsWithProfile(ctx, &id) },
	} {
		c, err := f(ctx, id)
		if err != nil {
			return 0, fmt.Errorf("count %s with profile %d: %w", what, id, err)
		}
		n += c
	}
	people, err := q.ListUsersAllowedProfile(ctx, id)
	if err != nil {
		return 0, fmt.Errorf("people allowed profile %d: %w", id, err)
	}
	return n + int64(len(people)), nil
}
