package library

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/decision"
	"github.com/stayarrwhile/stayarrwhile/internal/parser"
	"github.com/stayarrwhile/stayarrwhile/internal/quality"
)

// scoresChanged tells the app that what files score may have changed (a
// custom format or a profile's scores), so it re-scores them.
func (p *Profiles) scoresChanged(ctx context.Context) {
	if p.OnScoresChanged != nil {
		p.OnScoresChanged(ctx)
	}
}

// RescoreFiles scores every film and episode file again with its title's
// current profile and custom formats, and keeps the new score where it
// changed (audit R1-8). A file's score was frozen at grab time, so after a
// format or a profile's scores changed, upgrades were judged against a
// stale number, and the cutoff checks that pick what to search read it
// too. progress hears how far it is. It returns how many scores changed.
func (p *Profiles) RescoreFiles(ctx context.Context, progress func(done, total int)) (int, error) {
	rows, err := p.DB.Q.ListFilesForScoring(ctx)
	if err != nil {
		return 0, fmt.Errorf("list files to score: %w", err)
	}
	contexts := map[int64]*decision.Context{}
	changed := 0
	for i, r := range rows {
		if err := ctx.Err(); err != nil {
			return changed, err
		}
		dctx, ok := contexts[r.ProfileID]
		if !ok {
			if dctx, err = p.Context(ctx, r.ProfileID, "auto"); err != nil {
				dctx = nil // the profile is gone: leave its files as they are
			}
			contexts[r.ProfileID] = dctx
		}
		if dctx != nil {
			if score := ScoreFile(dctx, r); int64(score) != r.CfScore {
				if err := p.DB.Q.UpdateMediaFileScore(ctx, dbgen.UpdateMediaFileScoreParams{ID: r.ID, CfScore: int64(score)}); err != nil {
					return changed, fmt.Errorf("save a file's score: %w", err)
				}
				changed++
			}
		}
		if progress != nil && (i%200 == 0 || i == len(rows)-1) {
			progress(i+1, len(rows))
		}
	}
	return changed, nil
}

// ScoreFile is a library file's custom-format score under dctx: its
// release name (or file name), quality, languages and size, as the grab
// and the import score them.
func ScoreFile(dctx *decision.Context, r dbgen.ListFilesForScoringRow) int {
	title := strings.TrimSpace(r.SceneName)
	if title == "" {
		title = strings.TrimSuffix(filepath.Base(filepath.FromSlash(r.Path)), filepath.Ext(r.Path))
	}
	var parsed parser.Release
	if r.Kind == "episode" {
		parsed = parser.ParseEpisode(title)
	} else {
		parsed = parser.ParseFilm(title)
	}
	q, ok := quality.ByID(int(r.QualityID))
	if !ok {
		q = parsed.Quality.Quality
	}
	var langs []string
	_ = json.Unmarshal([]byte(r.LanguagesJson), &langs)
	if len(langs) == 0 {
		langs = parsed.Languages
	}
	_, score := decision.ScoreFormats(dctx.Formats, dctx.Profile, decision.FormatInput{
		Title: title, Parsed: parsed, Quality: q, Languages: decision.ResolveLanguages(langs, r.OriginalLanguage),
		OriginalLanguage: r.OriginalLanguage, Size: r.Size,
	})
	return score
}
