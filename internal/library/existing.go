package library

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"path"
	"strings"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/decision"
	"github.com/stayarrwhile/stayarrwhile/internal/parser"
	"github.com/stayarrwhile/stayarrwhile/internal/quality"
)

// A library file as the engine judges it for an upgrade or its cutoff
// (decision.ExistingFile).

// Existing is a library file as the engine judges it: its quality, score,
// revision, group and guessed source, and whether a person keeps it as it
// is (FileKept). Every judgement of a file in the library reads it this
// way, so none misses that a file is kept.
func Existing(ctx context.Context, q *dbgen.Queries, mf dbgen.MediaFile) *decision.ExistingFile {
	ef := existingFromRow(mf)
	ef.Kept = FileKept(ctx, q, mf.ID)
	return &ef
}

// FileKept reports whether a person keeps file id as it is while it doesn't
// fit its profile, as its page shows it (Keep this file, Import anyway, a
// grab by hand despite the same reasons, Found on disk): nothing replaces
// it but their Replace anyway. A kept file that fits now has a row with no
// reasons, so it is kept should it stop fitting; until then it is judged as
// any file is. A row that can't be read counts as kept: a file is never
// replaced on a guess.
func FileKept(ctx context.Context, q *dbgen.Queries, id int64) bool {
	r, err := q.GetMisfit(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return false
	}
	if err != nil {
		return true
	}
	return r.Kept != 0 && len(fileFitOf(r.ReasonsJson, 0, 0, 0, "").Reasons) > 0
}

// FilmRowExisting is a ListFilmsWithFiles row's file, for its cutoff (the
// upgrade search's list, the Overview's count).
func FilmRowExisting(f dbgen.ListFilmsWithFilesRow) *decision.ExistingFile {
	return &decision.ExistingFile{QualityID: int(f.FileQualityID), CFScore: int(f.FileCfScore), Kept: f.FileKept != 0,
		SourceGuessed: CutoffSourceGuessed("film", f.FileSceneName, f.FilePath, f.FileQualityID)}
}

// ExistingFor returns the best file among episodes (the one a release must
// beat to be an upgrade), or nil when none has a file. It is kept when any
// of their files is (FileKept): a release over them would replace it.
func (s *Series) ExistingFor(ctx context.Context, pr decision.Profile, eps []dbgen.Episode) (*decision.ExistingFile, error) {
	var best *decision.ExistingFile
	bestRank, kept := -2, false
	seen := map[int64]bool{}
	for _, e := range eps {
		if e.FileID == nil || seen[*e.FileID] {
			continue
		}
		seen[*e.FileID] = true
		mf, err := s.DB.Q.GetMediaFile(ctx, *e.FileID)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return nil, err
		}
		ef := Existing(ctx, s.DB.Q, mf)
		kept = kept || ef.Kept
		r, _ := pr.Rank(ef.QualityID)
		if best == nil || r > bestRank || (r == bestRank && ef.CFScore > best.CFScore) {
			best, bestRank = ef, r
		}
	}
	if best != nil {
		best.Kept = kept
	}
	return best, nil
}

// PackExisting is ExistingFor for a season pack, whose files are one per
// episode: its import leaves an episode whose file a person keeps as it is
// (the kept_file note), so the pack is judged over the season's other
// episodes, and only over kept files alone is it refused as ExistingFor
// refuses it.
func (s *Series) PackExisting(ctx context.Context, pr decision.Profile, eps []dbgen.Episode) (*decision.ExistingFile, error) {
	others := make([]dbgen.Episode, 0, len(eps))
	for _, e := range eps {
		if e.FileID == nil || !FileKept(ctx, s.DB.Q, *e.FileID) {
			others = append(others, e)
		}
	}
	if len(others) == 0 {
		return s.ExistingFor(ctx, pr, eps)
	}
	return s.ExistingFor(ctx, pr, others)
}

// existingFromRow is a media file's own facts in the engine's view (not
// whether it is kept: Existing).
func existingFromRow(mf dbgen.MediaFile) decision.ExistingFile {
	ef := decision.ExistingFile{
		QualityID: int(mf.QualityID), CFScore: int(mf.CfScore), Size: mf.Size, Edition: mf.Edition, ReleaseGroup: mf.ReleaseGroup,
	}
	ef.Revision.Version = int(mf.RevisionVersion)
	ef.Revision.Real = int(mf.RevisionReal)
	ef.Revision.IsRepack = mf.IsRepack != 0
	ef.Revision = titleWordRevision(mf, ef.Revision)
	_ = json.Unmarshal([]byte(mf.LanguagesJson), &ef.Languages)
	ef.SourceGuessed = FileSourceGuessed(mf.Kind, mf.SceneName, mf.Path, mf.QualityID)
	// Files imported before v0.4.5 kept the group their own name gave, none
	// for a video named without it; the release they came from names it.
	if ef.ReleaseGroup == "" && mf.SceneName != "" {
		if mf.Kind == "episode" {
			ef.ReleaseGroup = parser.ParseEpisodeReleaseGroup(mf.SceneName)
		} else {
			ef.ReleaseGroup = parser.ParseReleaseGroup(mf.SceneName)
		}
	}
	return ef
}

// FileSourceGuessed reports whether a library file's quality is only a
// guess: its release name (the scene name, else its own name) doesn't say
// where it came from (Blu-ray, WEB-DL, HDTV…), and its quality is the one
// that name would guess. With a release name, that alone decides: a file
// the app renamed "Northlight (2024) [HDTV-2160p].mkv" carries its guessed
// quality in its new name. A file whose quality came from elsewhere (its
// own name at import, Radarr or Sonarr, its folder) is known, even when it
// is called just "Northlight (2024).mkv". Wherever a file is judged
// against its profile's cutoff, it goes into
// decision.ExistingFile.SourceGuessed.
//
// The release name is read as stored, without an extension it was stored
// with (a download with no grab record keeps its title, ".mkv" and all),
// and, while the file still has that name, with the file's extension:
// Found on disk reads a quality from a file's whole name, where ".mkv"
// guesses WEB-DL, and keeps the name without it.
func FileSourceGuessed(kind, sceneName, filePath string, qualityID int64) bool {
	own := filePath[strings.LastIndexAny(filePath, `/\`)+1:]
	name := strings.TrimSpace(sceneName)
	if name == "" {
		name = own
	}
	if name == "" {
		return false
	}
	readings := []string{name}
	if name != own {
		if bare := parser.RemoveFileExtension(name); bare != name {
			readings = append(readings, bare)
		}
		if ext := path.Ext(own); ext != "" && strings.EqualFold(strings.TrimSuffix(own, ext), name) {
			readings = append(readings, own)
		}
	}
	guessed := false
	for _, n := range readings {
		q := parser.ParseQuality(n)
		if kind == "episode" {
			q = parser.ParseEpisodeQuality(n)
		}
		if q.Named() {
			return false
		}
		guessed = guessed || int64(q.Quality.ID) == qualityID
	}
	return guessed
}

// CutoffSourceGuessed is FileSourceGuessed for a cutoff check alone: only a
// 2160p's guess changes where it ranks (decision's rankAt), so the names of
// other files aren't parsed (the upgrade search and the Overview check
// every film).
func CutoffSourceGuessed(kind, sceneName, path string, qualityID int64) bool {
	if q, ok := quality.ByID(int(qualityID)); !ok || q.Resolution < 2160 {
		return false
	}
	return FileSourceGuessed(kind, sceneName, path, qualityID)
}
