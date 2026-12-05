package library

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/metadata/tmdb"
)

// Collections (v0.3.2, field notes F24): each film remembers the TMDB
// collection it belongs to, and each collection's films are kept once, so
// the Films page's Collections row and a film's "2 of 3 here" read only
// the database. Both are filled in when a film is added or refreshed.

// collectionStale is how long a collection's list of films is trusted.
const collectionStale = 7 * 24 * time.Hour

// CollectionName is a collection's name as shown: TMDB's names end in
// "Collection" ("The Northern Coast Collection"), which a row headed
// Collections doesn't need to repeat.
func CollectionName(name string) string {
	n := strings.TrimSpace(name)
	if short := strings.TrimSpace(strings.TrimSuffix(n, "Collection")); short != "" && short != n {
		return short
	}
	return n
}

// CollectionParts decodes a collection's film ids (TMDB's, in release order).
func CollectionParts(c dbgen.Collection) []int {
	var ids []int
	_ = json.Unmarshal([]byte(c.PartsJson), &ids)
	return ids
}

// noteCollection records the film's collection (0 = none) and tagline, and
// reads the collection's films from TMDB when they aren't known or are a
// week old. A failure leaves what was known: it never fails a refresh.
func (f *Films) noteCollection(ctx context.Context, filmID int64, m *tmdb.Movie) {
	now := f.Clock.Now()
	var cid int64
	if c := m.BelongsToCollection; c != nil && c.ID > 0 {
		cid = int64(c.ID)
	}
	if err := f.DB.Q.SetFilmCollection(ctx, dbgen.SetFilmCollectionParams{ID: filmID, CollectionID: cid, Tagline: m.Tagline, Now: now.UnixMilli()}); err != nil {
		f.Log.Warn("film's collection not saved", "film_id", filmID, "err", err)
		return
	}
	if cid == 0 {
		return
	}
	c := m.BelongsToCollection
	if err := f.DB.Q.UpsertCollection(ctx, dbgen.UpsertCollectionParams{TmdbID: cid, Name: c.Name, PosterPath: c.PosterPath, BackdropPath: c.BackdropPath}); err != nil {
		f.Log.Warn("collection not saved", "collection", cid, "err", err)
		return
	}
	row, err := f.DB.Q.GetCollection(ctx, cid)
	if err != nil || now.Sub(time.UnixMilli(row.RefreshedAt)) < collectionStale {
		return
	}
	full, err := f.TMDB.Collection(ctx, c.ID)
	if err != nil {
		f.Log.Debug("collection's films not read", "collection", cid, "err", err)
		return
	}
	ids := make([]int, 0, len(full.Parts))
	for _, p := range full.Parts {
		if p.ID > 0 {
			ids = append(ids, p.ID)
		}
	}
	b, _ := json.Marshal(ids)
	if err := f.DB.Q.SetCollectionParts(ctx, dbgen.SetCollectionPartsParams{TmdbID: cid, Overview: full.Overview, PartsJson: string(b), Now: now.UnixMilli()}); err != nil {
		f.Log.Warn("collection's films not saved", "collection", cid, "err", err)
	}
}
