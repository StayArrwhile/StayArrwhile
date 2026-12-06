// Package inbox is the music inbox (public issue #93): drop unsorted music
// into a music root folder's inbox (by default <root>/_inbox), and it comes
// out sorted into Artist/Album folders, named by the library's music
// pattern, asking only when it isn't sure.
//
// This part looks and plans; it writes nothing to disk (but for putting
// right what a failed filing or Undo left out of place). A look lists the
// inbox's albums (units.go), identifies each by its tags and MusicBrainz
// (identify.go) and plans where each file would go (plan.go). Filing, the
// only step that moves files, is its own part. Until all of it is in
// place, the inbox is switched off unless STAYARR_MUSIC_INBOX=1.
package inbox

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/audio"
	"github.com/stayarrwhile/stayarrwhile/internal/clock"
	"github.com/stayarrwhile/stayarrwhile/internal/db"
	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/events"
	"github.com/stayarrwhile/stayarrwhile/internal/itemlock"
	"github.com/stayarrwhile/stayarrwhile/internal/jobs"
	"github.com/stayarrwhile/stayarrwhile/internal/library"
	"github.com/stayarrwhile/stayarrwhile/internal/metadata/musicbrainz"
	"github.com/stayarrwhile/stayarrwhile/internal/settings"
)

// DefaultFolder is the inbox's name in each music root folder.
const DefaultFolder = "_inbox"

// LookJob is "Look now": the inboxes read, their new albums identified.
const LookJob = "music_inbox_look"

// EventChanged tells the pages the inbox changed.
const EventChanged = "inbox.changed"

// Service reads the inboxes.
type Service struct {
	DB       *db.DB
	Clock    clock.Clock
	Log      *slog.Logger
	Bus      *events.Bus
	Settings *settings.Store
	MB       *musicbrainz.Client
	Audio    audio.Reader
	// Busy names a download client's item whose files are at a path,
	// inside it or around it (nil: none is asked). An error means the
	// client didn't say, and the unit waits.
	Busy func(ctx context.Context, path string) (string, error)
	// Folder is the inbox's name in each music root (DefaultFolder if "").
	Folder string

	// Filing (file.go): the library's music, the app's one turn per title,
	// the artist's refresh that joins filed files to their tracks, and the
	// file work (tests swap it).
	Music         *library.Music
	Items         *itemlock.Locks
	RefreshArtist func(ctx context.Context, artistID int64)
	Disk          Disk
	TurnWait      time.Duration // how long filing waits for the album's turn (0: TurnWait)

	mu       sync.Mutex
	closed   bool           // stopping: no new filing or Undo
	inflight sync.WaitGroup // filings and Undos under way (Close waits)
	active   map[int64]bool // units this server is filing or undoing now (working)
}

// Item is one unit as the API shows it.
type Item struct {
	ID           int64   `json:"id"`
	RootFolderID int64   `json:"rootFolderId"`
	Path         string  `json:"path"`
	Name         string  `json:"name"`
	Loose        bool    `json:"loose"`
	Files        int64   `json:"files"`
	Size         int64   `json:"size"`
	State        string  `json:"state"`
	Note         string  `json:"note"`
	Artist       string  `json:"artist"`
	Album        string  `json:"album"`
	Year         int64   `json:"year"`
	From         string  `json:"from"`
	Guesses      []Guess `json:"guesses"`
	Plan         *Plan   `json:"plan,omitempty"`
	FoundAt      int64   `json:"foundAt"`
	LookedAt     int64   `json:"lookedAt"`
}

func itemOf(r dbgen.MusicInbox) Item {
	it := Item{ID: r.ID, RootFolderID: r.RootFolderID, Path: r.Path, Name: r.Name, Loose: r.Loose != 0, Files: r.Files, Size: r.Size,
		State: r.State, Note: r.Note, Artist: r.Artist, Album: r.Album, Year: r.Year, From: r.FoundFrom, Guesses: []Guess{},
		FoundAt: r.FoundAt, LookedAt: r.LookedAt}
	_ = json.Unmarshal([]byte(r.GuessesJson), &it.Guesses)
	var p Plan
	if json.Unmarshal([]byte(r.PlanJson), &p) == nil && len(p.Moves) > 0 {
		it.Plan = &p
	}
	return it
}

// List is every unit in the inboxes.
func (s *Service) List(ctx context.Context) ([]Item, error) {
	rows, err := s.DB.Q.ListInbox(ctx)
	if err != nil {
		return nil, fmt.Errorf("list the music inbox: %w", err)
	}
	out := make([]Item, 0, len(rows))
	for _, r := range rows {
		out = append(out, itemOf(r))
	}
	return out, nil
}

// Summary is what a look did.
type Summary struct {
	Inboxes, Units, Looked, Sure, Unsure, Unknown, Waiting int
}

func (s *Service) folder() string {
	if f := strings.TrimSpace(s.Folder); f != "" {
		return f
	}
	return DefaultFolder
}

// InboxOf is a music root folder's inbox.
func (s *Service) InboxOf(rootPath string) string {
	return filepath.Join(filepath.FromSlash(rootPath), s.folder())
}

// Look reads every music root's inbox, records what it holds, and
// identifies each album it hasn't looked at since its files last changed.
// It writes nothing on disk but for one thing, first: it puts right what a
// failed filing or Undo couldn't (putRightFailed), each in its album's
// turn, so a share that came back isn't waited on until the next start.
func (s *Service) Look(ctx context.Context, progress func(done, total int, name string)) (Summary, error) {
	d := s.Disk.orDefaults()
	s.putRightStale(ctx, d)
	s.putRightFailed(ctx, d, "at this look")
	var sum Summary
	roots, err := s.DB.Q.ListRootFolders(ctx)
	if err != nil {
		return sum, fmt.Errorf("list root folders: %w", err)
	}
	mm, err := s.Settings.MediaManagement(ctx)
	if err != nil {
		return sum, err
	}
	id := &Identifier{MB: s.MB, Reader: s.Audio, Owned: s.owned}
	for _, root := range roots {
		if root.Kind != "music" {
			continue
		}
		inbox := s.InboxOf(root.Path)
		// Taken before the listing: a unit touched from here on (an Undo
		// that finishes while this look runs) is never forgotten by it.
		start := s.Clock.Now().UnixMilli()
		units, complete, err := UnitsRead(ctx, inbox, s.Audio)
		if err != nil {
			s.Log.Warn("music inbox: read it", "inbox", inbox, "err", err)
			continue // unreachable: keep what was found there
		}
		sum.Inboxes++
		lib := Library{Root: filepath.FromSlash(root.Path), Inbox: inbox, MM: mm, ArtistPath: s.artistPath(ctx)}
		for i, u := range units {
			if ctx.Err() != nil {
				return sum, ctx.Err()
			}
			sum.Units++
			if progress != nil {
				progress(i, len(units), u.Name)
			}
			if err := s.lookAt(ctx, root, u, id, lib, &sum); err != nil {
				return sum, err
			}
		}
		// What's gone is forgotten only when the inbox itself is there and
		// every folder in it could be read: a missing one is a share not
		// mounted yet as often as an empty inbox, an unreadable folder may
		// still hold its album, and forgetting would lose what the owner
		// ignored or undid.
		if st, err := os.Stat(inbox); err != nil || !st.IsDir() || !complete {
			if !complete {
				s.Log.Warn("music inbox: a folder in it couldn't be read, so nothing is forgotten this time", "inbox", inbox)
			}
			continue
		}
		s.keepUndoneWithoutKey(ctx, root.ID)
		if _, err := s.DB.Q.DeleteInboxNotSeen(ctx, dbgen.DeleteInboxNotSeenParams{RootFolderID: root.ID, Before: start}); err != nil {
			s.Log.Warn("music inbox: forget what's gone", "inbox", inbox, "err", err)
		}
	}
	if s.Bus != nil {
		s.Bus.Publish(EventChanged, events.Admins, sum)
	}
	return sum, nil
}

func (s *Service) changed() {
	if s.Bus != nil {
		s.Bus.Publish(EventChanged, events.Admins, map[string]any{})
	}
}

// lookAt records one unit and, when it's new or its files changed,
// identifies and plans it. What it finds is written only while the unit
// is still new or waiting: one the owner ignored meanwhile stays ignored.
func (s *Service) lookAt(ctx context.Context, root dbgen.RootFolder, u Unit, id *Identifier, lib Library, sum *Summary) error {
	now := s.Clock.Now()
	row, err := s.DB.Q.UpsertInboxUnit(ctx, dbgen.UpsertInboxUnitParams{RootFolderID: root.ID, UnitKey: u.Key, Path: filepath.ToSlash(u.Path),
		Name: u.Name, Loose: b2i(u.Loose), Files: int64(len(u.Files)), Size: u.Size, Stamp: u.Stamp, Now: now.UnixMilli()})
	if err != nil {
		return fmt.Errorf("record %s: %w", u.Name, err)
	}
	if row.State != StateNew && row.State != StateWaiting {
		return nil // looked at already, and unchanged since
	}
	if why := s.stillBusy(ctx, u, now); why != "" {
		sum.Waiting++
		_, err := s.DB.Q.SetInboxStateIf(ctx, dbgen.SetInboxStateIfParams{ID: row.ID, State: StateWaiting, Note: why, Was: row.State})
		return err
	}
	v, af, err := id.Identify(ctx, u)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		// MusicBrainz didn't answer: the unit is looked at next time.
		s.Log.Warn("music inbox: identify", "name", u.Name, "err", err)
		_, err := s.DB.Q.SetInboxStateIf(ctx, dbgen.SetInboxStateIfParams{ID: row.ID, State: StateNew,
			Note: "MusicBrainz didn't answer; it's looked up again at the next look.", Was: row.State})
		return err
	}
	sum.Looked++
	plan := []byte("{}")
	if len(v.Guesses) > 0 && (v.State == StateSure || v.State == StateUnsure) {
		p := PlanFor(lib, v.Guesses[0], af)
		if v.State == StateSure && len(p.Problems) > 0 {
			v.State, v.Note = StateUnsure, v.Note+" It can't be filed as planned: "+strings.Join(p.Problems, " ")
		}
		plan, _ = json.Marshal(p)
	}
	if len(af.Problems) > 0 {
		v.Note += fmt.Sprintf(" %d %s couldn't be read and stay in the inbox: %s.", len(af.Problems), plural(len(af.Problems), "file", "files"),
			strings.Join(af.Problems, "; "))
	}
	guesses, _ := json.Marshal(v.Guesses)
	n, err := s.DB.Q.SetInboxVerdict(ctx, dbgen.SetInboxVerdictParams{ID: row.ID, State: v.State, Note: strings.TrimSpace(v.Note), Artist: v.Artist,
		Album: v.Album, Year: int64(v.Year), FoundFrom: v.From, GuessesJson: string(guesses), PlanJson: string(plan), Now: now.UnixMilli()})
	if err != nil || n == 0 {
		return err // n == 0: the owner changed it meanwhile (ignored it), and their word holds
	}
	switch v.State {
	case StateSure:
		sum.Sure++
	case StateUnsure:
		sum.Unsure++
	case StateUnknown:
		sum.Unknown++
	}
	return nil
}

// stillBusy says why a unit isn't looked at yet: changed lately, or a
// download client has it.
func (s *Service) stillBusy(ctx context.Context, u Unit, now time.Time) string {
	// A date well ahead of this clock is the share's clock, not a write
	// going on now.
	if age := now.Sub(u.Newest); age < QuietFor && age > -QuietFor {
		mins := max(int(age.Minutes()), 0)
		return fmt.Sprintf("Still being written: a file changed %d %s ago. It's looked at once it has been left alone for %d minutes.",
			mins, plural(mins, "minute", "minutes"), int(QuietFor.Minutes()))
	}
	if s.Busy != nil {
		who, err := s.Busy(ctx, u.Path)
		switch {
		case err != nil:
			return "A download client didn't say whether it is using these files; it's looked at again next time."
		case who != "":
			return fmt.Sprintf("A download client is using these files (%s); it's looked at once it has finished with them.", who)
		}
	}
	return ""
}

// owned says whether the library has an album's files already.
func (s *Service) owned(ctx context.Context, groupMBID string) (bool, string) {
	if groupMBID == "" {
		return false, ""
	}
	al, err := s.DB.Q.GetAlbumByMBID(ctx, groupMBID)
	if err != nil {
		return false, ""
	}
	return s.albumHas(ctx, al.ID)
}

// artistPath finds a library artist's folder by MusicBrainz id.
func (s *Service) artistPath(ctx context.Context) func(string) (string, bool) {
	return func(mbid string) (string, bool) {
		if mbid == "" {
			return "", false
		}
		ar, err := s.DB.Q.GetArtistByMBID(ctx, mbid)
		if err != nil {
			return "", false
		}
		return ar.Path, true
	}
}

// Register adds the look's job and the filing jobs. In Automatic a look
// files the sure albums after it, each looked up again first.
func (s *Service) Register(q *jobs.Queue) {
	// MusicBrainz's pace: with the metadata work.
	q.Register(jobs.Kind{Name: LookJob, Label: "Look in the music inbox", Pool: "metadata", Handler: func(ctx context.Context, r *jobs.Run) error {
		mode := s.Mode(ctx)
		if mode == Off {
			r.Progress(ctx, 1, "The music inbox is off (Files and naming)")
			return nil
		}
		r.Progress(ctx, 0.05, "Reading the music inbox")
		sum, err := s.Look(ctx, func(done, total int, name string) {
			r.Progress(ctx, float64(done)/float64(max(total, 1)), fmt.Sprintf("Looking at %d of %d · %s", done+1, total, name))
		})
		if err != nil {
			return err
		}
		line := sum.line()
		// The mode again: the owner may have switched it during the look
		// (FileSure reads it again before each album too).
		if s.Mode(ctx) == Automatic {
			filed, left, err := s.FileSure(ctx, true, func(done, total int, name string) {
				r.Progress(ctx, 0.99, fmt.Sprintf("Filing %d of %d · %s", done+1, total, name))
			})
			if err != nil {
				return err
			}
			if filed > 0 {
				line += fmt.Sprintf(" · %d filed", filed)
			}
			if left > 0 {
				line += fmt.Sprintf(" · %d sure but not filed now", left)
			}
		}
		r.Progress(ctx, 1, line)
		return nil
	}})
	s.registerFiling(q)
}

// QueueLook asks for a look, as the disk scan does when the inbox is on.
func (s *Service) QueueLook(ctx context.Context, q *jobs.Queue, trigger string) {
	if s.Mode(ctx) == Off {
		return
	}
	if _, _, err := q.Enqueue(ctx, LookJob, map[string]any{}, jobs.EnqueueOptions{Trigger: trigger}); err != nil {
		s.Log.Warn("music inbox: queue a look", "err", err)
	}
}

func (sum Summary) line() string {
	if sum.Inboxes == 0 {
		return "No music inbox to read"
	}
	out := fmt.Sprintf("%d %s in the inbox · %d looked up", sum.Units, plural(sum.Units, "album", "albums"), sum.Looked)
	for _, p := range []struct {
		n    int
		what string
	}{{sum.Sure, "sure"}, {sum.Unsure, "unsure"}, {sum.Unknown, "not identified"}, {sum.Waiting, "waiting"}} {
		if p.n > 0 {
			out += fmt.Sprintf(" · %d %s", p.n, p.what)
		}
	}
	return out
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

func b2i(b bool) int64 {
	if b {
		return 1
	}
	return 0
}

// keepUndoneWithoutKey counts as seen an undone unit that couldn't take
// its folder's key back (a unit being filed, or failed, held it: it keeps
// its filed key, which no look lists), while its folder is there.
func (s *Service) keepUndoneWithoutKey(ctx context.Context, rootID int64) {
	rows, err := s.DB.Q.ListInbox(ctx)
	if err != nil {
		return
	}
	for _, r := range rows {
		if r.RootFolderID != rootID || !strings.HasPrefix(r.UnitKey, "filed:") {
			continue
		}
		switch r.State {
		case StateFiling, StateFiled, StateUndoing, StateFailed:
			continue // kept by their state
		}
		if st, err := os.Stat(filepath.FromSlash(r.Path)); err == nil && st.IsDir() {
			s.seen(ctx, r.ID)
		}
	}
}
