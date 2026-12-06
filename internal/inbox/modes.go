package inbox

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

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

// Pick is the match to file a unit as: a guess's release group and artist
// (its groupMbid and artistMbid), as the owner saw it, found again in a
// fresh look-up wherever MusicBrainz puts it now. Empty: the look's best
// guess. Sure (automatic filing, and "File all sure"): only while the
// fresh look-up is still sure, with that guess still its best.
type Pick struct {
	GroupMBID  string `json:"groupMbid,omitempty"`
	ArtistMBID string `json:"artistMbid,omitempty"`
	Sure       bool   `json:"sure,omitempty"`
}

// pinned is the guess a filing is to file, as the owner saw it: the one
// picked, by its release group and artist, or the look's best.
func pinned(row dbgen.MusicInbox, pick Pick) (Guess, bool) {
	var shown []Guess
	_ = json.Unmarshal([]byte(row.GuessesJson), &shown)
	if pick.GroupMBID == "" {
		if len(shown) == 0 {
			return Guess{}, false
		}
		return shown[0], true
	}
	for _, g := range shown {
		if strings.EqualFold(g.GroupMBID, pick.GroupMBID) && strings.EqualFold(g.ArtistMBID, pick.ArtistMBID) {
			return g, true
		}
	}
	return Guess{GroupMBID: pick.GroupMBID, ArtistMBID: pick.ArtistMBID}, true
}

// picked finds the guess to file in a fresh look-up: the one pinned (the
// pick, or the look's best), wherever MusicBrainz puts it now; with
// pick.Sure, only while the look-up is still sure with it as its best.
// Otherwise it says why, for the owner to settle.
func picked(row dbgen.MusicInbox, pick Pick, v Verdict) (Guess, *Problem) {
	pin, ok := pinned(row, pick)
	if !ok {
		return Guess{}, &Problem{422, "No match to file it as", "It has no match to file it as.", "Tag its files with their artist and album, so the next look can identify it, or Ignore it."}
	}
	at := -1
	for i, g := range v.Guesses {
		if strings.EqualFold(g.GroupMBID, pin.GroupMBID) && strings.EqualFold(g.ArtistMBID, pin.ArtistMBID) {
			at = i
			break
		}
	}
	if at < 0 {
		what := "That match"
		if pin.Album != "" {
			what = pin.Album + " by " + pin.Artist
		}
		return Guess{}, &Problem{409, "Not a match now", what + " isn't a match for it now, as MusicBrainz answers.", "Pick another of its matches, or Ignore it."}
	}
	if pick.Sure && (v.State != StateSure || at != 0) {
		return Guess{}, &Problem{409, "Not sure now", "It isn't sure now: " + strings.TrimSpace(v.Note), "Pick a match, or file it as it is."}
	}
	return v.Guesses[at], nil
}

// needsYou lets a claimed unit go after a refusal only the owner can
// settle: a sure one becomes unsure, saying why, so Automatic doesn't try
// it again at every look, and it waits in Needs you.
func (s *Service) needsYou(ctx context.Context, row dbgen.MusicInbox, p *Problem) (Filed, error) {
	state, note := row.State, row.Note
	if state == StateSure {
		state, note = StateUnsure, "Not filed: "+p.Detail
	}
	s.unclaim(ctx, row, state, note)
	return Filed{}, p
}

// FileArgs are FileJob's: the unit and the match picked.
type FileArgs struct {
	ID int64 `json:"id"`
	Pick
}

// OffProblem is a filing asked for while the inbox is off: Undo and
// Ignore still work.
func OffProblem() *Problem {
	return &Problem{409, "The music inbox is off", "Filing from the music inbox is switched off.",
		"Switch it to Ask me or Automatic in Settings › Files and naming, then file it."}
}

// FileSure files every sure album in the inbox, one at a time, each looked
// up again first and filed only while it is still sure of the same match.
// One that can't be filed now stays, saying why. auto: Automatic's, after
// a look, which stops once the mode isn't Automatic any more.
func (s *Service) FileSure(ctx context.Context, auto bool, progress func(done, total int, name string)) (filed, left int, err error) {
	rows, err := s.DB.Q.ListInboxInState(ctx, StateSure)
	if err != nil {
		return 0, 0, fmt.Errorf("list the sure albums: %w", err)
	}
	for i, r := range rows {
		if ctx.Err() != nil {
			return filed, left, ctx.Err()
		}
		// The owner may switch it while this runs: read before each album.
		switch mode := s.Mode(ctx); {
		case auto && mode != Automatic:
			return filed, left, nil
		case mode == Off:
			return filed, left, OffProblem()
		}
		if progress != nil {
			progress(i, len(rows), r.Name)
		}
		if _, err := s.File(ctx, r.ID, Pick{Sure: true}); err != nil {
			if ctx.Err() != nil {
				return filed, left, ctx.Err()
			}
			// One album's trouble is its own: it stays, saying why (a
			// refusal), or is tried again next time; the rest go on.
			left++
			var p *Problem
			if errors.As(err, &p) {
				s.Log.Info("music inbox: a sure album wasn't filed", "name", r.Name, "why", p.Error())
			} else {
				s.Log.Warn("music inbox: a sure album couldn't be filed", "name", r.Name, "err", err)
			}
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
		return Item{}, &Problem{404, "Not in the inbox", "That album isn't in the music inbox (any more).", "Reload the music inbox."}
	}
	filedOrBusy := &Problem{409, "Filed", "It is filed, being filed or being undone.", "Undo it first, or wait a moment."}
	if row.State == StateFiling || row.State == StateFiled || row.State == StateUndoing {
		return Item{}, filedOrBusy
	}
	if row.State == StateFailed {
		// Its journal is how the next start finds the files that aren't
		// where they should be: it isn't let go of.
		return Item{}, &Problem{409, "Files aren't back yet", "Some of its files couldn't be put back, and its note says where they are; they are put back at the next start.",
			"Move them back yourself, or restart StayArrwhile; then ignore it if you want."}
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
// me the sure ones too (file them). Off, only the failed ones: their files
// are out of place whatever the mode.
func (s *Service) NeedsYou(ctx context.Context) (int, string) {
	mode := s.Mode(ctx)
	rows, err := s.DB.Q.ListInbox(ctx)
	if err != nil {
		return 0, ""
	}
	n, first := 0, ""
	for _, r := range rows {
		switch r.State {
		case StateFailed:
		case StateUnsure, StateUnknown, StateHad:
			if mode == Off {
				continue
			}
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
			return jobs.Permanent(p.withFix())
		}
		if err != nil {
			return err
		}
		r.Progress(ctx, 1, f.Summary)
		return nil
	}})
	q.Register(jobs.Kind{Name: FileSureJob, Label: "File the sure albums from the music inbox", Pool: "metadata", Handler: func(ctx context.Context, r *jobs.Run) error {
		filed, left, err := s.FileSure(ctx, false, func(done, total int, name string) {
			r.Progress(ctx, float64(done)/float64(max(total, 1)), fmt.Sprintf("Filing %d of %d · %s", done+1, total, name))
		})
		var p *Problem
		if errors.As(err, &p) {
			return jobs.Permanent(p.withFix()) // switched off: it needs the owner, not time
		}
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

// cantFileFix is what to do about a unit whose state can't be filed.
func cantFileFix(state string) string {
	switch state {
	case StateNew, StateWaiting:
		return "It's looked at at the next look; file it then."
	case StateUnknown:
		return "Tag its files with their artist and album, so the next look can identify it, or Ignore it."
	case StateHad:
		return "Ignore it, or delete it yourself."
	case StateIgnored:
		return "Bring it back first."
	case StateFailed:
		return "Its note says where its files are; they are put right first."
	default:
		return "Reload the music inbox."
	}
}

// withFix is the refusal with what to do, for a job's line (Error leaves
// the fix out).
func (p *Problem) withFix() error {
	return errors.New(strings.TrimSpace(p.Title + ": " + p.Detail + " " + p.Fix))
}
