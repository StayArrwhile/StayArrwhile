package inbox

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/audio"
	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/fsx"
	"github.com/stayarrwhile/stayarrwhile/internal/importer"
	"github.com/stayarrwhile/stayarrwhile/internal/library"
	"github.com/stayarrwhile/stayarrwhile/internal/parser"
	"github.com/stayarrwhile/stayarrwhile/internal/quality"
)

// Filing a unit is the only step of the inbox that writes on disk. Its
// rules, each held by a test (the app's inbox tests):
//
//   - One filing of a unit at a time: it is claimed ("filing") only while
//     it is still a match to file and its files are as the look read them.
//   - Nothing is ever overwritten. Each file goes to its new name with a
//     hard link, which refuses a name that is taken; where links aren't
//     allowed, or a link can't be told from a copy (it is taken back
//     first), with fsx.RenameNoReplace, which refuses too. Across disks
//     nothing moves: the unit waits, saying so. Only ordinary files are
//     filed, never a link to a file elsewhere.
//   - The original stays until the filing is verified and recorded: a
//     linked file keeps its inbox name until then, and a moved one is the
//     same bytes under its new name. A file is told from any other by its
//     size and modification time as it left, never by "same file" alone.
//   - A whole unit goes, or none of it: a failure puts back every file
//     placed so far and records nothing. A file that can't be put back
//     stays in the unit's journal, the unit "failed", its note saying
//     where each such file is, and the next start tries again; "nothing
//     was filed" is said only when it is so.
//   - Each file is in the unit's journal before it is touched, so a stop
//     part-way is put right at the next start (Recover).
//   - It works in the album's turn, as an import or a move does, with the
//     plan made again once the turn is held.
//   - Only a complete album is monitored, so a partial one never starts
//     downloads of the rest; an artist it adds follows nothing else.
//   - Afterwards only folders that held the unit's files, inside the inbox,
//     and now empty, are removed, deepest first; never the inbox itself.
//   - Undo puts the files back, for 30 days, if nothing has changed them.

// UndoFor is how long a filing can be undone.
const UndoFor = 30 * 24 * time.Hour

// TurnWait is how long filing waits for the album's turn.
const TurnWait = 30 * time.Second

// Disk is the file work filing does; tests swap parts of it.
type Disk struct {
	Link   func(from, to string) error // a hard link, refusing a taken name
	Move   func(from, to string) error // a move refusing a taken name (fsx.RenameNoReplace)
	Remove func(path string) error
	Lstat  func(path string) (fs.FileInfo, error) // a name's details, not what a link points to
}

func (d Disk) orDefaults() Disk {
	if d.Link == nil {
		d.Link = os.Link
	}
	if d.Move == nil {
		d.Move = fsx.RenameNoReplace
	}
	if d.Remove == nil {
		d.Remove = os.Remove
	}
	if d.Lstat == nil {
		d.Lstat = os.Lstat
	}
	return d
}

// infos is what the look read from each file (importer.AlbumFolder).
type infos interface {
	Info(path string) (audio.Info, bool)
}

// Placed is one file's filing, kept in the unit's journal and History.
type Placed struct {
	From string `json:"from"`
	To   string `json:"to"`
	How  string `json:"how"` // link | move ("" until it is placed)
	// Size and ModTime (Unix nanoseconds) are the file's as it left the
	// inbox: how it is told from any other file at either name.
	Size    int64 `json:"size"`
	ModTime int64 `json:"mtime"`
	// Removed: its inbox name is dealt with (a move; or a link whose inbox
	// name was removed, or is no longer the file).
	Removed     bool  `json:"removed,omitempty"`
	MediaFileID int64 `json:"mediaFileId,omitempty"`
	// Missing: how many times in a row putting a failed unit right found
	// it in neither place, with the music folder and the inbox there; it is
	// let go the second time.
	Missing int `json:"missing,omitempty"`
}

// is says whether a file is this one as it left: an ordinary file of the
// same size and modification time.
func (p Placed) is(fi fs.FileInfo) bool {
	return fi.Mode().IsRegular() && fi.Size() == p.Size && fi.ModTime().UnixNano() == p.ModTime
}

// Journal is what a filing did, for its recovery and its Undo.
type Journal struct {
	Plan
	UnitKey         string `json:"unitKey"` // the unit's key before it was filed
	ArtistID        int64  `json:"artistId"`
	AlbumID         int64  `json:"albumId"`
	ArtistAdded     bool   `json:"artistAdded"`
	MonitoredBefore bool   `json:"monitoredBefore"`
	Monitored       bool   `json:"monitored"`
	// Placing: files are being placed. Each is in Placed before it is
	// touched, so a stop from here on is put right from the journal.
	Placing          bool     `json:"placing"`
	Placed           []Placed `json:"placed"`
	MadeFolders      []string `json:"madeFolders"`
	FiledAt          int64    `json:"filedAt"`
	PreviousState    string   `json:"previousState"`
	PreviousNote     string   `json:"previousNote"`
	OriginalsRemoved bool     `json:"originalsRemoved"`
	// UndoFailed: an Undo failed part-way and couldn't file again every
	// file it had moved back; the unit is "failed", its records kept, and
	// the next start files them again. Otherwise a "failed" unit's Placed
	// are the files a filing couldn't put back.
	UndoFailed bool `json:"undoFailed,omitempty"`
}

// Filed is what a filing did, in a line.
type Filed struct {
	UnitID  int64  `json:"unitId"`
	Artist  string `json:"artist"`
	Album   string `json:"album"`
	Files   int    `json:"files"`
	Summary string `json:"summary"`
}

// Problem is a refusal in plain words, with what to do.
type Problem struct {
	Status int
	Title  string
	Detail string
	Fix    string
}

func (p *Problem) Error() string { return p.Title + ": " + p.Detail }

var errStopping = &Problem{503, "Stopping", "StayArrwhile is stopping, so nothing new is filed or undone.", "Try again once it has started."}

// File files a unit as the match picked (Pick), refusing while the inbox
// is off. It claims the unit first, then looks it up again, so it files
// what is there now, as MusicBrainz says now, and only as the match the
// owner saw.
func (s *Service) File(ctx context.Context, id int64, pick Pick) (Filed, error) {
	if !s.begin() {
		return Filed{}, errStopping
	}
	defer s.inflight.Done()
	if s.Mode(ctx) == Off {
		return Filed{}, OffProblem()
	}
	row, err := s.DB.Q.GetInboxUnit(ctx, id)
	if err != nil {
		return Filed{}, &Problem{404, "Not in the inbox", "That album isn't in the music inbox (any more).", "Reload the music inbox."}
	}
	switch row.State {
	case StateSure, StateUnsure:
	case StateFiling:
		return Filed{}, &Problem{409, "Being filed", "It is being filed right now.", "Wait a moment."}
	default:
		return Filed{}, &Problem{409, "Can't be filed", fmt.Sprintf("It is %s: %s", row.State, row.Note), cantFileFix(row.State)}
	}
	// Marked as this server's before the claim: a unit "filing" that isn't is one a
	// failed write left so, which a look puts right (putRightStale).
	if !s.working(row.ID, true) {
		return Filed{}, &Problem{409, "Being filed", "It is being filed right now.", "Wait a moment."}
	}
	defer s.working(row.ID, false)
	n, err := s.DB.Q.ClaimInboxFiling(ctx, dbgen.ClaimInboxFilingParams{ID: row.ID, Stamp: row.Stamp, Note: "Being filed"})
	if err != nil {
		return Filed{}, fmt.Errorf("claim it for filing: %w", err)
	}
	if n == 0 {
		return Filed{}, &Problem{409, "Being filed, or changed", "It is being filed right now, or it changed since it was read.", "Try again in a moment."}
	}
	return s.fileClaimed(ctx, row, pick)
}

// unclaim lets a claimed unit go, as it was or to be looked at again, while
// it is still "filing": nothing of it moved.
func (s *Service) unclaim(ctx context.Context, row dbgen.MusicInbox, state, note string) {
	if _, err := s.DB.Q.SetInboxStateIf(context.WithoutCancel(ctx), dbgen.SetInboxStateIfParams{ID: row.ID, State: state, Note: note, Was: StateFiling}); err != nil {
		s.Log.Warn("music inbox: let a unit go after a filing that didn't start", "name", row.Name, "err", err)
	}
	s.seen(ctx, row.ID)
	s.changed()
}

// fileClaimed checks the claimed unit again, then files it.
func (s *Service) fileClaimed(ctx context.Context, row dbgen.MusicInbox, pick Pick) (Filed, error) {
	asWas := func() { s.unclaim(ctx, row, row.State, row.Note) }
	root, err := s.DB.Q.GetRootFolder(ctx, row.RootFolderID)
	if err != nil {
		asWas()
		return Filed{}, fmt.Errorf("its root folder: %w", err)
	}
	u, ok, err := s.unitNow(ctx, root, row)
	if err != nil {
		asWas()
		return Filed{}, err
	}
	if !ok {
		s.unclaim(ctx, row, StateNew, "Its files changed since the look, so it is looked at again before anything is filed.")
		return Filed{}, &Problem{409, "Changed since the look", "Its files changed since it was looked at.", "Look again, then file it."}
	}
	mm, err := s.Settings.MediaManagement(ctx)
	if err != nil {
		asWas()
		return Filed{}, err
	}
	id2 := &Identifier{MB: s.MB, Reader: s.Audio, Owned: s.owned}
	v, af, err := id2.Identify(ctx, u)
	if err != nil {
		asWas()
		return Filed{}, &Problem{502, "MusicBrainz didn't answer", err.Error(), "Try again in a minute."}
	}
	if v.State == StateHad {
		s.unclaim(ctx, row, StateNew, v.Note)
		return Filed{}, &Problem{409, "In the library already", v.Note, "Ignore it."}
	}
	g, p := picked(row, pick, v)
	if p != nil {
		return s.needsYou(ctx, row, p)
	}
	lib := Library{Root: filepath.FromSlash(root.Path), Inbox: s.InboxOf(root.Path), MM: mm, ArtistPath: s.artistPath(ctx)}
	if plan := PlanFor(lib, g, af); len(plan.Problems) > 0 {
		return s.needsYou(ctx, row, &Problem{409, "Can't be filed as planned", strings.Join(plan.Problems, " "), "Move what's in the way, then try again."})
	}
	return s.file(ctx, root, row, g, lib, af)
}

// unitNow finds the unit in its inbox as it is now; ok is false when its
// files changed since the look (its stamp).
func (s *Service) unitNow(ctx context.Context, root dbgen.RootFolder, row dbgen.MusicInbox) (Unit, bool, error) {
	units, err := Units(ctx, s.InboxOf(root.Path), s.Audio)
	if err != nil {
		return Unit{}, false, err
	}
	for _, u := range units {
		if u.Key == row.UnitKey {
			return u, u.Stamp == row.Stamp, nil
		}
	}
	return Unit{}, false, nil
}

// file does the filing: the artist and album in the library, the album's
// turn, the plan again, the journal, the files, the check, the records,
// then the originals.
func (s *Service) file(ctx context.Context, root dbgen.RootFolder, row dbgen.MusicInbox, g Guess, lib Library, af *importer.AlbumFolder) (Filed, error) {
	// An artist added for the filing stays when it fails (as after an
	// Undo), following nothing: it is said.
	stays := ""
	// refuse: only the owner can settle it; later: it can be tried again.
	refuse := func(p *Problem) (Filed, error) {
		p.Detail += stays
		return s.needsYou(ctx, row, p)
	}
	later := func(p *Problem) error {
		p.Detail += stays
		s.unclaim(ctx, row, row.State, strings.TrimSpace(row.Note+stays))
		return p
	}
	// What the library refused: a 4xx is the owner's to settle (an artist
	// MusicBrainz no longer has, a folder that clashes), a 5xx can be tried
	// again.
	libraryRefused := func(err error) (Filed, error) {
		var p *Problem
		if !errors.As(err, &p) {
			p = &Problem{500, "Couldn't be added to the library", err.Error(), "Try again in a moment."}
		}
		if p.Status >= 500 {
			return Filed{}, later(p)
		}
		return refuse(p)
	}
	ar, added, err := s.ensureArtist(ctx, root, g)
	if err != nil {
		return libraryRefused(err)
	}
	if added {
		stays = fmt.Sprintf(" The artist it added, %s, stays in the library, following nothing.", ar.Name)
	}
	al, err := s.ensureAlbum(ctx, ar, g)
	if err != nil {
		return libraryRefused(err)
	}
	unlock, ok := s.turn(ctx, al.ID)
	if !ok {
		return Filed{}, later(&Problem{409, "Busy right now", al.Title + "'s files are being imported or moved right now.", "File it again once that has finished."})
	}
	defer unlock()
	// Read again in the turn: an import or a move may have finished while
	// this waited for it (the album's files, the artist's folder, the
	// album's monitoring).
	if ar, err = s.DB.Q.GetArtist(ctx, ar.ID); err == nil {
		al, err = s.DB.Q.GetAlbum(ctx, al.ID)
	}
	if err != nil {
		return refuse(&Problem{409, "Changed meanwhile", "The artist or the album left the library while this waited for its turn.", "Look at the artist in Music, then file it again."})
	}
	if had, what := s.albumHas(ctx, al.ID); had {
		note := fmt.Sprintf("The library has %s by %s already (%s), so it isn't filed over. Ignore it, or delete it yourself.", al.Title, ar.Name, what)
		s.unclaim(ctx, row, StateHad, note+stays)
		return Filed{}, &Problem{409, "In the library already", note + stays, "Ignore it, or delete it yourself."}
	}
	// The plan again, now the artist is in the library (its own folder,
	// wherever that is) and the album's turn is held.
	lib.ArtistPath = func(string) (string, bool) { return ar.Path, ar.Path != "" }
	plan := PlanFor(lib, g, af)
	plan.Problems = append(plan.Problems, s.recordedAt(ctx, plan)...)
	if len(plan.Problems) > 0 {
		return refuse(&Problem{409, "Can't be filed as planned", strings.Join(plan.Problems, " "), "Move what's in the way, then try again."})
	}
	j := Journal{Plan: plan, UnitKey: row.UnitKey, ArtistID: ar.ID, ArtistAdded: added, AlbumID: al.ID, MonitoredBefore: al.Monitored != 0,
		Placing: true, PreviousState: row.State, PreviousNote: row.Note}
	// From here a cancel waits for the end: files can't stop half-way.
	ctx = context.WithoutCancel(ctx)
	if err := s.journal(ctx, row.ID, StateFiling, "Being filed", j); err != nil {
		s.unclaim(ctx, row, row.State, strings.TrimSpace(row.Note+stays))
		return Filed{}, err
	}
	d := s.Disk.orDefaults()
	if err := s.place(ctx, d, row.ID, lib.Root, &j, af); err != nil {
		if j.PreviousState == StateSure {
			j.PreviousState = StateUnsure // it needs the owner: Automatic doesn't try it again at every look
		}
		if left := s.putBackOrKeep(ctx, d, row, &j, "It couldn't be filed ("+err.Error()+")", "It couldn't be filed, and nothing was: "+err.Error()+".", stays); len(left) > 0 {
			return Filed{}, notAllBack(err.Error()+".", left, stays)
		}
		return Filed{}, &Problem{409, "Not filed", err.Error() + "." + stays, "Nothing was moved. Fix what's named, then file it again."}
	}
	j.Placing = false
	j.Monitored = j.Complete || j.MonitoredBefore
	j.FiledAt = s.Clock.Now().UnixMilli()
	summary := s.summary(j, g)
	if err := s.record(ctx, row, &j, summary); err != nil {
		// The database's own words go to the log, not to the owner.
		s.Log.Error("music inbox: record a filing", "name", row.Name, "err", err)
		const why = "It couldn't be recorded in the library's database (the log says why)"
		if left := s.putBackOrKeep(ctx, d, row, &j, why, why+", so its files were put back.", stays); len(left) > 0 {
			return Filed{}, notAllBack(why+".", left, stays)
		}
		return Filed{}, &Problem{500, "Not filed", why + ", so its files were put back." + stays, "Try again; if it keeps failing, the log says more."}
	}
	s.removeOriginals(ctx, d, row, &j, summary)
	if s.RefreshArtist != nil {
		s.RefreshArtist(ctx, ar.ID) // the artist's track lists, and any file not joined to its track yet
	}
	s.Log.Info("music inbox: filed", "name", row.Name, "artist", ar.Name, "album", al.Title, "files", len(j.Placed), "complete", j.Complete)
	s.changed()
	return Filed{UnitID: row.ID, Artist: ar.Name, Album: al.Title, Files: len(j.Placed), Summary: summary}, nil
}

// journal saves the unit's state with its journal.
func (s *Service) journal(ctx context.Context, id int64, state, note string, j Journal) error {
	b, err := json.Marshal(j)
	if err != nil {
		return err
	}
	return s.DB.Q.SetInboxJournal(ctx, dbgen.SetInboxJournalParams{ID: id, State: state, Note: note, PlanJson: string(b)})
}

// place puts each file at its new name, never over anything, keeping the
// original until the filing is recorded, and checks each one. Each file is
// in the journal before it is touched.
func (s *Service) place(ctx context.Context, d Disk, id int64, root string, j *Journal, af infos) error {
	linkless := false // a link here couldn't be told from a copy: the rest are moved
	for _, m := range j.Moves {
		src, err := d.Lstat(m.From)
		if err != nil {
			return fmt.Errorf("%s isn't in the inbox any more", filepath.Base(m.From))
		}
		if !src.Mode().IsRegular() {
			return fmt.Errorf("%s isn't an ordinary file (a link, perhaps); only files themselves are filed", filepath.Base(m.From))
		}
		if err := s.makeFolders(root, filepath.Dir(m.To), j); err != nil {
			return fmt.Errorf("couldn't make the folder for %s: %w", filepath.Base(m.To), err)
		}
		j.Placed = append(j.Placed, Placed{From: m.From, To: m.To, Size: src.Size(), ModTime: src.ModTime().UnixNano()})
		if err := s.journal(ctx, id, StateFiling, "Being filed", *j); err != nil {
			j.Placed = j.Placed[:len(j.Placed)-1] // not touched
			return fmt.Errorf("couldn't note the filing: %w", err)
		}
		if err := s.placeChecked(ctx, d, id, j, af, &linkless); err != nil {
			return err
		}
	}
	return nil
}

// placeChecked places the journal's last file and checks it. A link that
// can't be told to be the file (a share that can't say two names are one
// file, and doesn't count links either) is taken back and the file moved
// instead, and so are the rest of the unit's (linkless).
func (s *Service) placeChecked(ctx context.Context, d Disk, id int64, j *Journal, af infos, linkless *bool) error {
	last := len(j.Placed) - 1
	p := j.Placed[last]
	m := Move{From: p.From, To: p.To}
	how, err := placeOne(d, m, *linkless)
	if err == nil && how == "link" {
		j.Placed[last].How = how
		if err = s.verify(d, j.Placed[last], af); !errors.Is(err, errCantTell) {
			return err
		}
		if where := s.takeBack(d, j.Placed[last]); where != "" {
			return fmt.Errorf("%s can't be told to be the file that left the inbox, and couldn't be taken back", filepath.Base(p.To))
		}
		s.Log.Info("music inbox: a link here can't be told from a copy; the album's files are moved instead", "to", p.To)
		*linkless = true
		j.Placed[last].How = ""
		how, err = placeOne(d, m, true)
	}
	var arrived *arrivedError
	if errors.As(err, &arrived) {
		if s.secondName(d, p) {
			// The file itself is at the new name: a link whose answer was
			// lost and asked again ("already exists"). It is this filing's.
			how, err = "link", nil
		} else {
			// What is at the new name came from elsewhere, nothing of this
			// filing's (the link or the move refused before placing
			// anything): its entry goes, so putting back never takes that
			// file, even an exact copy of this one.
			j.Placed = j.Placed[:last]
			if jerr := s.journal(ctx, id, StateFiling, "Being filed", *j); jerr != nil {
				s.Log.Warn("music inbox: note a file that arrived", "to", m.To, "err", jerr)
			}
		}
	}
	if err != nil {
		return err // otherwise its entry stays: putting back tells what, if anything, is ours
	}
	j.Placed[last].How = how
	return s.verify(d, j.Placed[last], af)
}

// secondName says whether a new name is the inbox file itself, under a
// second name, as it left: a link.
func (s *Service) secondName(d Disk, p Placed) bool {
	a, errA := d.Lstat(p.From)
	b, errB := d.Lstat(p.To)
	return errA == nil && errB == nil && p.is(a) && p.is(b) && fsx.Same(a, b)
}

// arrivedError: a file came to a new name before this filing could put
// one there.
type arrivedError struct{ to string }

func (e *arrivedError) Error() string {
	return fmt.Sprintf("a file arrived at %s; nothing is filed over another file", e.to)
}

// placeOne links a file to its new name, or moves it there where links
// aren't allowed (or can't be told from copies: linkless); neither
// replaces anything.
func placeOne(d Disk, m Move, linkless bool) (string, error) {
	inTheWay := &arrivedError{to: m.To}
	acrossDisks := fmt.Errorf("the inbox and %s are on different disks, and filing only moves within one", filepath.Dir(m.To))
	if !linkless {
		switch err := d.Link(m.From, m.To); {
		case err == nil:
			return "link", nil
		case errors.Is(err, fs.ErrExist):
			return "", inTheWay
		case crossDevice(err):
			return "", acrossDisks
		}
	}
	switch err := d.Move(m.From, m.To); {
	case err == nil:
		return "move", nil
	case errors.Is(err, fs.ErrExist):
		return "", inTheWay
	case crossDevice(err):
		return "", acrossDisks
	default:
		return "", fmt.Errorf("couldn't move %s: %w", filepath.Base(m.From), err)
	}
}

// errCantTell: a link's two names can't be told to be one file.
var errCantTell = errors.New("can't be told to be the file that left the inbox")

// verify checks a placed file is the one that left: the same size and
// time; for a link, also the same file as far as can be told (fsx.Same:
// never "same file" alone), with the inbox name's details read again after
// the link, so a share that can't say two names are one file can show
// both have two links; and it still reads as the same length.
func (s *Service) verify(d Disk, p Placed, af infos) error {
	m := Move{From: p.From, To: p.To}
	dst, err := d.Lstat(m.To)
	if err != nil {
		return fmt.Errorf("%s isn't where it was put: %w", filepath.Base(m.To), err)
	}
	if !p.is(dst) {
		return fmt.Errorf("%s can't be told to be the file that left the inbox", filepath.Base(m.To))
	}
	if p.How == "link" {
		src, err := d.Lstat(m.From)
		if err != nil || !p.is(src) {
			// Changed (or gone) in the inbox meanwhile: not moved instead.
			return fmt.Errorf("%s changed in the inbox while it was being filed", filepath.Base(m.From))
		}
		if !fsx.Same(src, dst) {
			return fmt.Errorf("%s %w", filepath.Base(m.To), errCantTell)
		}
	}
	want, ok := af.Info(m.From)
	if !ok {
		return nil
	}
	reader := s.Audio
	if reader == nil {
		reader = audio.Native{}
	}
	got, err := reader.Read(context.Background(), m.To)
	if err != nil {
		return fmt.Errorf("%s can't be read where it was put: %w", filepath.Base(m.To), err)
	}
	if diff := got.DurationMs - want.DurationMs; diff > 1000 || diff < -1000 {
		return fmt.Errorf("%s reads as a different length where it was put", filepath.Base(m.To))
	}
	return nil
}

// makeFolders makes the folders a file's new name needs, noting the ones
// it made (not one something else made meanwhile), so a filing put back
// takes them away again. Only ever inside the music root (the plan checks
// that too; this holds it where the folders are made).
func (s *Service) makeFolders(root, dir string, j *Journal) error {
	root, dir = filepath.Clean(root), filepath.Clean(dir)
	if !strings.HasPrefix(dir, root+string(filepath.Separator)) {
		return fmt.Errorf("%s is outside the music folder %s", dir, root)
	}
	var missing []string
	for p := dir; strings.HasPrefix(p, root+string(filepath.Separator)); p = filepath.Dir(p) {
		if _, err := os.Stat(p); err == nil {
			break
		}
		missing = append(missing, p)
	}
	for i := len(missing) - 1; i >= 0; i-- {
		switch err := os.Mkdir(missing[i], 0o755); { //nolint:gosec // the library's folder mode
		case err == nil:
			j.MadeFolders = append(j.MadeFolders, missing[i])
		case !errors.Is(err, fs.ErrExist):
			return err
		}
	}
	return nil
}

// record writes the filing in one transaction: the files against the album,
// the album monitored only when complete, the History line, the unit filed
// (its key given up, so an album dropped again under its name is new). The
// files are read first: nothing on disk is read while the write is held.
func (s *Service) record(ctx context.Context, row dbgen.MusicInbox, j *Journal, summary string) error {
	moves := make([]map[string]string, len(j.Placed))
	type facts struct {
		size, quality int64
		info          string
	}
	read := make([]facts, len(j.Placed))
	for i, p := range j.Placed {
		moves[i] = map[string]string{"from": filepath.ToSlash(p.From), "to": filepath.ToSlash(p.To)}
		st, err := os.Lstat(p.To)
		if err != nil {
			return err
		}
		qid, info := s.trackFacts(p.To)
		read[i] = facts{size: st.Size(), quality: qid, info: info}
	}
	data, _ := json.Marshal(map[string]any{"what": "inbox", "unit": row.ID, "moves": moves, "complete": j.Complete, "monitored": j.Monitored,
		"artistAdded": j.ArtistAdded, "release": j.Release, "label": summary})
	now := j.FiledAt
	// The album's tracks, to join each file to in the same transaction, by
	// disc and number, as the artist's refresh would: the album is never
	// "wanted" (monitored, its tracks without files) with its files here.
	// With no track lists yet, the refresh joins them.
	var tracks []dbgen.Track
	if al, err := s.DB.Q.GetAlbum(ctx, j.AlbumID); err == nil && al.SelectedReleaseID != nil {
		tracks, _ = s.DB.Q.ListReleaseTracks(ctx, *al.SelectedReleaseID)
	}
	planned := map[string]Move{}
	for _, m := range j.Moves {
		planned[m.From] = m
	}
	return s.DB.Tx(ctx, func(q *dbgen.Queries) error {
		for i, p := range j.Placed {
			mf, err := q.CreateMediaFile(ctx, dbgen.CreateMediaFileParams{Kind: "track", ItemID: j.AlbumID, Path: filepath.ToSlash(p.To), Size: read[i].size,
				QualityID: read[i].quality, RevisionVersion: 1, SceneName: row.Name, LanguagesJson: "[]", MediainfoJson: read[i].info, DateAdded: now})
			if err != nil {
				return fmt.Errorf("record %s: %w", filepath.Base(p.To), err)
			}
			j.Placed[i].MediaFileID = mf.ID
			if t := trackFor(tracks, planned[p.From]); t != nil {
				if err := q.SetTrackFile(ctx, dbgen.SetTrackFileParams{ID: t.ID, FileID: &mf.ID}); err != nil {
					return err
				}
				t.FileID = &mf.ID
			}
		}
		if err := q.SetAlbumMonitored(ctx, dbgen.SetAlbumMonitoredParams{ID: j.AlbumID, Monitored: b2i(j.Monitored)}); err != nil {
			return err
		}
		if _, err := q.AddHistory(ctx, dbgen.AddHistoryParams{At: now, ItemKind: "album", ItemID: j.AlbumID, ArtistID: j.ArtistID, Event: "imported",
			SourceTitle: row.Name, DataJson: string(data)}); err != nil {
			return err
		}
		if _, err := q.SetInboxUnitKey(ctx, dbgen.SetInboxUnitKeyParams{ID: row.ID, UnitKey: filedKey(row.ID, row.UnitKey)}); err != nil {
			return err
		}
		b, err := json.Marshal(j)
		if err != nil {
			return err
		}
		return q.SetInboxJournal(ctx, dbgen.SetInboxJournalParams{ID: row.ID, State: StateFiled, Note: summary, PlanJson: string(b)})
	})
}

// trackFor finds the release track a file was planned for, by disc and
// number (the disc aside when the release has one), not joined to a file.
func trackFor(tracks []dbgen.Track, m Move) *dbgen.Track {
	discs := map[int64]bool{}
	for _, t := range tracks {
		discs[t.Disc] = true
	}
	for i := range tracks {
		t := &tracks[i]
		if m.Track > 0 && t.FileID == nil && t.Number == int64(m.Track) && (t.Disc == int64(m.Disc) || len(discs) == 1) {
			return t
		}
	}
	return nil
}

// recordedAt says which new names the library already has a record of (a
// file deleted by hand leaves its record): nothing is filed over a record.
func (s *Service) recordedAt(ctx context.Context, p Plan) []string {
	var out []string
	for _, m := range p.Moves {
		if _, err := s.DB.Q.GetMediaFileByPath(ctx, filepath.ToSlash(m.To)); err == nil {
			out = append(out, fmt.Sprintf("The library has a record of a file at %s, though none is there; nothing is filed over a record.", m.To))
		}
	}
	return out
}

// filedKey is a filed unit's key: never a path, so never a unit's.
func filedKey(id int64, key string) string { return "filed:" + strconv.FormatInt(id, 10) + ":" + key }

func (s *Service) trackFacts(p string) (int64, string) {
	reader := s.Audio
	if reader == nil {
		reader = audio.Native{}
	}
	info, err := reader.Read(context.Background(), p)
	if err != nil {
		return int64(quality.Unknown.ID), "{}"
	}
	j, _ := json.Marshal(library.TrackInfo{Codec: info.Codec, DurationMs: info.DurationMs, SampleRate: info.SampleRate, BitDepth: info.BitDepth,
		BitRate: info.BitRate, Reader: info.Reader})
	return int64(quality.MusicFromStream(info.Codec, info.BitRate, info.BitDepth).ID), string(j)
}

// summary is the filing's line: "Filed The Northern Arc · Glass Weather
// (8 tracks) from the inbox", and for a partial album why nothing more
// downloads.
func (s *Service) summary(j Journal, g Guess) string {
	out := fmt.Sprintf("Filed %s · %s (%d %s) from the inbox", g.Artist, g.Album, len(j.Placed), plural(len(j.Placed), "track", "tracks"))
	if !j.Complete && !j.MonitoredBefore {
		out += fmt.Sprintf("; %d of %d tracks, so it isn't monitored and nothing downloads (monitor it to get the rest)", len(j.Placed), j.Tracks)
	}
	if len(j.Left) > 0 {
		out += fmt.Sprintf("; %d %s matching no track stay in the inbox", len(j.Left), plural(len(j.Left), "file", "files"))
	}
	return out
}

// removeOriginals takes the inbox names of linked files away, now the
// filing is recorded, then the folders that held the unit's files and are
// now empty, deepest first: only inside the inbox, never the inbox itself.
// A name that can't be removed now is tried again at the next start.
func (s *Service) removeOriginals(ctx context.Context, d Disk, row dbgen.MusicInbox, j *Journal, summary string) {
	all := true
	// Only while the music folder and the inbox are there, asked at each
	// file: a share that went away reads as "not there", and a name read
	// so is never marked removed (it is tried again at the next start).
	here := s.rootsCheck(ctx, row)
	for i := range j.Placed {
		if p := &j.Placed[i]; !p.Removed && (!here() || !s.removeOriginal(d, p, here)) {
			all = false
		}
	}
	if all {
		root := s.inboxRootOf(row)
		dirs := map[string]bool{}
		for _, p := range j.Placed {
			for dir := filepath.Dir(p.From); inside(root, dir) && filepath.Clean(dir) != filepath.Clean(root); dir = filepath.Dir(dir) {
				dirs[dir] = true
			}
		}
		list := make([]string, 0, len(dirs))
		for dir := range dirs {
			list = append(list, dir)
		}
		sort.Slice(list, func(a, b int) bool { return len(list[a]) > len(list[b]) }) // deepest first
		for _, dir := range list {
			_ = os.Remove(dir) // only an empty folder goes: anything in it, hidden files included, keeps it
		}
	}
	j.OriginalsRemoved = all
	if n, audio := filesUnder(filepath.FromSlash(row.Path)); n > 0 && row.Loose == 0 && all {
		what := "covers, notes"
		if audio > 0 {
			what = fmt.Sprintf("%d of them audio that matched no track or couldn't be read", audio)
		}
		summary += fmt.Sprintf("; %d other %s in its inbox folder (%s)", n, plural(n, "file stays", "files stay"), what)
	}
	// Only while it is still filed: an Undo that finished meanwhile is never
	// turned back into "filed".
	b, err := json.Marshal(j)
	if err == nil {
		_, err = s.DB.Q.SetInboxJournalIf(ctx, dbgen.SetInboxJournalIfParams{ID: row.ID, State: StateFiled, Note: summary, PlanJson: string(b), Was: StateFiled})
	}
	if err != nil {
		s.Log.Warn("music inbox: note the originals removed", "name", row.Name, "err", err)
	}
}

// removeOriginal deals with one file's inbox name; false when it is to be
// tried again. Only while both names are the file that was filed (its size
// and time, and fsx.Same) does the inbox name go.
func (s *Service) removeOriginal(d Disk, p *Placed, here func() bool) bool {
	if p.How != "link" {
		p.Removed = true // a move left no inbox name
		return true
	}
	a, errA := d.Lstat(p.From)
	if errors.Is(errA, fs.ErrNotExist) && here() { // gone, with the share there
		p.Removed = true
		return true
	}
	b, errB := d.Lstat(p.To)
	switch {
	case errA != nil:
		return false // the share didn't answer: next time
	case errors.Is(errB, fs.ErrNotExist) && here(), errB == nil && (!p.is(a) || !fsx.Same(a, b)):
		p.Removed = true // not the filed file any more: left alone
		return true
	case errB != nil:
		return false
	}
	if err := d.Remove(p.From); err != nil {
		s.Log.Warn("music inbox: a filed file's inbox name couldn't be removed; it is tried again at the next start", "file", p.From, "err", err)
		return false
	}
	p.Removed = true
	return true
}

// filesUnder counts the files left under a folder (0 when it's gone), and
// how many of them are audio.
func filesUnder(dir string) (n, audio int) {
	_ = filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			n++
			if parser.IsAudioExtension(filepath.Ext(d.Name())) {
				audio++
			}
		}
		return nil
	})
	return n, audio
}

// inboxRootOf is the inbox a unit is in.
func (s *Service) inboxRootOf(row dbgen.MusicInbox) string {
	root, err := s.DB.Q.GetRootFolder(context.Background(), row.RootFolderID)
	if err != nil {
		return filepath.FromSlash(row.Path)
	}
	return s.InboxOf(root.Path)
}
