package acquire

import (
	"context"
	"errors"
	"os"
	"path/filepath"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
)

// errStillThere ends dropMissing's transaction without a change.
var errStillThere = errors.New("the file is still recorded and linked as it was")

// dropMissing forgets a library file the disk scan found missing, in one
// transaction (BEGIN IMMEDIATE, so no import commits in the middle) that
// first checks again: the file record is still the one the scan read (same
// id and path: media_files ids can be reused), the file still isn't on
// disk, and unlink, which clears the title's or episodes' link to it,
// agrees it is still theirs. Otherwise an upgrade imported since the scan
// read the old record is left alone: the scan used to clear the title's
// link to the new file and the title was downloaded again (audit R2-6).
// It reports whether it dropped the file.
func (j *Jobs) dropMissing(ctx context.Context, mf dbgen.MediaFile, unlink func(q *dbgen.Queries) error) (bool, error) {
	err := j.S.DB.Tx(ctx, func(q *dbgen.Queries) error {
		cur, err := q.GetMediaFile(ctx, mf.ID)
		if err != nil || cur.Path != mf.Path {
			return errStillThere
		}
		if _, err := os.Stat(filepath.FromSlash(mf.Path)); !errors.Is(err, os.ErrNotExist) {
			return errStillThere
		}
		if err := unlink(q); err != nil {
			return err
		}
		return q.DeleteMediaFile(ctx, mf.ID)
	})
	if errors.Is(err, errStillThere) {
		return false, nil
	}
	return err == nil, err
}

// dropMissingFilmFile is dropMissing for a film's file: only while the film
// still links that record, and only in its turn, taken without waiting
// (F35 stage 2): a move renames a folder before it records the new path,
// which the transaction can't see, so a film being moved or imported is
// left for the next scan.
func (j *Jobs) dropMissingFilmFile(ctx context.Context, f dbgen.Film, mf dbgen.MediaFile) (bool, error) {
	unlock, ok := j.S.items().TryLock("film", f.ID)
	if !ok {
		return false, nil
	}
	defer unlock()
	return j.dropMissing(ctx, mf, func(q *dbgen.Queries) error {
		cur, err := q.GetFilm(ctx, f.ID)
		if err != nil || cur.FileID == nil || *cur.FileID != mf.ID {
			return errStillThere
		}
		if err := q.SetFilmFile(ctx, dbgen.SetFilmFileParams{ID: f.ID, FileID: nil}); err != nil {
			return err
		}
		_, err = q.AddHistory(ctx, dbgen.AddHistoryParams{
			At: j.S.Clock.Now().UnixMilli(), ItemKind: "film", ItemID: f.ID, Event: "deleted", SourceTitle: filepath.Base(mf.Path),
			QualityID: mf.QualityID, DataJson: `{"reason":"The file is missing from disk"}`,
		})
		return err
	})
}

// dropMissingEpisodeFile is dropMissing for an episode file: the episodes
// it unlinks are the ones linked to it inside the transaction, in the
// series' turn, as dropMissingFilmFile's.
func (j *Jobs) dropMissingEpisodeFile(ctx context.Context, sr dbgen.Series, mf dbgen.MediaFile) (bool, error) {
	unlock, ok := j.S.items().TryLock("series", sr.ID)
	if !ok {
		return false, nil
	}
	defer unlock()
	return j.dropMissing(ctx, mf, func(q *dbgen.Queries) error {
		// A rename of a renumbered file a stop interrupted: it is at the
		// name it was going to, and the next refresh records it there.
		if rf, err := q.GetRenumberedFile(ctx, mf.ID); err == nil && rf.RenamingTo != "" {
			if _, err := os.Lstat(filepath.FromSlash(rf.RenamingTo)); err == nil {
				return errStillThere
			}
		}
		eps, err := q.ListEpisodesByFile(ctx, &mf.ID)
		if err != nil {
			return err
		}
		for _, e := range eps {
			if err := q.SetEpisodeFile(ctx, dbgen.SetEpisodeFileParams{ID: e.ID, FileID: nil}); err != nil {
				return err
			}
			if _, err := q.AddHistory(ctx, dbgen.AddHistoryParams{
				At: j.S.Clock.Now().UnixMilli(), ItemKind: "episode", ItemID: e.ID, SeriesID: sr.ID, Event: "deleted",
				SourceTitle: filepath.Base(mf.Path), QualityID: mf.QualityID, DataJson: `{"reason":"The file is missing from disk"}`,
			}); err != nil {
				return err
			}
		}
		return nil
	})
}
