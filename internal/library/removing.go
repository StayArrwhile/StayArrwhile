package library

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"time"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/events"
	"github.com/stayarrwhile/stayarrwhile/internal/itemlock"
)

// RemoveWait is how long a removal waits for a title's turn: an import
// ends in that time, a move to another disk doesn't.
var RemoveWait = 5 * time.Second

// removingTurn takes the turns of the items a removal touches (a film, a
// series, or an artist's albums), in id order as a move takes them.
// Item 156 M-3: a title removed while its folder was copied to another
// disk left a full copy, untracked, in the new root (which Found on disk
// then offered back), and the files the owner chose to keep were moved
// away. Every removal now takes the title's turn first, and while it is
// being moved it says so instead.
func removingTurn(ctx context.Context, items *itemlock.Locks, kind string, ids []int64, title string) (func(), error) {
	if items == nil {
		return func() {}, nil
	}
	ids = slices.Clone(ids)
	slices.Sort(ids)
	var unlocks []func()
	release := func() {
		for i := len(unlocks) - 1; i >= 0; i-- {
			unlocks[i]()
		}
	}
	for _, id := range ids {
		unlock, ok := items.LockWithin(ctx, kind, id, RemoveWait)
		if !ok {
			release()
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			return nil, &Problem{Status: http.StatusConflict, Title: "Being moved",
				Detail: title + "'s files are being moved to another root folder (or imported) right now, so it can't be removed yet.",
				Fix:    "Remove it once Activity shows the move has finished."}
		}
		unlocks = append(unlocks, unlock)
	}
	return release, nil
}

// Removing takes the film's turn for a removal: hold it while its file is
// recycled and the film deleted. A 409 Problem while it is being moved.
func (f *Films) Removing(ctx context.Context, id int64) (func(), error) {
	film, err := f.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	return removingTurn(ctx, f.Items, "film", []int64{id}, film.Title)
}

// Removing takes the series' turn for a removal (see Films.Removing).
func (s *Series) Removing(ctx context.Context, id int64) (func(), error) {
	sr, err := s.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	return removingTurn(ctx, s.Items, "series", []int64{id}, sr.Title)
}

// Removing takes the turns of an artist's albums for a removal (a move
// takes the same ones; see Films.Removing).
func (m *Music) Removing(ctx context.Context, artistID int64) (func(), error) {
	ar, err := m.DB.Q.GetArtist(ctx, artistID)
	if err != nil {
		return nil, notFound(err)
	}
	albums, err := m.DB.Q.ListAlbumsForArtist(ctx, artistID)
	if err != nil {
		return nil, err
	}
	ids := make([]int64, 0, len(albums))
	for _, al := range albums {
		ids = append(ids, al.ID)
	}
	return removingTurn(ctx, m.Items, "album", ids, ar.Name)
}

// Delete removes an artist (files stay on disk).
func (m *Music) Delete(ctx context.Context, id int64) error {
	ar, err := m.Artist(ctx, id)
	if err != nil {
		return err
	}
	files := []int64{}
	albums, _ := m.DB.Q.ListAlbumsForArtist(ctx, id)
	albumIDs := make([]int64, 0, len(albums))
	for _, al := range albums {
		albumIDs = append(albumIDs, al.ID)
		mfs, _ := m.DB.Q.ListTrackFilesForAlbum(ctx, al.ID)
		for _, f := range mfs {
			files = append(files, f.ID)
		}
	}
	if err := forgetTitle(ctx, m.DB, titleRows{"artist", []int64{id}}, titleRows{"album", albumIDs}); err != nil {
		return err
	}
	// The artist and its file records go together (item 172): a record
	// left would claim a file for nothing in the library.
	if err := m.DB.Tx(ctx, func(q *dbgen.Queries) error {
		if err := q.DeleteArtist(ctx, id); err != nil {
			return fmt.Errorf("remove artist: %w", err)
		}
		for _, f := range files {
			if err := q.DeleteMediaFile(ctx, f); err != nil {
				return fmt.Errorf("forget the artist's files: %w", err)
			}
		}
		return nil
	}); err != nil {
		return err
	}
	m.Log.Info("artist removed", "artist_id", id, "name", ar.Name, "files_left_on_disk", len(files))
	m.Bus.Publish(EventItemDeleted, events.Everyone, ItemEvent{Kind: "artist", ID: id, Title: ar.Name})
	return nil
}
