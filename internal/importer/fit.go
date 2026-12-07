package importer

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"path/filepath"
	"slices"
	"strings"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/decision"
	"github.com/stayarrwhile/stayarrwhile/internal/downloads"
	"github.com/stayarrwhile/stayarrwhile/internal/parser"
	"github.com/stayarrwhile/stayarrwhile/internal/quality"
)

// CodeDoesntFit holds an import whose file doesn't fit its title's profile.
// Only a person settles it (the autopilot never tries it again).
const CodeDoesntFit = "doesnt_fit"

// The import guard: every file an import would place is checked against
// its title's profile first (decision.CheckFit), on its real size and on
// what the grab knew of the release (its languages, its indexer flags), the
// way the library checks the files it has. A release whose size couldn't
// be read, or whose file isn't what its name said, can't slip a file that
// doesn't fit into the library that way: it is held, with why, to be
// blocked (it isn't grabbed again) or imported anyway. A file a person
// chose knowingly (Import anyway on this card, or a release grabbed by
// hand over the same formats at the size it said) goes in, and is kept as
// it is: never offered for a replace.

// fitVerdict checks a file an import would place. It returns the reasons a
// file that goes in anyway is kept for (nil: it fits), and whether the
// import must wait for a person. It is the one place the guard's reasons
// are weighed before an import is held. whole is the download's video
// files' size all told, for a file of a pack (0: the file is the whole
// release).
func fitVerdict(dctx *decision.Context, item decision.Item, f decision.FileFacts, grabbed decision.Decision, o Options, whole int64) (keep []decision.Misfit, hold bool) {
	ms := sinceTheGrab(grabbed, f, decision.CheckFit(dctx, item, f))
	if len(ms) == 0 {
		return nil, false
	}
	if o.settled(CodeDoesntFit) || chosenDespite(dctx, item, f, grabbed, ms, whole) {
		return ms, false
	}
	return ms, true
}

// sinceTheGrab leaves out a quality the grab took: the quality is what the
// release's name said, which the grab judged, and a grab made under a
// time-boxed override that has run out since (or before a profile change)
// isn't held for it on the way in. The library's check judges it from then
// on.
func sinceTheGrab(grabbed decision.Decision, f decision.FileFacts, ms []decision.Misfit) []decision.Misfit {
	if grabbed.Candidate.Title == "" || grabbed.Quality.ID != f.QualityID || grabbed.Has(decision.CodeQualityNotAllowed) {
		return ms
	}
	return slices.DeleteFunc(ms, func(m decision.Misfit) bool { return m.Code == decision.CodeQualityNotAllowed })
}

// chosenDespite reports whether a person grabbed the release over the
// engine's own objection for every way the file doesn't fit: they saw it.
// A format's reason counts only when the grab matched that same format, and
// a reason that judges the size only when the file is the size the release
// said (within decision.FitMargin): a 42 GB file from a release listed at
// 8 GB wasn't seen at the grab, whatever was (sizeSeen).
func chosenDespite(dctx *decision.Context, item decision.Item, f decision.FileFacts, grabbed decision.Decision, ms []decision.Misfit, whole int64) bool {
	if len(grabbed.Rejections) == 0 {
		return false
	}
	formats, seen := dctx.Formats, sizeSeen(item, f, grabbed, whole)
	for _, m := range ms {
		if !grabbed.Has(m.Code) {
			return false
		}
		if m.Code == decision.CodeSizeTooLarge && !seen {
			return false
		}
		if m.FormatID == 0 {
			continue
		}
		if !slices.ContainsFunc(grabbed.Formats, func(g decision.FormatMatch) bool { return g.ID == m.FormatID }) ||
			(decision.JudgesSize(formats, m.FormatID) && !seen) {
			return false
		}
	}
	return true
}

// sizeSeen reports whether a file is the size the person saw: the release's
// listed size, within decision.FitMargin. A pack goes by its videos all
// told (whole): when they add up to what it was listed at, every file of it
// was seen, whatever each weighs (episodes are never one size: a
// double-length opener, a season still airing). A download whose only video
// holds fewer episodes than the grab counted isn't the pack the person
// took, and isn't seen. A file far over its quality's size limit is still
// held for that, which the grab didn't object to.
func sizeSeen(item decision.Item, f decision.FileFacts, grabbed decision.Decision, whole int64) bool {
	listed := float64(grabbed.Candidate.Size)
	if listed <= 0 || float64(max(f.Size, whole)) > listed*(1+decision.FitMargin) {
		return false
	}
	lone := whole <= f.Size // the download's only video
	return item.Kind != "episode" || !lone || len(item.EpisodeIDs) >= len(grabbed.EpisodeIDs)
}

// judge is fitVerdict, and again on the file's own length when a size
// reason would hold or keep it and the file is longer than the runtime it
// was judged by (a double-length episode, an extended cut, a title whose
// runtime isn't known), within decision.JudgedRuntime's bounds.
func (im *Importer) judge(ctx context.Context, dctx *decision.Context, item decision.Item, f decision.FileFacts, video string,
	grabbed decision.Decision, o Options, whole int64) ([]decision.Misfit, bool) {
	keep, hold := fitVerdict(dctx, item, f, grabbed, o, whole)
	if !sizeReason(dctx.Formats, keep) {
		return keep, hold
	}
	if n := decision.JudgedRuntime(item.RuntimeMin, im.ownLength(ctx, video)); n > item.RuntimeMin {
		item.RuntimeMin = n
		keep, hold = fitVerdict(dctx, item, f, grabbed, o, whole)
	}
	return keep, hold
}

// sizeReason reports whether any of ms judges the file's size.
func sizeReason(formats []decision.CustomFormat, ms []decision.Misfit) bool {
	return slices.ContainsFunc(ms, func(m decision.Misfit) bool {
		return m.Code == decision.CodeSizeTooLarge || (m.FormatID != 0 && decision.JudgesSize(formats, m.FormatID))
	})
}

// ownLength reads a video's length in minutes (0: not known: no ffprobe, or
// it couldn't read the file).
func (im *Importer) ownLength(ctx context.Context, video string) int {
	if im.Probe == nil {
		return 0
	}
	facts, err := im.Probe(ctx, video)
	if err != nil || facts.Duration <= 0 {
		return 0
	}
	return int(math.Ceil(facts.Duration / 60))
}

// grabFacts is a file as the import guard reads it: under the release's
// name, in the languages fileLanguages gives, with the release's indexer
// flags. Its quality counts as stated when the grab judged that same
// quality or the file's own name states it, whatever the release's name
// says.
func grabFacts(item decision.Item, release string, grabbed decision.Decision, fromFile []string, q quality.Quality, video FileInfo) decision.FileFacts {
	own := parser.ParseQuality(filepath.Base(video.Name))
	stated := (grabbed.Candidate.Title != "" && grabbed.Quality.ID == q.ID) ||
		(own.Quality.ID == q.ID && q.ID != quality.Unknown.ID && !own.FromExtension)
	return decision.FileFacts{Title: release, QualityID: q.ID, Size: video.Size, Languages: fileLanguages(item, release, grabbed, fromFile),
		IndexerFlags: grabbed.Candidate.IndexerFlags, QualityStated: stated}
}

// fileLanguages are the languages an imported file is known to be in, as
// the grab had them: its release name's as the grab read them (the title
// masked, an episode's after its numbering) and the indexer's, with any its
// own name adds (read the same way). They are what the file is judged and
// kept with, so a German release whose file name doesn't repeat GERMAN is
// still German, and "The French Lantern" isn't French.
func fileLanguages(item decision.Item, release string, grabbed decision.Decision, fromFile []string) []string {
	named := grabbed.Parsed.Languages
	if grabbed.Candidate.Title == "" {
		named = decision.ParseFor(item, release).Languages
	}
	return decision.NamedLanguages(named, grabbed.Candidate.Languages, fromFile)
}

// The codes of the other cards a person can answer for a download (Import
// anyway, Replace anyway, Replace without keeping the old file).
const (
	CodeNameMismatch  = "name_mismatch"
	CodeNotUpgrade    = "not_upgrade"
	CodeLowConfidence = "low_confidence"
	CodeRecycleFailed = "recycle_failed"
)

// settled reports whether a person answered a card of this code for the
// download. An answer belongs to the download, so every later try of its
// import has it (Try again's, the autopilot's, one after a restart), and it
// settles its own card's check and nothing else: Import anyway on the
// doesn't-fit card lets in the files that card named, not one left out as
// not an upgrade, nor audio that isn't wanted.
func (o Options) settled(code string) bool {
	return slices.Contains(o.Answered, code)
}

// with is o with the answers the download carries (downloads.Answered)
// added, and DeleteOld when the recycle card's answer is among them.
func (o Options) with(carried []string) Options {
	answered := slices.Clone(carried)
	for _, c := range o.Answered {
		answered = downloads.WithAnswer(answered, c)
	}
	o.Answered = answered
	o.DeleteOld = o.DeleteOld || o.settled(CodeRecycleFailed)
	return o
}

// grabbedQuality is the grabbed release's quality, as the decision judged
// it (Unknown when nothing was grabbed: an import by hand).
func grabbedQuality(d decision.Decision) parser.QualityResult {
	return parser.QualityResult{Quality: d.Quality, Revision: d.Revision}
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
// file it now has (another import may have come first). group is the
// release's group (releaseGroup): a repack replaces only its own group's.
// guessed: none of the download's names gives its source, so a 2160p ranks
// as the engine ranked it, below a named Bluray-1080p (v0.4.5). Nothing is
// an upgrade over a file a person keeps as it is: that is held on its own
// card, which only Replace anyway on it settles (not Replace anyway on a
// not-upgrade card the download had before).
func notUpgrade(dctx *decision.Context, existing *decision.ExistingFile, q parser.QualityResult, score int, group string, guessed bool, files []FileInfo,
	o Options) *Blocked {
	if existing == nil || (existing.Kept && o.settled(CodeKeptFile)) {
		return nil
	}
	propers := dctx.Settings.PropersAndRepacks
	if decision.IsUpgradeOf(dctx.Profile, existing, q.Quality.ID, guessed, score, q.Revision, group, false, propers) {
		return nil
	}
	if existing.Kept {
		return keptHold(files)
	}
	if o.settled(CodeNotUpgrade) {
		return nil
	}
	have, _ := quality.ByID(existing.QualityID)
	return &Blocked{Code: CodeNotUpgrade, Title: "Import blocked: not an upgrade any more",
		Detail:  notUpgradeDetail(have.Name, existing, q, score, group, propers),
		Files:   files,
		Choices: []Choice{{Action: "remove", Label: "Remove download", Primary: true}, {Action: "import_anyway", Label: "Replace anyway"}}}
}

// filmChecks are a film import's checks before anything moves: it is still
// an upgrade over the file it has (never over one a person keeps), or a
// replace over a file that still doesn't fit (fitreplace.go); and the new
// file fits. It returns what a replace goes over and why a file that goes
// in anyway is kept.
func (im *Importer) filmChecks(ctx context.Context, dctx *decision.Context, film dbgen.Film, item decision.Item, d dbgen.Download,
	q parser.QualityResult, score int, group string, langs []string, video FileInfo, grabbed decision.Decision, files []FileInfo,
	o Options) (*replaceOver, []decision.Misfit, *Blocked) {
	over := im.overMisfit(ctx, grabbed, film.FileID)
	if over == nil {
		guessed := !sourceNamed(false, filepath.Base(video.Name), d.Title, grabbed.Candidate.Title)
		if held := notUpgrade(dctx, item.Existing, q, score, group, guessed, files, o); held != nil {
			return nil, nil, held
		}
	}
	keep, hold := im.judge(ctx, dctx, item, grabFacts(item, d.Title, grabbed, langs, q.Quality, video), video.Name, grabbed, o, 0)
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
