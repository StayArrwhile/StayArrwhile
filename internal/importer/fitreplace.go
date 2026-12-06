package importer

import (
	"context"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/decision"
	"github.com/stayarrwhile/stayarrwhile/internal/library"
)

// A replace grab's copy (decision.Decision.Replace) goes in over a file that
// doesn't fit its profile even when it is a lower quality, but only while
// that file still doesn't fit and nobody keeps it as it is: checked again
// here, as the import begins. Over a file that fits by now (the profile
// changed meanwhile), or one a person chose to keep while the copy was on
// its way, it is judged as any upgrade is. The copy itself must fit (the
// guard, fit.go).

// replaceOver is the file a replace's copy goes over, as it was.
type replaceOver struct {
	release string
	reasons []decision.Misfit
}

// overMisfit is the file a replace grab's copy goes over, when it still
// doesn't fit and isn't kept (nil: not a replace, it fits now, or it is
// kept).
func (im *Importer) overMisfit(ctx context.Context, grabbed decision.Decision, fileID *int64) *replaceOver {
	if !grabbed.Replace || fileID == nil || im.Profiles == nil {
		return nil
	}
	if _, err := im.Profiles.CheckFiles(ctx, *fileID, nil); err != nil {
		im.Log.Warn("check the file a replace goes over", "file_id", *fileID, "err", err)
		return nil
	}
	fit, err := im.Profiles.FileFit(ctx, *fileID)
	if err != nil || fit == nil || fit.Kept {
		return nil
	}
	mf, err := im.DB.Q.GetMediaFile(ctx, *fileID)
	if err != nil {
		return nil
	}
	return &replaceOver{release: library.FileTitle(mf.SceneName, mf.Path), reasons: fit.Reasons}
}

// seriesOvers are the files a replace grab's copies go over, by episode,
// for the episodes whose file still doesn't fit.
func (im *Importer) seriesOvers(ctx context.Context, grabbed decision.Decision, eps []dbgen.Episode) map[int64]*replaceOver {
	out := map[int64]*replaceOver{}
	if !grabbed.Replace {
		return out
	}
	byFile := map[int64]*replaceOver{}
	for _, e := range eps {
		if e.FileID == nil {
			continue
		}
		over, ok := byFile[*e.FileID]
		if !ok {
			over = im.overMisfit(ctx, grabbed, e.FileID)
			byFile[*e.FileID] = over
		}
		if over != nil {
			out[e.ID] = over
		}
	}
	return out
}

// allOver reports whether every episode a file holds is one a replace goes
// over (an episode with no file counts as one).
func allOver(eps []dbgen.Episode, overs map[int64]*replaceOver) bool {
	if len(overs) == 0 {
		return false
	}
	for _, e := range eps {
		if e.FileID != nil && overs[e.ID] == nil {
			return false
		}
	}
	return true
}

// fitRecords writes, with the import, a file that goes in kept as it is,
// and the record of a replace (which outlives the file).
func fitRecords(ctx context.Context, q *dbgen.Queries, fileID int64, kind string, itemID int64, keep []decision.Misfit, over *replaceOver, now int64) error {
	if err := keepMisfit(ctx, q, fileID, keep, now); err != nil {
		return err
	}
	if over == nil {
		return nil
	}
	return library.RecordReplaced(ctx, q, fileID, kind, itemID, now, over.release, over.reasons)
}

// firstOver is what the first of the episodes' replaced files was.
func firstOver(eps []dbgen.Episode, overs map[int64]*replaceOver) *replaceOver {
	for _, e := range eps {
		if o := overs[e.ID]; o != nil {
			return o
		}
	}
	return nil
}

// CodeKeptFile holds a replace's copy whose file a person chose to keep as
// it is while the copy was on its way. Only Replace anyway on this card
// lets the copy go over the kept file: an answer on any other card for the
// download leaves it.
const CodeKeptFile = "kept_file"

// keptHold is the card for it.
func keptHold(files []FileInfo) *Blocked {
	return &Blocked{Code: CodeKeptFile, Title: "Import blocked: you keep the file this was to replace",
		Detail: "You chose Keep this file while this copy was on its way, so it doesn't go in over it.", Files: files,
		Choices: []Choice{{Action: "remove", Label: "Remove download", Primary: true}, {Action: "import_anyway", Label: "Replace anyway"}}}
}

// keptOver reports whether a replace's copy would go over a file a person
// keeps as it is (whether it fits or not).
func (im *Importer) keptOver(ctx context.Context, grabbed decision.Decision, eps ...*int64) bool {
	if !grabbed.Replace {
		return false
	}
	for _, id := range eps {
		if id == nil {
			continue
		}
		if m, err := im.DB.Q.GetMisfit(ctx, *id); err == nil && m.Kept != 0 {
			return true
		}
	}
	return false
}

// fileIDsOf are the episodes' files.
func fileIDsOf(eps []dbgen.Episode) []*int64 {
	out := make([]*int64, 0, len(eps))
	for _, e := range eps {
		out = append(out, e.FileID)
	}
	return out
}
