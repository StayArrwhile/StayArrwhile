package library

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"time"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
)

// albumTurn takes an album's turn on the app's one lock per title (item
// 157 D-9) for writing its tracks' file links: a refresh, an edition
// switch, or an import (which holds it itself) never relink the same
// album at once, and nothing relinks an album whose files are being moved
// (F35 stage 2, core's D-9 neighbour note: a refresh could undo an
// import's links, so the album looked wanted and was grabbed again). ok
// is false, and nothing is held, when it didn't come within wait; a wait
// of 0 doesn't wait at all (item 182.6: a move holds every album of the
// artist, so a loop over them that waits stalls for the whole move).
func (m *Music) albumTurn(ctx context.Context, albumID int64, wait time.Duration) (func(), bool) {
	if m.Items == nil {
		return func() {}, true
	}
	if wait <= 0 {
		return m.Items.TryLock("album", albumID)
	}
	return m.Items.LockWithin(ctx, "album", albumID, wait)
}

// ErrAlbumBusy: the album's turn didn't come in time (its files are being
// imported or moved), so nothing was looked at or changed.
var ErrAlbumBusy = errors.New("its files are being imported or moved right now; the next search looks again")

// busyOr is why an album's turn didn't come: ctx's end, or ErrAlbumBusy.
// A caller that decides on the album decides nothing then.
func busyOr(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return ErrAlbumBusy
}

// busyAlbum is ChooseRelease's answer while the album's turn is taken.
func busyAlbum(title string) error {
	return &Problem{Status: http.StatusConflict, Title: "Busy right now",
		Detail: title + "'s files are being imported or moved right now, so its edition can't change yet.",
		Fix:    "Pick the edition again once that has finished."}
}

var adoptNumberRe = regexp.MustCompile(`^\s*(?:(\d{1,2})[-._ ])?(\d{1,3})(?:\s*[-._)]\s*|\s+)`)

// adoptNumberLaterRe finds a track number after other words: " - 01 - "
// or " - 2-07 - " (disc and track).
var adoptNumberLaterRe = regexp.MustCompile(`\s-\s(?:(\d{1,2})[-.])?(\d{1,3})\s-\s`)

// adoptFiles links an album's files that belong to no track yet (the *arr
// import brings them before the track lists) to the chosen release's
// tracks by disc and track number from the file name. Files are only
// looked at by name, never opened.
func (m *Music) adoptFiles(ctx context.Context, albumID int64) error {
	al, err := m.Album(ctx, albumID)
	if err != nil || al.SelectedReleaseID == nil {
		return nil //nolint:nilerr // nothing to link to yet
	}
	files, err := m.DB.Q.ListTrackFilesForAlbum(ctx, albumID)
	if err != nil || len(files) == 0 {
		return err
	}
	linked, err := m.DB.Q.ListAlbumTrackFiles(ctx, albumID)
	if err != nil {
		return err
	}
	used := map[int64]bool{}
	for _, t := range linked {
		used[*t.FileID] = true
	}
	tracks, err := m.DB.Q.ListReleaseTracks(ctx, *al.SelectedReleaseID)
	if err != nil {
		return err
	}
	discs := map[int64]bool{}
	for _, t := range tracks {
		discs[t.Disc] = true
	}
	for _, f := range files {
		if used[f.ID] {
			continue
		}
		disc, num, ok := numberOfFile(f.Path)
		if !ok {
			continue
		}
		for _, t := range tracks {
			if t.FileID == nil && t.Number == num && (t.Disc == disc || len(discs) == 1) {
				id := f.ID
				if err := m.DB.Q.SetTrackFile(ctx, dbgen.SetTrackFileParams{ID: t.ID, FileID: &id}); err != nil {
					return err
				}
				t.FileID = &id
				break
			}
		}
	}
	return nil
}
