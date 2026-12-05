package importer

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/decision"
	"github.com/stayarrwhile/stayarrwhile/internal/events"
	"github.com/stayarrwhile/stayarrwhile/internal/library"
	"github.com/stayarrwhile/stayarrwhile/internal/naming"
	"github.com/stayarrwhile/stayarrwhile/internal/parser"
	"github.com/stayarrwhile/stayarrwhile/internal/quality"
	"github.com/stayarrwhile/stayarrwhile/internal/settings"
)

// EventRenamed: library files were renamed in place (episodes TMDB
// renumbered). Media servers rescan their folders.
const EventRenamed = "files.renamed"

// TMDB renumbers a season now and then: a pilot split in two moves every
// later episode up one. A refresh moves each episode with its file, but
// the file's name still said the old number ("Undertow - S01E02 - The Lamp
// Room.mkv" serving S01E03), and Plex and Jellyfin read the number from
// the name. The refresh marks such files (library.followRenumbered), and
// RenameRenumbered gives each the name an import would give it now.

// renumberedRename is one marked file and where it goes.
type renumberedRename struct {
	mf       dbgen.MediaFile
	eps      []dbgen.Episode
	from, to string // OS paths
}

// RenameRenumbered renames a series' episode files marked as renumbered,
// with their subtitles and other sidecars, when "Rename imported episodes"
// is on (off, they keep their names, and their marks, for a later refresh
// once it's on). It works in the series' turn and leaves the series for its
// next refresh if an import or a move has it. Nothing is overwritten: a
// file whose new name is taken (by a file that isn't renamed first, or
// one on record) keeps its name and its mark. A file is renamed, then its
// records changed at once; if the records can't be, the file goes back.
func (im *Importer) RenameRenumbered(ctx context.Context, seriesID int64) (int, error) {
	im.defaults()
	marked, err := im.DB.Q.ListRenumberedFiles(ctx, seriesID)
	if err != nil || len(marked) == 0 {
		return 0, err
	}
	mm, err := im.Settings.MediaManagement(ctx)
	if err != nil {
		return 0, err
	}
	if !mm.RenameEpisodes {
		im.Log.Info("episode files TMDB renumbered keep their names: Rename imported episodes is off", "series_id", seriesID, "files", len(marked))
		return 0, nil
	}
	unlock, ok := im.items().TryLock("series", seriesID)
	if !ok {
		im.Log.Info("episode files TMDB renumbered wait for the next refresh: the series' files are being imported or moved", "series_id", seriesID)
		return 0, nil
	}
	defer unlock()
	sr, err := im.DB.Q.GetSeries(ctx, seriesID)
	if err != nil {
		return 0, fmt.Errorf("read series %d: %w", seriesID, err)
	}
	plans, err := im.planRenumbered(ctx, sr, mm, marked)
	if err != nil {
		return 0, err
	}
	renamed := 0
	var paths, labels []string
	for _, p := range orderRenames(plans) {
		if err := im.renameRenumbered(ctx, sr, p); err != nil {
			im.Log.Warn("an episode file TMDB renumbered keeps its name for now", "series_id", sr.ID, "file", filepath.Base(p.from), "err", err)
			continue
		}
		renamed++
		paths = append(paths, filepath.ToSlash(p.to))
		labels = append(labels, episodesLabel(p.eps))
	}
	if renamed > 0 {
		im.Log.Info("episode files TMDB renumbered renamed to match", "series_id", sr.ID, "title", sr.Title, "files", renamed,
			"episodes", strings.Join(labels, ", "))
		im.Bus.Publish(EventRenamed, events.Everyone, map[string]any{"itemKind": "series", "itemId": sr.ID, "title": sr.Title, "paths": paths})
		im.Bus.Publish(library.EventItemUpdated, events.Everyone, library.ItemEvent{Kind: "series", ID: sr.ID, Title: sr.Title})
	}
	return renamed, nil
}

// planRenumbered works out each marked file's new name. A mark that needs
// nothing more (the file holds no episode, or already has its name) goes;
// so does one for a multi-episode file whose episodes are no longer in a
// row, which no name can describe.
func (im *Importer) planRenumbered(ctx context.Context, sr dbgen.Series, mm settings.MediaManagement, marked []int64) ([]*renumberedRename, error) {
	eps, err := im.DB.Q.ListEpisodes(ctx, sr.ID)
	if err != nil {
		return nil, fmt.Errorf("list episodes: %w", err)
	}
	held := map[int64][]dbgen.Episode{}
	for _, e := range eps {
		if e.FileID != nil {
			held[*e.FileID] = append(held[*e.FileID], e)
		}
	}
	dctx, err := im.Profiles.SeriesContext(ctx, sr.ProfileID, sr.ID, "auto")
	if err != nil {
		return nil, err
	}
	folder := filepath.FromSlash(sr.Path)
	var plans []*renumberedRename
	for _, id := range marked {
		mf, err := im.DB.Q.GetMediaFile(ctx, id)
		if err != nil {
			return nil, fmt.Errorf("read file %d: %w", id, err)
		}
		from := filepath.FromSlash(mf.Path)
		rel, err := filepath.Rel(folder, from)
		switch {
		case len(held[id]) == 0, !inARow(held[id]):
			im.clearRenumbered(ctx, id)
			continue
		case err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)):
			im.clearRenumbered(ctx, id) // not in the series' folder: not ours to rename
			continue
		}
		to := filepath.Join(folder, filepath.FromSlash(episodeFileName(sr, held[id], mf, mm, dctx)))
		if strings.EqualFold(to, from) { // already its name (a change of case alone is no rename)
			im.clearRenumbered(ctx, id)
			continue
		}
		plans = append(plans, &renumberedRename{mf: mf, eps: held[id], from: from, to: to})
	}
	return plans, nil
}

// episodeFileName is the name (under the series' folder) an import would
// give a library file for these episodes now: its quality, revision,
// release group and custom formats, read from what was recorded.
func episodeFileName(sr dbgen.Series, eps []dbgen.Episode, mf dbgen.MediaFile, mm settings.MediaManagement, dctx *decision.Context) string {
	title := strings.TrimSpace(mf.SceneName)
	if title == "" {
		title = strings.TrimSuffix(filepath.Base(filepath.FromSlash(mf.Path)), filepath.Ext(mf.Path))
	}
	parsed := parser.ParseEpisode(title)
	if mf.ReleaseGroup != "" {
		parsed.ReleaseGroup = mf.ReleaseGroup
	}
	q, ok := quality.ByID(int(mf.QualityID))
	if !ok {
		q = parsed.Quality.Quality
	}
	var langs []string
	_ = json.Unmarshal([]byte(mf.LanguagesJson), &langs)
	matches, _ := decision.ScoreFormats(dctx.Formats, dctx.Profile, decision.FormatInput{Title: title, Parsed: parsed, Quality: q,
		Languages: decision.ResolveLanguages(langs, sr.OriginalLanguage), OriginalLanguage: sr.OriginalLanguage, Size: mf.Size})
	var cfNames []string
	for _, m := range matches {
		for _, f := range dctx.Formats {
			if f.ID == m.ID && f.IncludeWhenRenaming {
				cfNames = append(cfNames, f.Name)
			}
		}
	}
	rev := quality.Revision{Version: int(mf.RevisionVersion), Real: int(mf.RevisionReal), IsRepack: mf.IsRepack != 0}
	opts := naming.PathOptions{Colon: mm.ColonReplacement, Dots: mm.EpisodeDots}
	return naming.EpisodePath(SeriesPattern(mm, sr.SeriesType), EpisodeNaming(sr, eps, q, rev, parsed, cfNames),
		mm.MultiEpisodeStyle, sr.SeasonFolder != 0, opts) + strings.ToLower(filepath.Ext(mf.Path))
}

// inARow: one season, numbers one after another (a multi-episode file).
func inARow(eps []dbgen.Episode) bool {
	for i := 1; i < len(eps); i++ {
		if eps[i].SeasonNumber != eps[0].SeasonNumber || eps[i].EpisodeNumber != eps[i-1].EpisodeNumber+1 {
			return false
		}
	}
	return true
}

func episodesLabel(eps []dbgen.Episode) string {
	return decision.EpisodeLabel(int(eps[0].SeasonNumber), nil, episodeNums(eps), false)
}

// orderRenames puts each rename after the one that frees its new name (a
// pilot split in two: E03's file takes E04's old name once E04's file has
// moved on to E05's). A rename in a loop of them (two files swapping
// names) has nowhere to go without a third name, and is left out.
func orderRenames(plans []*renumberedRename) []*renumberedRename {
	key := func(p string) string { return strings.ToLower(filepath.Clean(p)) }
	at := map[string]*renumberedRename{}
	for _, p := range plans {
		at[key(p.from)] = p
	}
	var out []*renumberedRename
	state := map[*renumberedRename]int{} // 1 visiting, 2 placed, 3 left out
	var visit func(p *renumberedRename) bool
	visit = func(p *renumberedRename) bool {
		switch state[p] {
		case 1, 3:
			return false
		case 2:
			return true
		}
		state[p] = 1
		if q, ok := at[key(p.to)]; ok && q != p && !visit(q) {
			state[p] = 3
			return false
		}
		state[p] = 2
		out = append(out, p)
		return true
	}
	for _, p := range plans {
		visit(p)
	}
	return out
}

// renameRenumbered renames one file and its sidecars, then its records.
func (im *Importer) renameRenumbered(ctx context.Context, sr dbgen.Series, p *renumberedRename) error {
	if _, err := os.Lstat(p.from); err != nil {
		return fmt.Errorf("the file isn't there: %w", err)
	}
	if _, err := os.Lstat(p.to); err == nil {
		return fmt.Errorf("its new name, %s, is taken", filepath.Base(p.to))
	}
	if other, err := im.DB.Q.GetMediaFileByPath(ctx, filepath.ToSlash(p.to)); err == nil && other.ID != p.mf.ID {
		return fmt.Errorf("its new name, %s, is another file's on record", filepath.Base(p.to))
	}
	mm, _ := im.Settings.MediaManagement(ctx)
	if err := os.MkdirAll(filepath.Dir(p.to), im.folderMode(mm)); err != nil {
		return err
	}
	if err := im.Rename(p.from, p.to); err != nil {
		return err
	}
	cars := im.renameSidecars(p.from, p.to)
	err := im.DB.Tx(ctx, func(q *dbgen.Queries) error {
		if err := q.UpdateMediaFilePath(ctx, dbgen.UpdateMediaFilePathParams{ID: p.mf.ID, Path: filepath.ToSlash(p.to)}); err != nil {
			return err
		}
		now := im.Clock.Now().UnixMilli()
		for from, to := range cars {
			if err := q.RenameSubtitleFile(ctx, dbgen.RenameSubtitleFileParams{MediaFileID: p.mf.ID, OldPath: filepath.ToSlash(from),
				NewPath: filepath.ToSlash(to), Now: now}); err != nil {
				return err
			}
		}
		for _, e := range p.eps {
			data, _ := json.Marshal(map[string]any{"from": filepath.ToSlash(p.from), "path": filepath.ToSlash(p.to), "sidecars": len(cars),
				"label": decision.EpisodeLabel(int(e.SeasonNumber), nil, []int{int(e.EpisodeNumber)}, false), "why": "renumbered"})
			if _, err := q.AddHistory(ctx, dbgen.AddHistoryParams{At: now, ItemKind: "episode", ItemID: e.ID, SeriesID: sr.ID, Event: "renamed",
				SourceTitle: p.mf.SceneName, QualityID: p.mf.QualityID, DataJson: string(data)}); err != nil {
				return err
			}
		}
		return q.ClearRenumberedFile(ctx, p.mf.ID)
	})
	if err != nil {
		// The records still name the old file: put it back.
		for from, to := range cars {
			_ = im.Rename(to, from)
		}
		if berr := im.Rename(p.to, p.from); berr != nil {
			im.Log.Error("a renamed episode file couldn't be recorded or put back", "file", p.to, "was", p.from, "err", err, "back_err", berr)
		}
		return fmt.Errorf("record the new name: %w", err)
	}
	return nil
}

// renameSidecars renames the files named after a video (subtitles, an
// .nfo: "<name>.en.srt") to go with its new name, and returns them, old to
// new. One whose new name is taken keeps its own.
func (im *Importer) renameSidecars(from, to string) map[string]string {
	dir := filepath.Dir(from)
	stem := strings.TrimSuffix(filepath.Base(from), filepath.Ext(from)) + "."
	newStem := strings.TrimSuffix(to, filepath.Ext(to)) + "."
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	out := map[string]string{}
	for _, de := range entries {
		name := de.Name()
		if de.IsDir() || !strings.HasPrefix(name, stem) || parser.IsVideoExtension(filepath.Ext(name)) {
			continue
		}
		src, dst := filepath.Join(dir, name), newStem+strings.TrimPrefix(name, stem)
		if _, err := os.Lstat(dst); err == nil {
			im.Log.Warn("a sidecar keeps its name: its new one is taken", "file", src, "new", filepath.Base(dst))
			continue
		}
		if err := im.Rename(src, dst); err != nil {
			im.Log.Warn("a sidecar keeps its name", "file", src, "err", err)
			continue
		}
		out[src] = dst
	}
	return out
}

func (im *Importer) clearRenumbered(ctx context.Context, id int64) {
	if err := im.DB.Q.ClearRenumberedFile(ctx, id); err != nil {
		im.Log.Warn("clear a renumbered file's mark", "media_file_id", id, "err", err)
	}
}
