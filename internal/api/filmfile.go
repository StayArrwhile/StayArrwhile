package api

import (
	"context"
	"database/sql"
	"errors"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
)

// filmFile is the film's file, read so that an import replacing it can't
// come between the two reads. The import points the film at its new file
// and deletes the old file's row in one transaction, so a film read just
// before pointed at a row gone by the time its file was read, and its page
// said "on disk" with no file. When the row is gone, the film is read again
// (f is updated) for the file it points at now.
func (s *Server) filmFile(ctx context.Context, f *dbgen.Film) (dbgen.MediaFile, bool) {
	for range 3 {
		if f.FileID == nil {
			return dbgen.MediaFile{}, false
		}
		mf, err := s.DB.Q.GetMediaFile(ctx, *f.FileID)
		if !errors.Is(err, sql.ErrNoRows) {
			return mf, err == nil
		}
		again, err := s.DB.Q.GetFilm(ctx, f.ID)
		if err != nil {
			return dbgen.MediaFile{}, false
		}
		*f = again
	}
	return dbgen.MediaFile{}, false
}
