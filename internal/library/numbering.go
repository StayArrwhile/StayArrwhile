package library

// How a season's episodes are numbered: absolute numbers for anime, and
// rows TMDB renumbered followed by their ids (item 150, #89).

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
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
// ids. Moved rows are parked first, so they never collide on the way.
//
// A row TMDB no longer lists (or one with no TMDB id) gives its place to
// an episode TMDB moved there when it holds nothing, no file and no
// download: TMDB has no such episode, so the row goes (its History lines
// stay). That is what lets a renumbering TMDB takes back, or an episode
// TMDB deletes, be followed: the split's "Part Two", or the deleted
// episode, held the place the others had to move to, the moves stayed,
// and the rows were then saved over by number, each file one episode off.
// When such a row has a file or a download, or TMDB puts two episodes at
// one place, the move can't happen: it is held (renumber_held, on the
// System screen), and neither its row nor the row at its place is saved
// over this time, so each file keeps serving the episode it is. The rows
// to save are returned.
//
// A moved episode's file is marked as renumbered with the numbers its name
// says, and so is an anime file whose absolute number changed: the refresh
// then renames it to match (RenameRenumbered), when "Rename imported
// episodes" is on.
func (s *Series) followRenumbered(ctx context.Context, sr dbgen.Series, rows []episodeRow) ([]episodeRow, error) {
	have, err := s.DB.Q.ListEpisodes(ctx, sr.ID)
	if err != nil {
		return nil, fmt.Errorf("list episodes: %w", err)
	}
	type place struct{ season, number int64 }
	listed := map[int64]bool{}
	listedAt := map[place]int64{}
	for _, r := range rows {
		if r.ep.ID != 0 {
			listed[int64(r.ep.ID)] = true
			listedAt[place{int64(r.ep.SeasonNumber), int64(r.ep.EpisodeNumber)}] = int64(r.ep.ID)
		}
	}
	byTMDB := map[int64]dbgen.Episode{}
	dup := map[int64]bool{}
	at := map[place]dbgen.Episode{}
	byFile := map[int64][]dbgen.Episode{}
	for _, e := range have {
		at[place{e.SeasonNumber, e.EpisodeNumber}] = e
		if e.FileID != nil {
			byFile[*e.FileID] = append(byFile[*e.FileID], e)
		}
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
	absolute := map[int64]int64{} // row → its file, for an absolute number that changed
	for _, r := range rows {
		id := int64(r.ep.ID)
		e, ok := byTMDB[id]
		if id == 0 || !ok || dup[id] {
			continue
		}
		// An anime file named by its absolute number: a split in an earlier
		// season moves every later absolute number, the episode staying put.
		if e.FileID != nil && e.AbsoluteNumber > 0 && r.absolute > 0 && e.AbsoluteNumber != int64(r.absolute) {
			absolute[e.ID] = *e.FileID
		}
		to := place{int64(r.ep.SeasonNumber), int64(r.ep.EpisodeNumber)}
		if e.SeasonNumber == to.season && e.EpisodeNumber == to.number {
			continue
		}
		moves = append(moves, move{e, to})
		moving[e.ID] = true
	}
	// A move is held when its new place is wanted by two moves, taken by an
	// episode TMDB lists, by a row TMDB no longer lists that holds a file or
	// a download, or by a move held itself. One held can hold another's
	// place, so this runs until nothing changes.
	wanted := map[place]int{}
	queued := map[int64]bool{}
	for _, m := range moves {
		wanted[m.to]++
		if o, ok := at[m.to]; ok && !moving[o.ID] && o.FileID == nil && (o.TmdbID == 0 || !listed[o.TmdbID]) {
			n, err := s.DB.Q.EpisodeQueued(ctx, dbgen.EpisodeQueuedParams{EpisodeID: o.ID, SeriesID: sr.ID})
			if err != nil {
				return nil, fmt.Errorf("is an episode downloading: %w", err)
			}
			queued[o.ID] = n > 0
		}
	}
	held := map[int64]string{}
	for changed := true; changed; {
		changed = false
		for _, m := range moves {
			if _, ok := held[m.e.ID]; ok {
				continue
			}
			o, taken := at[m.to]
			why := ""
			switch {
			case wanted[m.to] > 1:
				why = fmt.Sprintf("TMDB puts two episodes at %s. TMDB may be part-way through an edit: nothing to do, each refresh looks again", label(m.to.season, m.to.number))
			case !taken || o.ID == m.e.ID:
			case moving[o.ID]:
				why = held[o.ID] // "" while it moves on
			case o.TmdbID != 0 && listed[o.TmdbID]:
				why = fmt.Sprintf("TMDB lists another episode at %s too. TMDB may be part-way through an edit: nothing to do, each refresh looks again", label(m.to.season, m.to.number))
			case o.FileID != nil:
				why = fmt.Sprintf("%s (%s), which TMDB no longer lists, still has a file there. If you don't want that file, delete it from the episode, then refresh the series; "+
					"if you do, the season keeps its old numbers", label(o.SeasonNumber, o.EpisodeNumber), o.Title)
			case queued[o.ID]:
				why = fmt.Sprintf("%s (%s), which TMDB no longer lists, is being downloaded or waits in Needs you. If you don't want it, remove it in Activity, "+
					"then refresh the series", label(o.SeasonNumber, o.EpisodeNumber), o.Title)
			}
			if why != "" {
				held[m.e.ID] = why
				changed = true
			}
		}
	}
	var movable []move
	var gone []dbgen.Episode
	var moved []string
	skip := map[int64]bool{}       // TMDB ids not saved this time
	renumbered := map[int64]bool{} // files whose names say other numbers now
	for _, m := range moves {
		if _, ok := held[m.e.ID]; ok {
			skip[m.e.TmdbID] = true
			if id, ok := listedAt[place{m.e.SeasonNumber, m.e.EpisodeNumber}]; ok {
				skip[id] = true
			}
			continue
		}
		movable = append(movable, m)
		moved = append(moved, fmt.Sprintf("S%02dE%02d→S%02dE%02d", m.e.SeasonNumber, m.e.EpisodeNumber, m.to.season, m.to.number))
		if o, ok := at[m.to]; ok && o.ID != m.e.ID && !moving[o.ID] {
			gone = append(gone, o) // a row TMDB no longer lists, holding nothing
		}
		if m.e.FileID != nil {
			renumbered[*m.e.FileID] = true
		}
	}
	for row, file := range absolute {
		if _, ok := held[row]; !ok {
			renumbered[file] = true
		}
	}
	var out []episodeRow
	for _, r := range rows {
		if !skip[int64(r.ep.ID)] {
			out = append(out, r)
		}
	}
	if len(movable) == 0 && len(renumbered) == 0 && len(held) == 0 {
		n, err := s.DB.Q.CountRenumberHeld(ctx, sr.ID)
		if err != nil || n == 0 {
			return out, err
		}
	}
	now := s.Clock.Now().UnixMilli()
	err = s.DB.Tx(ctx, func(q *dbgen.Queries) error {
		if err := q.ClearRenumberHeld(ctx, sr.ID); err != nil {
			return err
		}
		for _, m := range moves {
			if why, ok := held[m.e.ID]; ok {
				problem := fmt.Sprintf("TMDB moved %s (%s) to %s, but %s.", label(m.e.SeasonNumber, m.e.EpisodeNumber), m.e.Title,
					label(m.to.season, m.to.number), why)
				if err := q.HoldRenumbered(ctx, dbgen.HoldRenumberedParams{EpisodeID: m.e.ID, SeriesID: sr.ID, Problem: problem, At: now}); err != nil {
					return err
				}
			}
		}
		for _, o := range gone {
			// Only while it still holds nothing: an import may have given
			// it a file since the rows were read.
			n, err := q.DeleteEpisodeWithoutFile(ctx, o.ID)
			if err != nil {
				return err
			}
			if n == 0 {
				return fmt.Errorf("%s (%s), which TMDB no longer lists, got a file during the refresh; the next refresh looks again",
					label(o.SeasonNumber, o.EpisodeNumber), o.Title)
			}
		}
		for _, m := range movable {
			if err := q.SetEpisodeNumber(ctx, dbgen.SetEpisodeNumberParams{ID: m.e.ID, SeasonNumber: m.e.SeasonNumber, EpisodeNumber: -m.e.ID}); err != nil {
				return err
			}
		}
		for _, m := range movable {
			if err := q.SetEpisodeNumber(ctx, dbgen.SetEpisodeNumberParams{ID: m.e.ID, SeasonNumber: m.to.season, EpisodeNumber: m.to.number}); err != nil {
				return err
			}
		}
		// Each file whose name still says its old numbers: marked, it's
		// renamed to match after the refresh, once the change has held.
		for _, id := range sortedKeys(renumbered) {
			if err := q.MarkRenumberedFile(ctx, dbgen.MarkRenumberedFileParams{MediaFileID: id, Now: now, NamedJson: NumbersJSON(byFile[id])}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("move renumbered episodes: %w", err)
	}
	for _, m := range moves {
		if why, ok := held[m.e.ID]; ok {
			s.Log.Info("an episode TMDB renumbered is held where it is", "series_id", sr.ID, "episode_id", m.e.ID,
				"season", m.to.season, "number", m.to.number, "why", why)
		}
	}
	if len(movable) > 0 {
		if len(moved) > 20 {
			moved = append(moved[:20], fmt.Sprintf("and %d more", len(moved)-20))
		}
		s.Log.Info("episodes TMDB renumbered moved with their files", "series_id", sr.ID,
			"title", sr.Title, "moved", len(movable), "moves", strings.Join(moved, ", "), "rows_gone", len(gone))
	}
	return out, nil
}

func label(season, number int64) string { return fmt.Sprintf("S%02dE%02d", season, number) }

func sortedKeys(m map[int64]bool) []int64 {
	out := make([]int64, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

// Numbered is an episode's place as a file's name says it: its season,
// number and absolute number.
type Numbered struct {
	Season   int64 `json:"s"`
	Episode  int64 `json:"e"`
	Absolute int64 `json:"a,omitempty"`
}

// NumbersOf is the places of a file's episodes, in their order.
func NumbersOf(eps []dbgen.Episode) []Numbered {
	out := make([]Numbered, 0, len(eps))
	for _, e := range eps {
		out = append(out, Numbered{Season: e.SeasonNumber, Episode: e.EpisodeNumber, Absolute: e.AbsoluteNumber})
	}
	return out
}

// NumbersJSON is NumbersOf as a renumbered file's mark keeps it.
func NumbersJSON(eps []dbgen.Episode) string {
	b, _ := json.Marshal(NumbersOf(eps))
	return string(b)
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
