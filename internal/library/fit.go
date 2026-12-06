package library

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/decision"
)

// Files that don't fit their profile: the verdicts of decision.CheckFit on
// every film and episode file, kept in misfit_files. The pass that scores
// the files again writes them (CheckFiles), so they follow every change to
// formats, profiles and quality sizes; CheckTitle follows a title's own
// changes. Nothing here touches a file or the network.

// FileFit is a file that doesn't fit its title's profile, as the pages show
// it: why, in words, and what has been done about it.
type FileFit struct {
	Reasons   []decision.Misfit `json:"reasons"`
	CheckedAt int64             `json:"checkedAt"`
	// Kept: the owner keeps this file as it is (it is never offered for a
	// replace).
	Kept       bool   `json:"kept"`
	SearchedAt int64  `json:"searchedAt"`
	SearchNote string `json:"searchNote"`
}

func fileFitOf(reasons string, checkedAt, kept, searchedAt int64, note string) FileFit {
	f := FileFit{Reasons: []decision.Misfit{}, CheckedAt: checkedAt, Kept: kept != 0, SearchedAt: searchedAt, SearchNote: note}
	_ = json.Unmarshal([]byte(reasons), &f.Reasons)
	return f
}

// FileFit reads a file's verdict: nil when it fits (or hasn't been checked).
// A file the owner keeps that fits has a row with no reasons: it fits.
func (p *Profiles) FileFit(ctx context.Context, fileID int64) (*FileFit, error) {
	r, err := p.DB.Q.GetMisfit(ctx, fileID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read whether the file fits: %w", err)
	}
	f := fileFitOf(r.ReasonsJson, r.CheckedAt, r.Kept, r.SearchedAt, r.SearchNote)
	if len(f.Reasons) == 0 {
		return nil, nil
	}
	return &f, nil
}

// SeriesFits are a series' episodes whose file doesn't fit, by episode.
func (p *Profiles) SeriesFits(ctx context.Context, seriesID int64) (map[int64]FileFit, error) {
	rows, err := p.DB.Q.ListSeriesMisfits(ctx, seriesID)
	if err != nil {
		return nil, fmt.Errorf("read the series' files that don't fit: %w", err)
	}
	out := make(map[int64]FileFit, len(rows))
	for _, r := range rows {
		out[r.EpisodeID] = fileFitOf(r.ReasonsJson, r.CheckedAt, r.Kept, r.SearchedAt, r.SearchNote)
	}
	return out, nil
}

// SeriesMisfitCounts counts each series' episodes whose file doesn't fit.
func (p *Profiles) SeriesMisfitCounts(ctx context.Context) (map[int64]int, error) {
	rows, err := p.DB.Q.SeriesMisfitCounts(ctx)
	if err != nil {
		return nil, fmt.Errorf("count the series' files that don't fit: %w", err)
	}
	out := make(map[int64]int, len(rows))
	for _, r := range rows {
		out[r.SeriesID] = int(r.N)
	}
	return out, nil
}

// FitTitle names a title whose files' verdicts changed (kind film or
// series).
type FitTitle struct {
	Kind string
	ID   int64
}

// FilesChecked is what a pass over the files did.
type FilesChecked struct {
	Files    int
	Rescored int // scores that changed
	Misfits  int // files that don't fit, after the pass
	// Titles whose verdicts changed, each once.
	Titles []FitTitle
}

// fitBatch is how many writes go into one transaction.
const fitBatch = 250

// misfitRow is what misfit_files held for a file when a pass began.
type misfitRow struct {
	reasons string
	kept    bool
}

// CheckFiles scores every film and episode file (or the one fileID names)
// with its title's profile as it is today, and checks it still fits: a
// changed score is kept (audit R1-8), and a file that doesn't fit gets its
// reasons, which go once it fits again (a file the owner keeps keeps its
// row, with none). Writes go in batches, each only while the file is still
// the one the pass read (an import may replace it meanwhile, under the
// same id, or a person delete it). progress hears how far it is (nil: not
// told).
func (p *Profiles) CheckFiles(ctx context.Context, fileID int64, progress func(done, total int)) (FilesChecked, error) {
	var rows []dbgen.ListFilesForFitRow
	if fileID == 0 {
		all, err := p.DB.Q.ListFilesForFit(ctx)
		if err != nil {
			return FilesChecked{}, fmt.Errorf("list files to check: %w", err)
		}
		rows = all
	} else {
		one, err := p.DB.Q.GetFileForFit(ctx, fileID)
		if err != nil {
			return FilesChecked{}, fmt.Errorf("read the file to check: %w", err)
		}
		for _, r := range one {
			rows = append(rows, dbgen.ListFilesForFitRow(r))
		}
	}
	return p.checkRows(ctx, rows, fileID, progress)
}

// CheckTitle checks a film's file or a series' episode files again (the
// title's profile, override or runtime changed).
func (p *Profiles) CheckTitle(ctx context.Context, kind string, id int64) (FilesChecked, error) {
	switch kind {
	case "film":
		f, err := p.DB.Q.GetFilm(ctx, id)
		if err != nil {
			return FilesChecked{}, notFound(err)
		}
		if f.FileID == nil {
			return FilesChecked{}, nil
		}
		return p.CheckFiles(ctx, *f.FileID, nil)
	case "series":
		list, err := p.DB.Q.ListSeriesFilesForFit(ctx, id)
		if err != nil {
			return FilesChecked{}, fmt.Errorf("list the series' files to check: %w", err)
		}
		rows := make([]dbgen.ListFilesForFitRow, 0, len(list))
		for _, r := range list {
			rows = append(rows, dbgen.ListFilesForFitRow(r))
		}
		return p.checkRows(ctx, rows, 0, nil)
	}
	return FilesChecked{}, nil
}

// checkRows checks the files rows lists; only names the one file they are
// (0: they may be any).
func (p *Profiles) checkRows(ctx context.Context, rows []dbgen.ListFilesForFitRow, only int64, progress func(done, total int)) (FilesChecked, error) {
	res := FilesChecked{Files: len(rows)}
	had, err := p.misfitsHad(ctx, only)
	if err != nil {
		return res, err
	}
	pass, err := p.newFitPass(ctx)
	if err != nil {
		return res, err
	}
	now := p.Clock.Now().UnixMilli()
	var writes []func(q *dbgen.Queries) error
	seen := map[FitTitle]bool{}
	for i, r := range rows {
		if err := ctx.Err(); err != nil {
			return res, err
		}
		if dctx := pass.context(ctx, r); dctx != nil {
			ms, score := decision.CheckFitScore(dctx, fitItem(r), fitFacts(r))
			if int64(score) != r.CfScore {
				id, path, size := r.ID, r.Path, r.Size
				writes = append(writes, func(q *dbgen.Queries) error {
					_, err := q.UpdateMediaFileScoreIf(ctx, dbgen.UpdateMediaFileScoreIfParams{ID: id, Path: path, Size: size, CfScore: int64(score)})
					return err
				})
				res.Rescored++
			}
			if r.Kind == "episode" && r.Episodes == 0 {
				ms = nil // a file no episode holds any more: not judged
			}
			if w, changed := misfitWrite(ctx, r, ms, had, now); changed {
				writes = append(writes, w)
				if t := fitTitleOf(r); !seen[t] {
					seen[t] = true
					res.Titles = append(res.Titles, t)
				}
			}
			if len(ms) > 0 {
				res.Misfits++
			}
		} else if h, ok := had[r.ID]; ok && h.reasons != "[]" {
			res.Misfits++ // its profile is gone: left as it was
		}
		if len(writes) >= fitBatch {
			if err := p.DB.Tx(ctx, runAll(writes)); err != nil {
				return res, fmt.Errorf("save the files' checks: %w", err)
			}
			writes = writes[:0]
		}
		if progress != nil && (i%200 == 0 || i == len(rows)-1) {
			progress(i+1, len(rows))
		}
	}
	if len(writes) > 0 {
		if err := p.DB.Tx(ctx, runAll(writes)); err != nil {
			return res, fmt.Errorf("save the files' checks: %w", err)
		}
	}
	return res, nil
}

// misfitsHad reads misfit_files as a pass begins: every row, or the one
// file's.
func (p *Profiles) misfitsHad(ctx context.Context, only int64) (map[int64]misfitRow, error) {
	had := map[int64]misfitRow{}
	if only != 0 {
		m, err := p.DB.Q.GetMisfit(ctx, only)
		if err == nil {
			had[only] = misfitRow{reasons: m.ReasonsJson, kept: m.Kept != 0}
		} else if !errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("read whether the file fitted: %w", err)
		}
		return had, nil
	}
	all, err := p.DB.Q.ListMisfits(ctx)
	if err != nil {
		return nil, fmt.Errorf("read the files that didn't fit: %w", err)
	}
	for _, m := range all {
		had[m.FileID] = misfitRow{reasons: m.ReasonsJson, kept: m.Kept != 0}
	}
	return had, nil
}

// misfitWrite is the write that brings a file's row in line with its
// verdict, and whether one is needed. A file that fits loses its row,
// unless the owner keeps it: then only its reasons go, so it is still kept
// if they come back.
func misfitWrite(ctx context.Context, r dbgen.ListFilesForFitRow, ms []decision.Misfit, had map[int64]misfitRow, now int64) (func(q *dbgen.Queries) error, bool) {
	old, ok := had[r.ID]
	id, path, size := r.ID, r.Path, r.Size
	if len(ms) == 0 {
		switch {
		case !ok || (old.kept && old.reasons == "[]"):
			return nil, false
		case old.kept:
			return func(q *dbgen.Queries) error {
				_, err := q.ClearKeptMisfitIf(ctx, dbgen.ClearKeptMisfitIfParams{FileID: id, CheckedAt: now, Path: path, Size: size})
				return err
			}, true
		}
		return func(q *dbgen.Queries) error {
			_, err := q.DeleteMisfitIf(ctx, dbgen.DeleteMisfitIfParams{FileID: id, Path: path, Size: size})
			return err
		}, true
	}
	rj, _ := json.Marshal(ms)
	if ok && old.reasons == string(rj) {
		return nil, false
	}
	return func(q *dbgen.Queries) error {
		_, err := q.UpsertMisfitIf(ctx, dbgen.UpsertMisfitIfParams{FileID: id, ReasonsJson: string(rj), CheckedAt: now, Path: path, Size: size})
		return err
	}, true
}

func runAll(writes []func(q *dbgen.Queries) error) func(q *dbgen.Queries) error {
	return func(q *dbgen.Queries) error {
		for _, w := range writes {
			if err := w(q); err != nil {
				return err
			}
		}
		return nil
	}
}

func fitTitleOf(r dbgen.ListFilesForFitRow) FitTitle {
	if r.Kind == "episode" {
		return FitTitle{Kind: "series", ID: r.TitleID}
	}
	return FitTitle{Kind: "film", ID: r.TitleID}
}

// FileTitle is the name a library file is judged by: the release it came
// from, else the file's own name.
func FileTitle(sceneName, path string) string {
	if t := strings.TrimSpace(sceneName); t != "" {
		return t
	}
	return strings.TrimSuffix(filepath.Base(filepath.FromSlash(path)), filepath.Ext(path))
}

func fitFacts(r dbgen.ListFilesForFitRow) decision.FileFacts {
	f := decision.FileFacts{Title: FileTitle(r.SceneName, r.Path), QualityID: int(r.QualityID), Size: r.Size}
	_ = json.Unmarshal([]byte(r.LanguagesJson), &f.Languages)
	return f
}

// fitItem is the engine's view of the title a file is held to: a film's
// runtime, or an episode file's episodes together (EpisodesRuntime), and
// the file's own length when that is longer (an extended cut, a
// double-length finale), within decision.JudgedRuntime's bounds.
func fitItem(r dbgen.ListFilesForFitRow) decision.Item {
	it := decision.Item{Kind: "film", ID: r.TitleID, RuntimeMin: int(r.TitleRuntime), OriginalLanguage: r.OriginalLanguage}
	if r.Kind == "episode" {
		n := max(r.Episodes, 1)
		it.Kind, it.RuntimeMin, it.EpisodeIDs = "episode", int(r.EpisodesRuntime), make([]int64, n)
	}
	it.RuntimeMin = decision.JudgedRuntime(it.RuntimeMin, int((r.DurationS+59)/60))
	return it
}

// EpisodesRuntime is the runtime an episode file holding eps is held to:
// each episode's own, else the series'.
func EpisodesRuntime(seriesRuntime int64, eps []dbgen.Episode) int {
	total := int64(0)
	for _, e := range eps {
		if e.Runtime > 0 {
			total += e.Runtime
		} else {
			total += seriesRuntime
		}
	}
	return int(total)
}

// fitPass reads each profile once per kind (films and series have their own
// size limits) and the titles' time-boxed overrides once.
type fitPass struct {
	p         *Profiles
	contexts  map[fitKey]*decision.Context
	overrides map[FitTitle][]int
}

type fitKey struct {
	profile int64
	kind    string
}

func (p *Profiles) newFitPass(ctx context.Context) (*fitPass, error) {
	fp := &fitPass{p: p, contexts: map[fitKey]*decision.Context{}, overrides: map[FitTitle][]int{}}
	rows, err := p.DB.Q.ListProfileOverrides(ctx)
	if err != nil {
		return nil, fmt.Errorf("read the profile overrides: %w", err)
	}
	now := p.Clock.Now().UnixMilli()
	for _, r := range rows {
		if r.ExpiresAt > 0 && r.ExpiresAt < now {
			continue
		}
		var allow []int
		_ = json.Unmarshal([]byte(r.AllowJson), &allow)
		fp.overrides[FitTitle{Kind: r.ItemKind, ID: r.ItemID}] = allow
	}
	return fp, nil
}

// context is the decision context a file is judged in: its title's profile
// with the title's override, and the film or series size limits. nil: the
// profile is gone, so the file is left as it is.
func (fp *fitPass) context(ctx context.Context, r dbgen.ListFilesForFitRow) *decision.Context {
	t := fitTitleOf(r)
	key := fitKey{r.ProfileID, t.Kind}
	base, ok := fp.contexts[key]
	if !ok {
		var err error
		if base, err = fp.p.Context(ctx, r.ProfileID, "auto"); err != nil {
			base = nil
		} else if t.Kind == "series" {
			if defs, err := fp.p.TVDefinitions(ctx); err == nil {
				base.Definitions = defs
			} else {
				base = nil
			}
		}
		fp.contexts[key] = base
	}
	if base == nil {
		return nil
	}
	if allow := fp.overrides[t]; len(allow) > 0 {
		c := *base
		c.Profile = WithAllowed(base.Profile, allow)
		return &c
	}
	return base
}
