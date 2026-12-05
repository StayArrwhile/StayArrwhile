package inbox

import (
	"context"
	"errors"
	"fmt"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/jobs"
)

// The inbox's modes, as every automation here: Off (the default: the inbox
// isn't read), Ask me (albums are identified and planned, and filed when
// the owner says), Automatic (sure albums are filed by themselves after
// each look; the rest wait in Needs you). Each keeps the manual path:
// file, pick a match, ignore, look again, undo.
const (
	Off       = "off"
	Ask       = "ask"
	Automatic = "automatic"
)

// Jobs: one album filed, and every sure one.
const (
	FileJob     = "music_inbox_file"
	FileSureJob = "music_inbox_file_sure"
)

// Mode is the inbox's mode ("" reads as Off).
func (s *Service) Mode(ctx context.Context) string {
	mm, err := s.Settings.MediaManagement(ctx)
	if err != nil || mm.MusicInbox == "" {
		return Off
	}
	return mm.MusicInbox
}

// FileArgs are FileJob's: the unit and the guess picked (0, the best).
type FileArgs struct {
	ID   int64 `json:"id"`
	Pick int   `json:"pick"`
}

// FileSure files every sure album in the inbox, one at a time, each looked
// up again first. One that can't be filed now stays, saying why.
func (s *Service) FileSure(ctx context.Context, progress func(done, total int, name string)) (filed, left int, err error) {
	rows, err := s.DB.Q.ListInboxInState(ctx, StateSure)
	if err != nil {
		return 0, 0, fmt.Errorf("list the sure albums: %w", err)
	}
	for i, r := range rows {
		if ctx.Err() != nil {
			return filed, left, ctx.Err()
		}
		if progress != nil {
			progress(i, len(rows), r.Name)
		}
		if _, err := s.File(ctx, r.ID, 0); err != nil {
			var p *Problem
			if !errors.As(err, &p) {
				return filed, left, err
			}
			left++
			s.Log.Info("music inbox: a sure album wasn't filed", "name", r.Name, "why", p.Error())
			continue
		}
		filed++
	}
	return filed, left, nil
}

// Ignore leaves an album in the inbox, never filed or looked up again;
// ignore false brings it back to be looked at.
func (s *Service) Ignore(ctx context.Context, id int64, ignore bool) (Item, error) {
	row, err := s.DB.Q.GetInboxUnit(ctx, id)
	if err != nil {
		return Item{}, &Problem{404, "Not in the inbox", "That album isn't in the music inbox (any more).", "Look again."}
	}
	filedOrBusy := &Problem{409, "Filed", "It is filed, being filed or being undone.", "Undo it first, or wait a moment."}
	if row.State == StateFiling || row.State == StateFiled || row.State == StateUndoing {
		return Item{}, filedOrBusy
	}
	state, note := StateIgnored, "Ignored: it stays in the inbox, and isn't filed or looked up."
	if !ignore {
		state, note = StateNew, "Brought back: it's looked at at the next look."
	}
	// Only while it is still as read: a filing that claimed it meanwhile
	// is never turned into "ignored".
	n, err := s.DB.Q.SetInboxStateIf(ctx, dbgen.SetInboxStateIfParams{ID: id, State: state, Note: note, Was: row.State})
	if err != nil {
		return Item{}, err
	}
	if n == 0 {
		return Item{}, filedOrBusy
	}
	row.State, row.Note = state, note
	s.changed()
	return itemOf(row), nil
}

// NeedsYou counts the albums waiting for the owner, and names the first:
// unsure (pick a match), not identified, already had, failed, and in Ask
// me the sure ones too (file them).
func (s *Service) NeedsYou(ctx context.Context) (int, string) {
	mode := s.Mode(ctx)
	if mode == Off {
		return 0, ""
	}
	rows, err := s.DB.Q.ListInbox(ctx)
	if err != nil {
		return 0, ""
	}
	n, first := 0, ""
	for _, r := range rows {
		switch r.State {
		case StateUnsure, StateUnknown, StateHad, StateFailed:
		case StateSure:
			if mode != Ask {
				continue
			}
		default:
			continue
		}
		if n == 0 {
			first = r.Name
		}
		n++
	}
	return n, first
}

// registerFiling adds the filing jobs. A refusal (a *Problem) ends the job
// with its reason, without trying again: it needs the owner, not time.
func (s *Service) registerFiling(q *jobs.Queue) {
	q.Register(jobs.Kind{Name: FileJob, Label: "File from the music inbox", Pool: "metadata", Handler: func(ctx context.Context, r *jobs.Run) error {
		var a FileArgs
		if err := r.Args(&a); err != nil {
			return err
		}
		r.Progress(ctx, 0.1, "Looking it up again")
		f, err := s.File(ctx, a.ID, a.Pick)
		var p *Problem
		if errors.As(err, &p) {
			return jobs.Permanent(err)
		}
		if err != nil {
			return err
		}
		r.Progress(ctx, 1, f.Summary)
		return nil
	}})
	q.Register(jobs.Kind{Name: FileSureJob, Label: "File the sure albums from the music inbox", Pool: "metadata", Handler: func(ctx context.Context, r *jobs.Run) error {
		filed, left, err := s.FileSure(ctx, func(done, total int, name string) {
			r.Progress(ctx, float64(done)/float64(max(total, 1)), fmt.Sprintf("Filing %d of %d · %s", done+1, total, name))
		})
		if err != nil {
			return err
		}
		msg := fmt.Sprintf("Filed %d %s from the music inbox", filed, plural(filed, "album", "albums"))
		if left > 0 {
			msg += fmt.Sprintf(" · %d couldn't be filed now and stay, saying why", left)
		}
		r.Progress(ctx, 1, msg)
		return nil
	}})
}
