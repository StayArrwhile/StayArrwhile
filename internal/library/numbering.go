package library

// How a season's episodes are numbered: absolute numbers for anime, and
// rows TMDB renumbered followed by their ids (item 150).

import (
	"context"
	"fmt"
	"sort"
	"strings"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/metadata/tmdb"
)

// followRenumbered moves the episodes TMDB renumbered (item 150). TMDB
// keeps an episode's id when it renumbers a season: a pilot split in two
// moves every later episode up one. Upserted by number, each file stayed
// on its old number, now another episode, and the season's new last
// number, an episode already held, was wanted and downloaded again. Now an
// episode found under a new season or number by its TMDB id keeps its row,
// and with it its file, monitoring and history, as Sonarr follows TVDB's
// ids. Moved rows are parked first, so they never collide on the way. A
// row whose new place is held by one that isn't moving (an episode TMDB no
// longer lists), or wanted by two, stays where it is. A moved episode's
// file is marked as renumbered: its name still says the old number, and
// the refresh then renames it to match (RenameRenumbered), when "Rename
// imported episodes" is on.
func (s *Series) followRenumbered(ctx context.Context, sr dbgen.Series, rows []episodeRow) error {
	have, err := s.DB.Q.ListEpisodes(ctx, sr.ID)
	if err != nil {
		return fmt.Errorf("list episodes: %w", err)
	}
	type place struct{ season, number int64 }
	byTMDB := map[int64]dbgen.Episode{}
	dup := map[int64]bool{}
	at := map[place]dbgen.Episode{}
	for _, e := range have {
		at[place{e.SeasonNumber, e.EpisodeNumber}] = e
		if e.TmdbID == 0 {
			continue
		}
		if _, seen := byTMDB[e.TmdbID]; seen {
			dup[e.TmdbID] = true // two rows, one id: not ours to choose
		}
		byTMDB[e.TmdbID] = e
	}
	type move struct {
		e  dbgen.Episode
		to place
	}
	var moves []move
	moving := map[int64]bool{}
	for _, r := range rows {
		id := int64(r.ep.ID)
		e, ok := byTMDB[id]
		to := place{int64(r.ep.SeasonNumber), int64(r.ep.EpisodeNumber)}
		if id == 0 || !ok || dup[id] || (e.SeasonNumber == to.season && e.EpisodeNumber == to.number) {
			continue
		}
		moves = append(moves, move{e, to})
		moving[e.ID] = true
	}
	// A move stays put when its new place is held by a row that isn't
	// moving (one TMDB no longer lists, or one whose own move stays), or
	// when two moves want one place: taken in turn, the place would hold
	// two rows. One staying can hold another's place, so this runs until
	// nothing changes.
	wanted := map[place]int{}
	for _, m := range moves {
		wanted[m.to]++
	}
	stays := map[int64]bool{}
	for changed := true; changed; {
		changed = false
		for _, m := range moves {
			if stays[m.e.ID] {
				continue
			}
			o, held := at[m.to]
			if wanted[m.to] > 1 || (held && o.ID != m.e.ID && (!moving[o.ID] || stays[o.ID])) {
				stays[m.e.ID] = true
				changed = true
				s.Log.Info("an episode TMDB renumbered stays: its new place is held", "series_id", sr.ID,
					"episode_id", m.e.ID, "season", m.to.season, "number", m.to.number)
			}
		}
	}
	var movable []move
	var moved []string
	for _, m := range moves {
		if !stays[m.e.ID] {
			movable = append(movable, m)
			moved = append(moved, fmt.Sprintf("S%02dE%02d→S%02dE%02d", m.e.SeasonNumber, m.e.EpisodeNumber, m.to.season, m.to.number))
		}
	}
	if len(movable) == 0 {
		return nil
	}
	err = s.DB.Tx(ctx, func(q *dbgen.Queries) error {
		for _, m := range movable {
			if err := q.SetEpisodeNumber(ctx, dbgen.SetEpisodeNumberParams{ID: m.e.ID, SeasonNumber: m.e.SeasonNumber, EpisodeNumber: -m.e.ID}); err != nil {
				return err
			}
		}
		now := s.Clock.Now().UnixMilli()
		for _, m := range movable {
			if err := q.SetEpisodeNumber(ctx, dbgen.SetEpisodeNumberParams{ID: m.e.ID, SeasonNumber: m.to.season, EpisodeNumber: m.to.number}); err != nil {
				return err
			}
			// Its file's name still says the old number: marked, it's
			// renamed to match after the refresh.
			if m.e.FileID != nil {
				if err := q.MarkRenumberedFile(ctx, dbgen.MarkRenumberedFileParams{MediaFileID: *m.e.FileID, Now: now}); err != nil {
					return err
				}
			}
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("move renumbered episodes: %w", err)
	}
	if len(moved) > 20 {
		moved = append(moved[:20], fmt.Sprintf("and %d more", len(moved)-20))
	}
	s.Log.Info("episodes TMDB renumbered moved with their files", "series_id", sr.ID,
		"title", sr.Title, "moved", len(movable), "moves", strings.Join(moved, ", "))
	return nil
}

// renameRenumbered hands the series to RenameRenumbered once its episodes
// are synced, so files marked as renumbered (now or at an earlier refresh,
// when the series was busy or renaming was off) take their new names.
func (s *Series) renameRenumbered(ctx context.Context, sr dbgen.Series) error {
	if s.RenameRenumbered != nil {
		s.RenameRenumbered(ctx, sr.ID)
	}
	return nil
}

// numberAbsolute fills absolute numbers for anime: TMDB's absolute episode
// group when there is one, else counted across the regular seasons.
func (s *Series) numberAbsolute(ctx context.Context, sr dbgen.Series, t *tmdb.TV, rows []episodeRow) {
	if sr.SeriesType != "anime" {
		return
	}
	if g, ok := t.AbsoluteGroup(); ok {
		if eg, err := s.TMDB.EpisodeGroup(ctx, g.ID); err == nil {
			order := map[[2]int]int{}
			n := 0
			sort.SliceStable(eg.Groups, func(i, j int) bool { return eg.Groups[i].Order < eg.Groups[j].Order })
			for _, grp := range eg.Groups {
				sort.SliceStable(grp.Episodes, func(i, j int) bool { return grp.Episodes[i].Order < grp.Episodes[j].Order })
				for _, e := range grp.Episodes {
					n++
					order[[2]int{e.SeasonNumber, e.EpisodeNumber}] = n
				}
			}
			for i := range rows {
				rows[i].absolute = order[[2]int{rows[i].ep.SeasonNumber, rows[i].ep.EpisodeNumber}]
			}
			return
		}
		s.Log.Warn("anime episode group unavailable, counting episodes instead", "series_id", sr.ID, "group", g.ID)
	}
	idx := make([]int, len(rows))
	for i := range idx {
		idx[i] = i
	}
	sort.SliceStable(idx, func(a, b int) bool {
		ea, eb := rows[idx[a]].ep, rows[idx[b]].ep
		if ea.SeasonNumber != eb.SeasonNumber {
			return ea.SeasonNumber < eb.SeasonNumber
		}
		return ea.EpisodeNumber < eb.EpisodeNumber
	})
	n := 0
	for _, i := range idx {
		if rows[i].ep.SeasonNumber == 0 {
			continue
		}
		n++
		rows[i].absolute = n
	}
}
