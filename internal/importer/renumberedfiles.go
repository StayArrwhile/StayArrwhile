package importer

// Moving a renumbered episode file, and everything named after it, to its
// new name: each step a rename that refuses a taken name
// (fsx.RenameNoReplace), recorded at once, put back when it can't be.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/decision"
	"github.com/stayarrwhile/stayarrwhile/internal/fsx"
	"github.com/stayarrwhile/stayarrwhile/internal/parser"
	"github.com/stayarrwhile/stayarrwhile/internal/settings"
)

// takeStep renames a file from st.src to st.dst with everything named
// after it (subtitles, an .nfo, "-thumb" artwork, a trickplay folder),
// then records the new name. All of it moves or none of it: when one
// sidecar can't follow, what moved goes back, so nothing named after this
// video is ever left for another one to take the name of. The step says
// where the file is going before it moves (renaming_to), so a stop in the
// middle is finished at the next refresh (resumeRenumbered).
func (im *Importer) takeStep(ctx context.Context, sr dbgen.Series, mm settings.MediaManagement, st renameStep) error {
	p := st.p
	if !exists(st.src) {
		return fmt.Errorf("it isn't there any more. Run a disk scan from System, then refresh the series")
	}
	if other, err := im.DB.Q.GetMediaFileByPath(ctx, filepath.ToSlash(st.dst)); err == nil && other.ID != p.mf.ID {
		who := "another file's"
		if eps, err := im.DB.Q.ListEpisodesByFile(ctx, &other.ID); err == nil && len(eps) > 0 {
			who = episodesLabel(eps) + "'s file's"
		}
		return fmt.Errorf("its new name, %s, is still %s. It's renamed once that one has moved on: refresh the series later", filepath.Base(st.dst), who)
	}
	if taken := namedAfter(st.dst, st.src); taken != "" {
		if strings.EqualFold(taken, filepath.Base(st.dst)) {
			return fmt.Errorf("its new name, %s, is taken by a file StayArrwhile doesn't know. Move or delete that file, then refresh the series", taken)
		}
		return fmt.Errorf("%s is already there, named after its new name. Move or delete it, then refresh the series", taken)
	}
	dir := filepath.Dir(st.dst)
	_, err := os.Stat(dir)
	newDir := errors.Is(err, fs.ErrNotExist)
	if err := os.MkdirAll(dir, im.folderMode(mm)); err != nil {
		return fmt.Errorf("its new folder couldn't be made (%w). Check the library folder's permissions, then refresh the series", err)
	}
	if err := im.DB.Q.SetRenumberedRenaming(ctx, dbgen.SetRenumberedRenamingParams{MediaFileID: p.mf.ID, RenamingTo: filepath.ToSlash(st.dst)}); err != nil {
		return fmt.Errorf("record where it's going: %w", err)
	}
	var moved [][2]string
	fail := func(err error) error {
		back := true
		for i := len(moved) - 1; i >= 0; i-- {
			if berr := im.Rename(moved[i][1], moved[i][0]); berr != nil {
				back = false
				im.Log.Error("a renamed episode file couldn't be put back; the next refresh finishes or puts right the rename", "file", moved[i][1],
					"was", moved[i][0], "err", berr)
			}
		}
		if back {
			// Left set, the next refresh finds the file at its old name
			// and clears it then (resumeRenumbered).
			if cerr := im.DB.Q.SetRenumberedRenaming(ctx, dbgen.SetRenumberedRenamingParams{MediaFileID: p.mf.ID}); cerr != nil {
				im.Log.Warn("clear a renumbered file's rename after putting it back; the next refresh clears it", "media_file_id", p.mf.ID, "err", cerr)
			}
		}
		return err
	}
	if err := im.Rename(st.src, st.dst); err != nil {
		return fail(fmt.Errorf("it couldn't be renamed (%w). Check the library folder's permissions, then refresh the series", err))
	}
	moved = append(moved, [2]string{st.src, st.dst})
	cars := map[string]string{}
	for _, c := range sidecarsOf(st.src) {
		suffix, _ := namedAfterSuffix(filepath.Base(c), stemOf(st.src))
		to := filepath.Join(dir, stemOf(st.dst)+suffix)
		if err := im.Rename(c, to); err != nil {
			return fail(fmt.Errorf("%s, named after it, couldn't follow it (%w), so neither moved. Move or delete what's in the way, then refresh the series",
				filepath.Base(c), err))
		}
		moved = append(moved, [2]string{c, to})
		cars[c] = to
	}
	if newDir {
		im.applyPermissions(mm, st.dst, dir)
	}
	if err := im.recordRenamed(ctx, sr, p, st.dst, cars, st.final); err != nil {
		return fail(fmt.Errorf("its new name couldn't be recorded (%w), so it went back", err))
	}
	return nil
}

// recordRenamed records a file under its new name, and its subtitles under
// theirs. At its last name (final) History gets a "renamed" line per
// episode and the mark goes; on the way (a loop's temporary name) the mark
// stays, no longer renaming.
func (im *Importer) recordRenamed(ctx context.Context, sr dbgen.Series, p *renumberedRename, at string, cars map[string]string, final bool) error {
	return im.DB.Tx(ctx, func(q *dbgen.Queries) error {
		if err := q.UpdateMediaFilePath(ctx, dbgen.UpdateMediaFilePathParams{ID: p.mf.ID, Path: filepath.ToSlash(at)}); err != nil {
			return err
		}
		now := im.Clock.Now().UnixMilli()
		for from, to := range cars {
			if err := q.RenameSubtitleFile(ctx, dbgen.RenameSubtitleFileParams{MediaFileID: p.mf.ID, OldPath: filepath.ToSlash(from),
				NewPath: filepath.ToSlash(to), Now: now}); err != nil {
				return err
			}
		}
		if !final {
			return q.SetRenumberedRenaming(ctx, dbgen.SetRenumberedRenamingParams{MediaFileID: p.mf.ID})
		}
		for _, e := range p.eps {
			data, _ := json.Marshal(map[string]any{"from": filepath.ToSlash(p.from), "path": filepath.ToSlash(at), "sidecars": len(cars),
				"label": decision.EpisodeLabel(int(e.SeasonNumber), nil, []int{int(e.EpisodeNumber)}, false), "why": "renumbered"})
			if _, err := q.AddHistory(ctx, dbgen.AddHistoryParams{At: now, ItemKind: "episode", ItemID: e.ID, SeriesID: sr.ID, Event: "renamed",
				SourceTitle: p.mf.SceneName, QualityID: p.mf.QualityID, DataJson: string(data)}); err != nil {
				return err
			}
		}
		return q.ClearRenumberedFile(ctx, p.mf.ID)
	})
}

// followOldName renames what is still named after a file's old name to go
// with the name a stop left it under, where that name is free, and returns
// them, old to new.
func (im *Importer) followOldName(old, at string) map[string]string {
	out := map[string]string{}
	for _, c := range sidecarsOf(old) {
		suffix, _ := namedAfterSuffix(filepath.Base(c), stemOf(old))
		to := filepath.Join(filepath.Dir(at), stemOf(at)+suffix)
		if exists(to) {
			continue
		}
		if err := im.Rename(c, to); err != nil {
			im.Log.Warn("a sidecar keeps its name", "file", c, "err", err)
			continue
		}
		out[c] = to
	}
	return out
}

// sidecarsOf lists what is named after a video, beside it: "<name>.en.srt",
// "<name>.nfo", "<name>-thumb.jpg", a "<name>.trickplay" folder. Not
// another video ("<name>.sample.mkv"), nor a file an import or a rename is
// staging.
func sidecarsOf(video string) []string {
	dir := filepath.Dir(video)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []string
	for _, de := range entries {
		name := de.Name()
		if strings.EqualFold(name, filepath.Base(video)) || ours(name) {
			continue
		}
		if _, ok := namedAfterSuffix(name, stemOf(video)); !ok || (!de.IsDir() && parser.IsVideoExtension(filepath.Ext(name))) {
			continue
		}
		out = append(out, filepath.Join(dir, name))
	}
	return out
}

// namedAfter names the first thing in dst's folder named after dst (dst
// itself, "<name>.en.srt", "<name>-thumb.jpg", ...) other than src, or "".
// A file taking a name must find nothing named after it there: a subtitle
// left from another file would show as its own.
func namedAfter(dst, src string) string {
	dir := filepath.Dir(dst)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return ""
	}
	for _, de := range entries {
		name := de.Name()
		if strings.EqualFold(filepath.Join(dir, name), src) || ours(name) {
			continue
		}
		if strings.EqualFold(name, filepath.Base(dst)) {
			return name
		}
		if _, ok := namedAfterSuffix(name, stemOf(dst)); ok {
			return name
		}
	}
	return ""
}

// namedAfterSuffix: whether a name is named after a video's stem (its name
// without its extension, ignoring case, as the shares StayArrwhile works
// on do), and what follows the stem: ".en.srt", "-thumb.jpg".
func namedAfterSuffix(name, stem string) (string, bool) {
	if len(name) <= len(stem) || !strings.EqualFold(name[:len(stem)], stem) {
		return "", false
	}
	rest := name[len(stem):]
	if strings.HasPrefix(rest, ".") || strings.HasPrefix(strings.ToLower(rest), "-thumb.") {
		return rest, true
	}
	return "", false
}

func stemOf(p string) string {
	b := filepath.Base(p)
	return strings.TrimSuffix(b, filepath.Ext(b))
}

// ours: a file an import is staging, or the temporary name a case-only
// rename passes through; never another file's sidecar.
func ours(name string) bool { return isPartial(name) || strings.Contains(name, fsx.RenamingMark) }
