package api

import (
	"context"
	"fmt"
	"strings"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
)

// rootUsage is what lives in a root folder, of every kind (field-notes
// item 20): films, series and artists, and the bytes their files use. An
// item counts when it points at the root or its path is inside it, so a
// root is never removed from under an item whose link was lost.
type rootUsage struct {
	Films, Series, Artists int
	Bytes                  int64
}

func (u rootUsage) total() int { return u.Films + u.Series + u.Artists }

// itemsFor is the count shown for the root's own kind.
func (u rootUsage) itemsFor(kind string) int {
	switch kind {
	case "tv":
		return u.Series
	case "music":
		return u.Artists
	}
	return u.Films
}

// describe says what is in the root: "1 film", "2 series and 3 artists".
func (u rootUsage) describe() string {
	var parts []string
	add := func(n int, one, many string) {
		if n == 1 {
			parts = append(parts, "1 "+one)
		} else if n > 1 {
			parts = append(parts, fmt.Sprintf("%d %s", n, many))
		}
	}
	add(u.Films, "film", "films")
	add(u.Series, "series", "series")
	add(u.Artists, "artist", "artists")
	switch len(parts) {
	case 0:
		return "nothing"
	case 1:
		return parts[0]
	}
	return strings.Join(parts[:len(parts)-1], ", ") + " and " + parts[len(parts)-1]
}

const inRoot = `(root_folder_id = ?1 OR path = ?2 OR substr(path, 1, length(?2) + 1) = ?2 || '/')`

func (s *Server) rootUsage(ctx context.Context, rf dbgen.RootFolder) (rootUsage, error) {
	var u rootUsage
	path := strings.TrimRight(rf.Path, "/")
	for _, q := range []struct {
		dst *int
		sql string
	}{
		{&u.Films, `SELECT count(*) FROM films WHERE ` + inRoot},
		{&u.Series, `SELECT count(*) FROM series WHERE ` + inRoot},
		{&u.Artists, `SELECT count(*) FROM artists WHERE ` + inRoot},
	} {
		if err := s.DB.SQL.QueryRowContext(ctx, q.sql, rf.ID, path).Scan(q.dst); err != nil {
			return u, fmt.Errorf("count items in %s: %w", rf.Path, err)
		}
	}
	// Each file once: a double episode shares its file.
	err := s.DB.SQL.QueryRowContext(ctx, `SELECT coalesce(sum(size), 0) FROM media_files WHERE id IN (
		SELECT file_id FROM films WHERE file_id IS NOT NULL AND `+inRoot+`
		UNION SELECT e.file_id FROM episodes e JOIN series ON series.id = e.series_id
			WHERE e.file_id IS NOT NULL AND series.id IN (SELECT id FROM series WHERE `+inRoot+`)
		UNION SELECT t.file_id FROM tracks t JOIN albums al ON al.id = t.album_id
			WHERE t.file_id IS NOT NULL AND al.artist_id IN (SELECT id FROM artists WHERE `+inRoot+`))`, rf.ID, path).Scan(&u.Bytes)
	if err != nil {
		return u, fmt.Errorf("add up sizes in %s: %w", rf.Path, err)
	}
	return u, nil
}
