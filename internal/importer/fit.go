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
// chose knowingly (Import anyway, or a release grabbed by hand despite the
// same reasons) goes in, and is kept as it is: never offered for a replace.

// fitVerdict checks a file an import would place. It returns the reasons a
// file that goes in anyway is kept for (nil: it fits), and whether the
// import must wait for a person.
func fitVerdict(dctx *decision.Context, item decision.Item, f decision.FileFacts, grabbed decision.Decision, o Options) (keep []decision.Misfit, hold bool) {
	ms := decision.CheckFit(dctx, item, f)
	if len(ms) == 0 {
		return nil, false
	}
	if o.Force || chosenDespite(grabbed, ms) {
		return ms, false
	}
	return ms, true
}

// chosenDespite reports whether a person grabbed the release over the
// engine's own objection for every way the file doesn't fit: they saw it.
func chosenDespite(grabbed decision.Decision, ms []decision.Misfit) bool {
	if len(grabbed.Rejections) == 0 {
		return false
	}
	for _, m := range ms {
		if !grabbed.Has(m.Code) {
			return false
		}
	}
	return true
}

// doesntFit is the hold for files that don't fit, naming each and why.
// A replacement that doesn't fit either says so.
func doesntFit(profile string, replacing bool, why []string, files []FileInfo) *Blocked {
	title := "Import blocked: this copy doesn't fit " + profile
	if replacing {
		title = "Import blocked: the replacement doesn't fit " + profile + " either"
	}
	return &Blocked{Code: CodeDoesntFit, Title: title,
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
// file it now has (another import may have come first).
func notUpgrade(dctx *decision.Context, existing *decision.ExistingFile, q parser.QualityResult, score int, files []FileInfo, o Options) *Blocked {
	if existing == nil || o.Force {
		return nil
	}
	rank, _ := dctx.Profile.Rank(q.Quality.ID)
	if decision.IsUpgrade(dctx.Profile, existing, rank, score, q.Revision, dctx.Settings.PropersAndRepacks) {
		return nil
	}
	have, _ := quality.ByID(existing.QualityID)
	return &Blocked{Code: "not_upgrade", Title: "Import blocked: not an upgrade any more",
		Detail:  fmt.Sprintf("You now have %s (score %d); this is %s (score %d).", have.Name, existing.CFScore, q.Quality.Name, score),
		Files:   files,
		Choices: []Choice{{Action: "remove", Label: "Remove download", Primary: true}, {Action: "import_anyway", Label: "Replace anyway"}}}
}

// filmChecks are a film import's checks before anything moves: it is still
// an upgrade over the file it has, or a replace over a file that still
// doesn't fit (fitreplace.go); and the new file fits. It returns what a
// replace goes over and why a file that goes in anyway is kept.
func (im *Importer) filmChecks(ctx context.Context, dctx *decision.Context, film dbgen.Film, item decision.Item, d dbgen.Download,
	q parser.QualityResult, score int, langs []string, size int64, grabbed decision.Decision, files []FileInfo, o Options) (*replaceOver, []decision.Misfit, *Blocked) {
	over := im.overMisfit(ctx, grabbed, film.FileID)
	if over == nil {
		if held := notUpgrade(dctx, item.Existing, q, score, files, o); held != nil {
			return nil, nil, held
		}
	}
	keep, hold := fitVerdict(dctx, item, decision.FileFacts{Title: d.Title, QualityID: q.Quality.ID, Size: size, Languages: langs}, grabbed, o)
	if hold {
		return nil, nil, doesntFit(dctx.Profile.Name, grabbed.Replace, []string{misfitWords(keep)}, files)
	}
	return over, keep, nil
}

// episodeIDs are the episodes' row ids.
func episodeIDs(eps []dbgen.Episode) []int64 {
	out := make([]int64, 0, len(eps))
	for _, e := range eps {
		out = append(out, e.ID)
	}
	return slices.Clip(out)
}
