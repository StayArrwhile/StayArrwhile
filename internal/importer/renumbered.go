package importer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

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
// renumbered). Media servers rescan their folders: "paths" names each
// file's old path and its new one.
const EventRenamed = "files.renamed"

// RenumberSettle is how long a renumbering must hold before its files are
// renamed. TMDB's contributors undo a mistake now and then, and a file
// renamed one way and then back is churn for Plex and Jellyfin: a change
// TMDB takes back within it renames nothing. The refresh after it (the
// nightly one) renames them.
const RenumberSettle = 12 * time.Hour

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
	problem  string // the last try's, as recorded
}

// RenameRenumbered renames a series' episode files marked as renumbered,
// with their subtitles and everything else named after them, when "Rename
// imported episodes" is on and the change has held for RenumberSettle (off,
// they keep their names, and their marks, for a later refresh once it's
// on). It works in the series' turn and leaves the series for its next
// refresh if an import or a move has it. Nothing is overwritten: every step
// is a rename that refuses a taken name, a file whose new name is taken (by
// anything that isn't renamed first, or a file on record) keeps its name
// and its mark, and so does one whose subtitles or artwork can't all
// follow it, so nothing named after one video is left beside another. A
// file is renamed, then its records changed at once; if they can't be, it
// goes back. Files that swap names go through a temporary name. A rename a
// stop interrupted is finished at the next refresh, and a mark TMDB's
// numbering has come back to goes, even with renaming off. Why a file
// keeps its name is recorded, for the System screen.
func (im *Importer) RenameRenumbered(ctx context.Context, seriesID int64) (int, error) {
	im.defaults()
	marks, err := im.DB.Q.ListRenumberedFiles(ctx, seriesID)
	if err != nil || len(marks) == 0 {
		return 0, err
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
	mm, err := im.Settings.MediaManagement(ctx)
	if err != nil {
		return 0, err
	}
	plans, err := im.planRenumbered(ctx, sr, mm, marks)
	if err != nil {
		return 0, err
	}
	if len(plans) == 0 {
		return 0, nil
	}
	if !mm.RenameEpisodes {
		// A file a loop left under a temporary name still takes its name:
		// that name is ours, not one the owner chose to keep.
		var aside []*renumberedRename
		for _, p := range plans {
			if renumberTempName(p.from) {
				aside = append(aside, p)
				continue
			}
			if p.problem != "" { // the owner's choice now, not a problem
				if err := im.DB.Q.SetRenumberedProblem(ctx, dbgen.SetRenumberedProblemParams{MediaFileID: p.mf.ID}); err != nil {
					return 0, fmt.Errorf("clear why a renumbered file keeps its name: %w", err)
				}
			}
		}
		im.Log.Info("episode files TMDB renumbered keep their names: Rename imported episodes is off", "series_id", seriesID, "files", len(plans)-len(aside))
		if plans = aside; len(plans) == 0 {
			return 0, nil
		}
	}
	chains, clashes := orderRenames(plans)
	for _, p := range clashes {
		im.renumberProblem(ctx, p, clashProblem(p, clashes))
	}
	var paths, labels []string
	for _, c := range chains {
		for _, p := range im.runRenames(ctx, sr, mm, c) {
			paths = append(paths, filepath.ToSlash(p.from), filepath.ToSlash(p.to))
			labels = append(labels, episodesLabel(p.eps))
		}
	}
	if len(labels) > 0 {
		im.Log.Info("episode files TMDB renumbered renamed to match", "series_id", sr.ID, "title", sr.Title, "files", len(labels),
			"episodes", strings.Join(labels, ", "))
		im.Bus.Publish(EventRenamed, events.Everyone, map[string]any{"itemKind": "series", "itemId": sr.ID, "title": sr.Title, "paths": paths})
		im.Bus.Publish(library.EventItemUpdated, events.Everyone, library.ItemEvent{Kind: "series", ID: sr.ID, Title: sr.Title})
	}
	return len(labels), nil
}

// planRenumbered works out each marked file's new name. It first finishes
// a rename a stop interrupted. A mark that needs nothing more goes: the
// file holds no episode, is outside the series' folder, already has its
// name, its episodes are back at the numbers its name says (TMDB took the
// change back), the numbers that changed aren't in its name, or it holds
// episodes no longer in a row, which no name can describe. A mark newer
// than RenumberSettle waits.
func (im *Importer) planRenumbered(ctx context.Context, sr dbgen.Series, mm settings.MediaManagement, marks []dbgen.RenumberedFile) ([]*renumberedRename, error) {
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
	settled := im.Clock.Now().Add(-RenumberSettle).UnixMilli()
	var plans []*renumberedRename
	for _, m := range marks {
		id := m.MediaFileID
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
		p := &renumberedRename{mf: mf, eps: held[id], from: from, problem: m.Problem}
		p.to = filepath.Join(folder, filepath.FromSlash(episodeFileName(sr, p.eps, mf, mm, dctx)))
		if m.RenamingTo != "" || !exists(from) {
			if !im.resumeRenumbered(ctx, sr, p, m) {
				continue
			}
		}
		if strings.EqualFold(p.to, p.from) { // already its name (a change of case alone is no rename)
			im.clearRenumbered(ctx, id)
			continue
		}
		if renumberTempName(p.from) {
			// A loop left it under a temporary name: its mark stays until it
			// has a real name again, whatever TMDB did since, and it goes
			// now, without waiting for the change to hold.
			plans = append(plans, p)
			continue
		}
		var named []library.Numbered
		_ = json.Unmarshal([]byte(m.NamedJson), &named)
		if slices.Equal(named, library.NumbersOf(p.eps)) {
			im.Log.Info("an episode file TMDB renumbered is back at the numbers its name says", "series_id", sr.ID, "file", filepath.Base(p.from))
			im.clearRenumbered(ctx, id)
			continue
		}
		if len(named) == len(p.eps) {
			was := filepath.Join(folder, filepath.FromSlash(episodeFileName(sr, numberedAs(p.eps, named), mf, mm, dctx)))
			if strings.EqualFold(was, p.to) { // the numbers that changed aren't in its name
				im.clearRenumbered(ctx, id)
				continue
			}
		}
		if m.MarkedAt > settled {
			continue // not held long enough yet
		}
		plans = append(plans, p)
	}
	return plans, nil
}

// resumeRenumbered finishes a rename a stop (a crash, a power cut) or a
// failed put-back interrupted: the record names the file's old path, and
// the file is gone from it. When it is at the name it was going to (or
// the one its numbers give it now), the same size and on no other record,
// it's adopted there: what was named after its old name follows where it
// can, and its records name it where it is. It reports whether the file
// can be planned on from where its record now says it is.
func (im *Importer) resumeRenumbered(ctx context.Context, sr dbgen.Series, p *renumberedRename, m dbgen.RenumberedFile) bool {
	if exists(p.from) { // it never moved, or went back
		if m.RenamingTo != "" {
			if err := im.DB.Q.SetRenumberedRenaming(ctx, dbgen.SetRenumberedRenamingParams{MediaFileID: p.mf.ID}); err != nil {
				im.Log.Warn("clear a renumbered file's rename", "media_file_id", p.mf.ID, "err", err)
			}
		}
		return true
	}
	var at string
	for i, c := range []string{m.RenamingTo, filepath.ToSlash(p.to)} {
		if c == "" {
			continue
		}
		c = filepath.FromSlash(c)
		st, err := os.Lstat(c)
		// Where it was recorded as going is trusted whatever its size (the
		// size on record can be older than the file); a name worked out now
		// must be the same size as the record too.
		if err != nil || !st.Mode().IsRegular() || (i > 0 && st.Size() != p.mf.Size) {
			continue
		}
		if other, err := im.DB.Q.GetMediaFileByPath(ctx, filepath.ToSlash(c)); err == nil && other.ID != p.mf.ID {
			continue
		}
		// Nor another file on record under another case of the name.
		if other, err := im.DB.Q.FindSeriesFileFolded(ctx, dbgen.FindSeriesFileFoldedParams{SeriesID: sr.ID, Path: filepath.ToSlash(c)}); err == nil && other.ID != p.mf.ID {
			continue
		}
		at = c
		break
	}
	if at == "" {
		return true // gone: the disk scan says so; nothing to rename meanwhile
	}
	cars := im.followOldName(p.from, at)
	if subs, err := im.DB.Q.ListSubtitleFiles(ctx, p.mf.ID); err == nil {
		for _, s := range subs {
			old := filepath.FromSlash(s.Path)
			if _, done := cars[old]; done || exists(old) || !strings.EqualFold(filepath.Dir(old), filepath.Dir(p.from)) {
				continue
			}
			if suffix, ok := namedAfterSuffix(filepath.Base(old), stemOf(p.from)); ok {
				if nu := filepath.Join(filepath.Dir(at), stemOf(at)+suffix); exists(nu) {
					cars[old] = nu
				}
			}
		}
	}
	final := strings.EqualFold(at, p.to)
	if err := im.recordRenamed(ctx, sr, p, at, cars, final); err != nil {
		im.Log.Warn("a renamed episode file a stop left couldn't be recorded", "series_id", sr.ID, "file", filepath.Base(at), "err", err)
		return false
	}
	im.Log.Info("a rename a stop interrupted is finished", "series_id", sr.ID, "file", filepath.Base(at), "was", filepath.Base(p.from))
	if final {
		return false // renamed, recorded, its mark gone
	}
	p.from = at
	p.mf.Path = filepath.ToSlash(at)
	return true
}

// numberedAs is eps at the numbers a file's name says.
func numberedAs(eps []dbgen.Episode, named []library.Numbered) []dbgen.Episode {
	out := slices.Clone(eps)
	for i := range out {
		out[i].SeasonNumber, out[i].EpisodeNumber, out[i].AbsoluteNumber = named[i].Season, named[i].Episode, named[i].Absolute
	}
	return out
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

// clashProblem says why p and the others wanting its new name keep their
// names: two library videos, both on record, neither to be deleted.
func clashProblem(p *renumberedRename, clashes []*renumberedRename) error {
	var others []string
	for _, q := range clashes {
		if q != p && nameKey(q.to) == nameKey(p.to) {
			others = append(others, fmt.Sprintf("%s's file, %s,", episodesLabel(q.eps), filepath.Base(q.from)))
		}
	}
	return fmt.Errorf("%s would take the same name, %s (whatever the extension), and two files can't share one. "+
		"Look at the series' files (one may be a duplicate, or hold other episodes than TMDB says), then refresh the series",
		strings.Join(others, " and "), stemOf(p.to))
}

// nameKey is a file's name as renames go by: its folder and its name
// without its extension, ignoring case.
func nameKey(p string) string {
	return strings.ToLower(filepath.Join(filepath.Dir(filepath.Clean(p)), stemOf(p)))
}

// renameStep is one rename: a file from one name to another, the last of
// its own (final) or a temporary one on the way round a loop.
type renameStep struct {
	p        *renumberedRename
	src, dst string
	final    bool
}

// orderRenames puts the renames in chains whose steps never land one file
// on another. A chain starts with a file whose new name no other renamed
// file has now, and goes back along the files waiting for the name each
// frees (a pilot split in two: E04's file moves on to E05's name, then
// E03's takes E04's). Files whose new names go round in a loop (two
// episodes swapped, or one moved earlier and the rest up one) start with
// one stepping aside under a temporary name; the others follow round, and
// it takes its new name last. Two files wanting one name are left out
// (clashes). A name here is a name without its extension, in its folder,
// as a file takes a name only when nothing is named after it there:
// "S01E03.mkv" is in the way of "S01E03.mp4" (and of its subtitles), so
// the .mp4 comes after the .mkv has moved on.
func orderRenames(plans []*renumberedRename) (chains [][]renameStep, clashes []*renumberedRename) {
	key := nameKey
	byTo := map[string]int{}
	for _, p := range plans {
		byTo[key(p.to)]++
	}
	byFrom := map[string]*renumberedRename{}
	wantedBy := map[string]*renumberedRename{}
	var ok []*renumberedRename
	for _, p := range plans {
		if byTo[key(p.to)] > 1 {
			clashes = append(clashes, p)
			continue
		}
		ok = append(ok, p)
		byFrom[key(p.from)] = p
		wantedBy[key(p.to)] = p
	}
	pred := func(p *renumberedRename) *renumberedRename { return wantedBy[key(p.from)] }
	seen := map[*renumberedRename]bool{}
	for _, p := range ok {
		if byFrom[key(p.to)] != nil {
			continue // its new name is another's old one: it comes later
		}
		var chain []renameStep
		for q := p; q != nil && !seen[q]; q = pred(q) {
			seen[q] = true
			chain = append(chain, renameStep{p: q, src: q.from, dst: q.to, final: true})
		}
		chains = append(chains, chain)
	}
	for _, p := range ok {
		if seen[p] {
			continue
		}
		seen[p] = true
		tmp := renumberTemp(p)
		chain := []renameStep{{p: p, src: p.from, dst: tmp}}
		for q := pred(p); q != nil && !seen[q]; q = pred(q) {
			seen[q] = true
			chain = append(chain, renameStep{p: q, src: q.from, dst: q.to, final: true})
		}
		chains = append(chains, append(chain, renameStep{p: p, src: tmp, dst: p.to, final: true}))
	}
	return chains, clashes
}

// runRenames takes a chain's steps in order, and returns the files that
// took their new names. A step that can't be taken stops the chain: the
// files after it wait for the name it would have freed. A loop's file
// that stepped aside goes back to its old name if that is still free, or
// else waits under the temporary one, on record there, for the next try.
func (im *Importer) runRenames(ctx context.Context, sr dbgen.Series, mm settings.MediaManagement, chain []renameStep) []*renumberedRename {
	var done []*renumberedRename
	for i, st := range chain {
		err := im.takeStep(ctx, sr, mm, st)
		if err == nil {
			if st.final {
				done = append(done, st.p)
			}
			continue
		}
		im.renumberProblem(ctx, st.p, err)
		for _, rest := range chain[i+1:] {
			if rest.final && rest.p != st.p {
				im.renumberProblem(ctx, rest.p, fmt.Errorf("%s%s's file, which keeps its name for now (each file's new name is the next one's old name)",
					renumberWaits, episodesLabel(st.p.eps)))
			}
		}
		if first := chain[0]; !first.final && i > 0 {
			back := renameStep{p: first.p, src: first.dst, dst: first.src}
			if err := im.takeStep(ctx, sr, mm, back); err != nil {
				// Its old name went to the file that moved round into it.
				im.Log.Info("a renumbered file waits under a temporary name", "file", filepath.Base(first.dst), "why", err)
				im.renumberProblem(ctx, first.p, fmt.Errorf("%s%s's file under a temporary name, %s, as the files it swaps names with "+
					"couldn't all move round; it takes its new name at the next refresh that can", renumberWaits, episodesLabel(st.p.eps), filepath.Base(first.dst)))
			}
		}
		break
	}
	return done
}

// renumberTemp is the temporary name a file steps aside to on a loop:
// beside it, named so nothing else is named after it.
func renumberTemp(p *renumberedRename) string {
	name := fmt.Sprintf("%s%d-%s", renumberTempMark, p.mf.ID, filepath.Base(p.from))
	if len(name) > 200 {
		name = fmt.Sprintf("%s%d%s", renumberTempMark, p.mf.ID, strings.ToLower(filepath.Ext(p.from)))
	}
	return filepath.Join(filepath.Dir(p.from), name)
}

// renumberTempMark begins a loop's temporary names.
const renumberTempMark = "stayarr-renumbering-"

// renumberTempName: a loop's temporary name.
func renumberTempName(p string) bool { return strings.HasPrefix(filepath.Base(p), renumberTempMark) }

// renumberWaits begins the problem of a file that only waits on another
// file's rename (whose own problem says why).
const renumberWaits = "it waits on "

// RenumberWaiting reports whether a renumbered file's recorded problem is
// only that it waits on another file's, so the System screen can name the
// one in the way first.
func RenumberWaiting(problem string) bool { return strings.Contains(problem, ": "+renumberWaits) }

// renumberProblem records why a file keeps its name, for the System
// screen, and logs it when it's new.
func (im *Importer) renumberProblem(ctx context.Context, p *renumberedRename, err error) {
	why := fmt.Sprintf("%s's file keeps its old name, %s: %v.", episodesLabel(p.eps), filepath.Base(p.from), err)
	if why != p.problem {
		im.Log.Warn("an episode file TMDB renumbered keeps its name for now", "series_id", p.eps[0].SeriesID, "file", filepath.Base(p.from), "why", why)
	}
	p.problem = why
	if err := im.DB.Q.SetRenumberedProblem(ctx, dbgen.SetRenumberedProblemParams{MediaFileID: p.mf.ID, Problem: why, At: im.Clock.Now().UnixMilli()}); err != nil {
		im.Log.Warn("record why a renumbered file keeps its name", "media_file_id", p.mf.ID, "err", err)
	}
}

func (im *Importer) clearRenumbered(ctx context.Context, id int64) {
	if err := im.DB.Q.ClearRenumberedFile(ctx, id); err != nil {
		im.Log.Warn("clear a renumbered file's mark", "media_file_id", id, "err", err)
	}
}

// exists reports whether something is at p (or might be: an error other
// than "not there" counts as there).
func exists(p string) bool {
	_, err := os.Lstat(p)
	return !errors.Is(err, os.ErrNotExist)
}
