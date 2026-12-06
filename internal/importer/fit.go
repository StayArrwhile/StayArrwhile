package importer

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/decision"
	"github.com/stayarrwhile/stayarrwhile/internal/parser"
	"github.com/stayarrwhile/stayarrwhile/internal/quality"
)

// CodeDoesntFit holds an import whose file doesn't fit its title's profile.
// Only a person settles it (the autopilot never tries it again).
const CodeDoesntFit = "doesnt_fit"

// The import guard: every file an import would place is checked against
// its title's profile first (decision.CheckFit), on its real size, the way
// the library checks the files it has. A release whose size couldn't be
// read, or whose file isn't what its name said, can't slip a file that
// doesn't fit into the library that way: it is held, with why, to be
// blocked (it isn't grabbed again) or imported anyway. A file a person
// chose knowingly (Import anyway, a release grabbed by hand despite the
// same reasons, or one kept downloading at its real size) goes in, and is
// kept as it is: never offered for a replace.

// fitVerdict checks a file an import would place. It returns the reasons a
// file that goes in anyway is kept for (nil: it fits), and whether the
// import must wait for a person. whole is the download's video files' size
// all told, for a file of a pack (0: the file is the whole release).
func fitVerdict(dctx *decision.Context, item decision.Item, f decision.FileFacts, grabbed decision.Decision, o Options, whole int64) (keep []decision.Misfit, hold bool) {
	ms := decision.CheckFit(dctx, item, f)
	if len(ms) == 0 {
		return nil, false
	}
	if o.Force || chosenDespite(dctx, item, f, grabbed, ms, whole) {
		return ms, false
	}
	return ms, true
}

// chosenDespite reports whether a person took the release over every way
// the file doesn't fit, and saw it at this size and score: a grab by hand
// over the engine's own objection, or "Keep downloading" on the size
// check's card at the real size (decision.OwnerAccepted). A file bigger
// than they saw (past FitMargin), scoring lower, or matching a format scored
// down that they didn't take, is held all the same: a grab by hand over a
// 50 GB size refusal that turns out 60 GB, or over an x265 format that turns
// out an upscale too. A file of a season pack goes by the pack's size all
// told (whole) against the size the pack was taken at: its episodes are
// never one size, and held each to an even share, an honest pack's
// double-length opener was held. A file is scored with the grabbed
// release's indexer flags, as the release was when it was taken (a format
// for a freeleech flag counts for the file too).
func chosenDespite(dctx *decision.Context, item decision.Item, f decision.FileFacts, grabbed decision.Decision, ms []decision.Misfit, whole int64) bool {
	size := max(f.Size, whole)
	formats, score := takenScore(dctx, item, f, grabbed.Candidate.IndexerFlags)
	for _, m := range ms {
		if !decision.OwnerAccepted(grabbed, m, size, score, formats) {
			return false
		}
	}
	return true
}

// takenScore scores a file as decision.FileScore does, with the indexer
// flags of the release it came from.
func takenScore(dctx *decision.Context, item decision.Item, f decision.FileFacts, flags int) ([]decision.FormatMatch, int) {
	p := decision.ParseFor(item, f.Title)
	q, ok := quality.ByID(f.QualityID)
	if !ok {
		q = p.Quality.Quality
	}
	langs := f.Languages
	if len(langs) == 0 {
		langs = p.Languages
	}
	return decision.ScoreFormats(dctx.Formats, dctx.Profile, decision.FormatInput{Title: f.Title, Parsed: p, Quality: q,
		Languages: decision.ResolveLanguages(langs, item.OriginalLanguage), OriginalLanguage: item.OriginalLanguage, Size: f.Size, IndexerFlags: flags})
}

// doesntFit is the hold for files that don't fit, naming each and why.
func doesntFit(profile string, why []string, files []FileInfo) *Blocked {
	return &Blocked{Code: CodeDoesntFit, Title: "Import blocked: this copy doesn't fit " + profile,
		Detail: strings.Join(why, " ") + " Blocking it keeps it from being grabbed again; Import anyway keeps it as it is.",
		Files:  files,
		Choices: []Choice{{Action: "blocklist_search", Label: "Block and search again", Primary: true},
			{Action: "import_anyway", Label: "Import anyway"}}}
}

// misfitWords is a file's reasons in one sentence: "42.4 GB, which your
// “Size: over 10 GB” format scores -10000; scores -10000, under …".
func misfitWords(ms []decision.Misfit) string {
	parts := make([]string, 0, len(ms))
	for i, m := range ms {
		t := m.Text
		if i > 0 && t != "" {
			t = strings.ToLower(t[:1]) + t[1:]
		}
		parts = append(parts, t)
	}
	return strings.Join(parts, "; ") + "."
}

// keepMisfit records, with the file, that a file which doesn't fit went in
// on a person's say.
func keepMisfit(ctx context.Context, q *dbgen.Queries, fileID int64, keep []decision.Misfit, now int64) error {
	if len(keep) == 0 {
		return nil
	}
	rj, _ := json.Marshal(keep)
	if err := q.UpsertMisfit(ctx, dbgen.UpsertMisfitParams{FileID: fileID, ReasonsJson: string(rj), CheckedAt: now, Kept: 1}); err != nil {
		return fmt.Errorf("record the file kept as it is: %w", err)
	}
	return nil
}

// notUpgrade holds a film's import that is no longer an upgrade over the
// file it now has (another import may have come first). group is the
// release group of the release grabbed, else of the file's name.
func notUpgrade(dctx *decision.Context, existing *decision.ExistingFile, q parser.QualityResult, score int, group string, files []FileInfo, o Options) *Blocked {
	if existing == nil || o.Force {
		return nil
	}
	rank, _ := dctx.Profile.Rank(q.Quality.ID)
	if decision.IsUpgrade(dctx.Profile, existing, rank, score, q.Revision, group, false, dctx.Settings.PropersAndRepacks) {
		return nil
	}
	have, _ := quality.ByID(existing.QualityID)
	return &Blocked{Code: "not_upgrade", Title: "Import blocked: not an upgrade any more",
		Detail:  notUpgradeDetail(have.Name, existing, q, score, group, dctx.Settings.PropersAndRepacks),
		Files:   files,
		Choices: []Choice{{Action: "remove", Label: "Remove download", Primary: true}, {Action: "import_anyway", Label: "Replace anyway"}}}
}

// filmFit is the guard for a film's file.
func filmFit(dctx *decision.Context, item decision.Item, d dbgen.Download, q parser.QualityResult, langs []string, size int64,
	grabbed decision.Decision, files []FileInfo, o Options) ([]decision.Misfit, *Blocked) {
	keep, hold := fitVerdict(dctx, item, decision.FileFacts{Title: d.Title, QualityID: q.Quality.ID, Size: size, Languages: langs}, grabbed, o, 0)
	if hold {
		return nil, doesntFit(dctx.Profile.Name, []string{misfitWords(keep)}, files)
	}
	return keep, nil
}

// episodeIDs are the episodes' row ids.
func episodeIDs(eps []dbgen.Episode) []int64 {
	out := make([]int64, 0, len(eps))
	for _, e := range eps {
		out = append(out, e.ID)
	}
	return slices.Clip(out)
}
