package library

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/decision"
)

// Replacing files that don't fit with a copy that does: what a person said
// about them, and the record of the files that came in by a replace.

// Misfit is a file that doesn't fit, with its title and what has been done
// about it, as the Needs you card reads it.
type Misfit struct {
	FileID int64
	Kind   string // film | episode
	// FilmID is the film's id; SeriesID the series' (for an episode).
	FilmID, SeriesID int64
	// ProfileID is the title's profile.
	ProfileID int64
	Title     string // "Northlight (2024)", "Undertow"
	Monitored bool
	Size      int64
	Release   string
	QualityID int
	Fit       FileFit
	// AskedAt: when a Needs you card named it (0: not yet).
	AskedAt int64
}

// Misfits lists every file that doesn't fit, the longest flagged first.
func (p *Profiles) Misfits(ctx context.Context) ([]Misfit, error) {
	rows, err := p.DB.Q.ListMisfitDetails(ctx)
	if err != nil {
		return nil, fmt.Errorf("list the files that don't fit: %w", err)
	}
	out := make([]Misfit, 0, len(rows))
	for _, r := range rows {
		m := Misfit{FileID: r.FileID, Kind: r.Kind, Title: yearTitle(r.Title, r.Year), Monitored: r.Monitored != 0, Size: r.Size,
			Release: r.SceneName, QualityID: int(r.QualityID), AskedAt: r.AskedAt, ProfileID: r.ProfileID,
			Fit: fileFitOf(r.ReasonsJson, r.CheckedAt, r.Kept, r.SearchedAt, r.SearchNote)}
		if r.Kind == "episode" {
			m.SeriesID, m.Title = r.ItemID, r.Title
		} else {
			m.FilmID = r.FilmID
		}
		out = append(out, m)
	}
	return out, nil
}

// SetKept keeps files as they are (or stops keeping them): a kept file is
// never replaced, and is still kept should it stop fitting. It returns how
// many changed.
func (p *Profiles) SetKept(ctx context.Context, fileIDs []int64, kept bool) (int64, error) {
	var n int64
	now := p.Clock.Now().UnixMilli()
	for _, id := range fileIDs {
		var c int64
		var err error
		if kept {
			c, err = p.DB.Q.KeepMisfitFile(ctx, dbgen.KeepMisfitFileParams{FileID: id, CheckedAt: now})
		} else {
			c, err = p.DB.Q.UnkeepMisfitFile(ctx, id)
		}
		if err != nil {
			return n, fmt.Errorf("keep the file as it is: %w", err)
		}
		n += c
	}
	return n, nil
}

// MarkAsked records that a card named the files ("Not now" keeps them off
// it while their reasons stand).
func (p *Profiles) MarkAsked(ctx context.Context, fileIDs []int64) error {
	now := p.Clock.Now().UnixMilli()
	for _, id := range fileIDs {
		if _, err := p.DB.Q.SetMisfitAsked(ctx, dbgen.SetMisfitAskedParams{FileID: id, AskedAt: now}); err != nil {
			return fmt.Errorf("record the card's answer: %w", err)
		}
	}
	return nil
}

// Replaced is the last file that came in by a replace for a film or an
// episode: when, and what it replaced.
type Replaced struct {
	FileID      int64             `json:"fileId"`
	At          int64             `json:"at"`
	FromRelease string            `json:"fromRelease"`
	FromReasons []decision.Misfit `json:"fromReasons"`
}

// LatestReplaced is the last replace for a film or an episode (nil: none).
func (p *Profiles) LatestReplaced(ctx context.Context, kind string, id int64) (*Replaced, error) {
	r, err := p.DB.Q.LatestFitReplaced(ctx, dbgen.LatestFitReplacedParams{ItemKind: kind, ItemID: id})
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read the last replace: %w", err)
	}
	out := &Replaced{At: r.ReplacedAt, FromRelease: r.FromRelease, FromReasons: []decision.Misfit{}}
	if r.FileID != nil {
		out.FileID = *r.FileID // 0: the file is gone
	}
	_ = json.Unmarshal([]byte(r.FromReasonsJson), &out.FromReasons)
	return out, nil
}

// RecordReplaced writes, with the import, that a file came in by a replace
// of one that didn't fit (kind film or episode).
func RecordReplaced(ctx context.Context, q *dbgen.Queries, fileID int64, kind string, itemID, now int64, fromRelease string, reasons []decision.Misfit) error {
	rj, _ := json.Marshal(reasons)
	if err := q.AddFitReplaced(ctx, dbgen.AddFitReplacedParams{FileID: &fileID, ItemKind: kind, ItemID: itemID, ReplacedAt: now,
		FromRelease: fromRelease, FromReasonsJson: string(rj)}); err != nil {
		return fmt.Errorf("record the replace: %w", err)
	}
	return nil
}

// KeepTitle keeps a film's file, or a series' episode files, that don't fit
// their profile as they are, or should they stop fitting: a person added
// them (Found on disk), so they chose them. One that doesn't fit is still
// listed as not fitting.
func (p *Profiles) KeepTitle(ctx context.Context, kind string, id int64) error {
	if _, err := p.CheckTitle(ctx, kind, id); err != nil {
		return err
	}
	var ids []int64
	if kind == "film" {
		f, err := p.DB.Q.GetFilm(ctx, id)
		if err != nil || f.FileID == nil {
			return notFound(err)
		}
		ids = append(ids, *f.FileID)
	} else {
		eps, err := p.DB.Q.ListEpisodes(ctx, id)
		if err != nil {
			return err
		}
		for _, e := range eps {
			if e.FileID != nil {
				ids = append(ids, *e.FileID)
			}
		}
	}
	_, err := p.SetKept(ctx, ids, true)
	return err
}
