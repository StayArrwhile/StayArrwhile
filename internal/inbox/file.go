package inbox

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/audio"
	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/fsx"
	"github.com/stayarrwhile/stayarrwhile/internal/library"
	"github.com/stayarrwhile/stayarrwhile/internal/metadata/musicbrainz"
	"github.com/stayarrwhile/stayarrwhile/internal/quality"
)

// Filing a unit is the only step of the inbox that writes on disk. Its
// rules, each held by a test (file_test.go and the app's inbox tests):
//
//   - Nothing is ever overwritten. Each file goes to its new name with a
//     hard link, which refuses a name that is taken; where links aren't
//     allowed, with fsx.RenameNoReplace, which refuses too. Across disks
//     nothing moves: the unit waits, saying so.
//   - The original stays until the filing is verified and recorded: a
//     linked file keeps its inbox name until then, and a moved one is the
//     same bytes under its new name.
//   - A whole unit goes, or none of it: a failure puts back every file
//     placed so far and records nothing.
//   - Before the first file moves, the unit is marked "filing" with every
//     old and new path, so a crash part-way is put right at the next start
//     (Recover).
//   - It works in the album's turn, as an import or a move does.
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
	return d
}

// infos is what the look read from each file (importer.AlbumFolder).
type infos interface {
	Info(path string) (audio.Info, bool)
}

// Placed is one file's filing, kept in the unit's journal and History.
type Placed struct {
	From  string `json:"from"`
	To    string `json:"to"`
	How   string `json:"how"` // link | move
	Size  int64  `json:"size"`
	Album int64  `json:"-"`
}

// Journal is what a filing did, for its recovery and its Undo.
type Journal struct {
	Plan
	ArtistID         int64    `json:"artistId"`
	AlbumID          int64    `json:"albumId"`
	ArtistAdded      bool     `json:"artistAdded"`
	MonitoredBefore  bool     `json:"monitoredBefore"`
	Monitored        bool     `json:"monitored"`
	Placed           []Placed `json:"placed"`
	MadeFolders      []string `json:"madeFolders"`
	FiledAt          int64    `json:"filedAt"`
	PreviousState    string   `json:"previousState"`
	PreviousNote     string   `json:"previousNote"`
	OriginalsRemoved bool     `json:"originalsRemoved"`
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

// File files a unit as its guess number pick (0, the best). It looks the
// unit up again first, so it files what is there now, as MusicBrainz says
// now.
func (s *Service) File(ctx context.Context, id int64, pick int) (Filed, error) {
	row, err := s.DB.Q.GetInboxUnit(ctx, id)
	if err != nil {
		return Filed{}, &Problem{404, "Not in the inbox", "That album isn't in the music inbox (any more).", "Look again."}
	}
	switch row.State {
	case StateSure, StateUnsure:
	case StateFiling:
		return Filed{}, &Problem{409, "Being filed", "It is being filed right now.", "Wait a moment."}
	default:
		return Filed{}, &Problem{409, "Can't be filed", fmt.Sprintf("It is %s: %s", row.State, row.Note), "Look again, or pick a match."}
	}
	root, err := s.DB.Q.GetRootFolder(ctx, row.RootFolderID)
	if err != nil {
		return Filed{}, fmt.Errorf("its root folder: %w", err)
	}
	u, ok, err := s.unitNow(ctx, root, row)
	if err != nil {
		return Filed{}, err
	}
	if !ok {
		s.again(ctx, row, "Its files changed since the look, so it is looked at again before anything is filed.")
		return Filed{}, &Problem{409, "Changed since the look", "Its files changed since it was looked at.", "Look again, then file it."}
	}
	mm, err := s.Settings.MediaManagement(ctx)
	if err != nil {
		return Filed{}, err
	}
	id2 := &Identifier{MB: s.MB, Reader: s.Audio, Owned: s.owned}
	v, af, err := id2.Identify(ctx, u)
	if err != nil {
		return Filed{}, &Problem{502, "MusicBrainz didn't answer", err.Error(), "Try again in a minute."}
	}
	if pick < 0 || pick >= len(v.Guesses) {
		return Filed{}, &Problem{422, "No such match", fmt.Sprintf("It has %d %s now.", len(v.Guesses), plural(len(v.Guesses), "match", "matches")), "Look again."}
	}
	if v.State == StateHad {
		s.again(ctx, row, v.Note)
		return Filed{}, &Problem{409, "In the library already", v.Note, "Ignore it."}
	}
	g := v.Guesses[pick]
	lib := Library{Root: filepath.FromSlash(root.Path), Inbox: s.InboxOf(root.Path), MM: mm, ArtistPath: s.artistPath(ctx)}
	plan := PlanFor(lib, g, af)
	if len(plan.Problems) > 0 {
		return Filed{}, &Problem{409, "Can't be filed as planned", strings.Join(plan.Problems, " "), "Move what's in the way, then try again."}
	}
	return s.file(ctx, root, row, g, plan, af)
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

// again sends a unit back to be looked at, saying why: only while it is
// still as it was read, so a filing that finished meanwhile (its files
// gone from the inbox because it filed them) is never undone by this.
func (s *Service) again(ctx context.Context, row dbgen.MusicInbox, why string) {
	if _, err := s.DB.Q.SetInboxStateIf(ctx, dbgen.SetInboxStateIfParams{ID: row.ID, State: StateNew, Note: why, Was: row.State}); err != nil {
		s.Log.Warn("music inbox: mark it to be looked at again", "name", row.Name, "err", err)
	}
}

// file does the filing: the artist and album in the library, the album's
// turn, the journal, the files, the check, the records, then the originals.
func (s *Service) file(ctx context.Context, root dbgen.RootFolder, row dbgen.MusicInbox, g Guess, plan Plan, af infos) (Filed, error) {
	j := Journal{Plan: plan, PreviousState: row.State, PreviousNote: row.Note}
	ar, added, err := s.ensureArtist(ctx, root, g)
	if err != nil {
		return Filed{}, err
	}
	j.ArtistID, j.ArtistAdded = ar.ID, added
	al, err := s.ensureAlbum(ctx, ar, g)
	if err != nil {
		return Filed{}, err
	}
	j.AlbumID, j.MonitoredBefore = al.ID, al.Monitored != 0
	unlock, ok := s.turn(ctx, al.ID)
	if !ok {
		return Filed{}, &Problem{409, "Busy right now", al.Title + "'s files are being imported or moved right now.", "File it again once that has finished."}
	}
	defer unlock()
	// Filed, or changed, while this waited for the turn (two asks at once):
	// nothing more to do here.
	if cur, err := s.DB.Q.GetInboxUnit(ctx, row.ID); err != nil || cur.State != row.State || cur.Stamp != row.Stamp {
		return Filed{}, &Problem{409, "Changed meanwhile", "It was filed, or changed, while this waited its turn.", "Look again."}
	}
	// From here a cancel waits for the end: files can't stop half-way.
	ctx = context.WithoutCancel(ctx)
	if err := s.journal(ctx, row.ID, StateFiling, "Being filed", j); err != nil {
		return Filed{}, err
	}
	d := s.Disk.orDefaults()
	if err := s.place(d, &j, af); err != nil {
		s.putBack(d, &j)
		s.restore(ctx, row, j, "It couldn't be filed, and nothing was: "+err.Error())
		return Filed{}, &Problem{409, "Not filed", err.Error(), "Nothing was moved. Fix what's named, then file it again."}
	}
	j.Monitored = j.Complete || j.MonitoredBefore
	j.FiledAt = s.Clock.Now().UnixMilli()
	summary := s.summary(j, g)
	if err := s.record(ctx, row, &j, summary); err != nil {
		s.putBack(d, &j)
		s.restore(ctx, row, j, "It couldn't be recorded, so its files were put back: "+err.Error())
		return Filed{}, fmt.Errorf("record the filing: %w", err)
	}
	s.removeOriginals(ctx, d, row, &j, summary)
	if s.RefreshArtist != nil {
		s.RefreshArtist(ctx, ar.ID) // joins the files to their tracks
	}
	s.Log.Info("music inbox: filed", "name", row.Name, "artist", ar.Name, "album", al.Title, "files", len(j.Placed), "complete", j.Complete)
	s.changed()
	return Filed{UnitID: row.ID, Artist: ar.Name, Album: al.Title, Files: len(j.Placed), Summary: summary}, nil
}

// ensureArtist finds the guess's artist in the library, or adds them
// following nothing, so nothing downloads but the album filed.
func (s *Service) ensureArtist(ctx context.Context, root dbgen.RootFolder, g Guess) (dbgen.Artist, bool, error) {
	if g.Compilation || musicbrainz.IsVariousArtists(g.ArtistMBID, "") {
		va, err := s.Music.EnsureVariousArtists(ctx, root.ID, 0)
		return va, false, err
	}
	if ar, err := s.DB.Q.GetArtistByMBID(ctx, g.ArtistMBID); err == nil {
		return ar, false, nil
	} else if !errors.Is(err, sql.ErrNoRows) {
		return dbgen.Artist{}, false, err
	}
	ar, err := s.Music.Add(ctx, library.AddArtist{MBID: g.ArtistMBID, RootFolderID: root.ID, Monitored: true, Monitor: "none", MonitorNew: "none"})
	return ar, err == nil, err
}

// ensureAlbum finds the guess's album among the artist's.
func (s *Service) ensureAlbum(ctx context.Context, ar dbgen.Artist, g Guess) (dbgen.Album, error) {
	if g.Compilation || musicbrainz.IsVariousArtists(g.ArtistMBID, "") {
		al, _, err := s.Music.AddCompilation(ctx, ar.ID, musicbrainz.ReleaseGroup{ID: g.GroupMBID, Title: g.Album}, false)
		return al, err
	}
	albums, err := s.DB.Q.ListAlbumsForArtist(ctx, ar.ID)
	if err != nil {
		return dbgen.Album{}, err
	}
	for _, al := range albums {
		if strings.EqualFold(al.Mbid, g.GroupMBID) {
			return al, nil
		}
	}
	return dbgen.Album{}, &Problem{409, "Not among the artist's albums", fmt.Sprintf("%s isn't among %s's albums in the library; the metadata profile may leave its kind out.", g.Album, ar.Name),
		"Check the artist's metadata profile, then file it again."}
}

func (s *Service) turn(ctx context.Context, albumID int64) (func(), bool) {
	if s.Items == nil {
		return func() {}, true
	}
	wait := s.TurnWait
	if wait <= 0 {
		wait = TurnWait
	}
	return s.Items.LockWithin(ctx, "album", albumID, wait)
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
// original until the filing is recorded, and checks each one.
func (s *Service) place(d Disk, j *Journal, af infos) error {
	for _, m := range j.Moves {
		src, err := os.Stat(m.From)
		if err != nil {
			return fmt.Errorf("%s isn't in the inbox any more", filepath.Base(m.From))
		}
		if err := s.makeFolders(filepath.Dir(m.To), j); err != nil {
			return fmt.Errorf("couldn't make the folder for %s: %w", filepath.Base(m.To), err)
		}
		how := "link"
		switch err := d.Link(m.From, m.To); {
		case err == nil:
		case errors.Is(err, fs.ErrExist):
			return fmt.Errorf("a file arrived at %s; nothing is filed over another file", m.To)
		case crossDevice(err):
			return fmt.Errorf("the inbox and %s are on different disks, and filing only moves within one", filepath.Dir(m.To))
		default:
			how = "move"
			if err := d.Move(m.From, m.To); err != nil {
				if errors.Is(err, fs.ErrExist) {
					return fmt.Errorf("a file arrived at %s; nothing is filed over another file", m.To)
				}
				if crossDevice(err) {
					return fmt.Errorf("the inbox and %s are on different disks, and filing only moves within one", filepath.Dir(m.To))
				}
				return fmt.Errorf("couldn't move %s: %w", filepath.Base(m.From), err)
			}
		}
		j.Placed = append(j.Placed, Placed{From: m.From, To: m.To, How: how, Size: src.Size()})
		if err := s.verify(m, how, src, af); err != nil {
			return err
		}
	}
	return nil
}

// verify checks a placed file is the one that left: the same file (a
// link) or the same size, and still reads as the same length.
func (s *Service) verify(m Move, how string, src os.FileInfo, af infos) error {
	dst, err := os.Stat(m.To)
	if err != nil {
		return fmt.Errorf("%s isn't where it was put: %w", filepath.Base(m.To), err)
	}
	if (how == "link" && !os.SameFile(src, dst)) || dst.Size() != src.Size() {
		return fmt.Errorf("%s isn't the file that left the inbox", filepath.Base(m.To))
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
// it made, so a filing put back takes them away again.
func (s *Service) makeFolders(dir string, j *Journal) error {
	var missing []string
	for p := dir; ; p = filepath.Dir(p) {
		if _, err := os.Stat(p); err == nil || filepath.Dir(p) == p {
			break
		}
		missing = append(missing, p)
	}
	for i := len(missing) - 1; i >= 0; i-- {
		if err := os.Mkdir(missing[i], 0o755); err != nil && !errors.Is(err, fs.ErrExist) { //nolint:gosec // the library's folder mode
			return err
		}
		j.MadeFolders = append(j.MadeFolders, missing[i])
	}
	return nil
}

// putBack undoes what place did: a linked file's new name goes (only while
// it is still the same file), a moved file goes back to its inbox name,
// and the folders it made go while empty.
func (s *Service) putBack(d Disk, j *Journal) {
	for i := len(j.Placed) - 1; i >= 0; i-- {
		p := j.Placed[i]
		switch p.How {
		case "link":
			a, errA := os.Stat(p.From)
			b, errB := os.Stat(p.To)
			if errA == nil && errB == nil && os.SameFile(a, b) {
				if err := d.Remove(p.To); err != nil {
					s.Log.Error("music inbox: couldn't take back a link", "to", p.To, "err", err)
				}
			}
		default:
			if err := d.Move(p.To, p.From); err != nil {
				s.Log.Error("music inbox: couldn't put a file back in the inbox; it is kept where it was put", "file", p.To, "inbox", p.From, "err", err)
			}
		}
	}
	for i := len(j.MadeFolders) - 1; i >= 0; i-- {
		_ = os.Remove(j.MadeFolders[i]) // only while empty
	}
	j.Placed = nil
}

// restore puts the unit back as it was before the filing, saying why.
func (s *Service) restore(ctx context.Context, row dbgen.MusicInbox, j Journal, why string) {
	j.Placed, j.MadeFolders = nil, nil
	if err := s.journal(ctx, row.ID, j.PreviousState, why, j); err != nil {
		s.Log.Error("music inbox: couldn't mark a filing put back", "name", row.Name, "err", err)
	}
	s.changed()
}

// record writes the filing in one transaction: the files against the album,
// the album monitored only when complete, the History line, the unit filed.
func (s *Service) record(ctx context.Context, row dbgen.MusicInbox, j *Journal, summary string) error {
	b, err := json.Marshal(j)
	if err != nil {
		return err
	}
	moves := make([]map[string]string, len(j.Placed))
	for i, p := range j.Placed {
		moves[i] = map[string]string{"from": filepath.ToSlash(p.From), "to": filepath.ToSlash(p.To)}
	}
	data, _ := json.Marshal(map[string]any{"what": "inbox", "unit": row.ID, "moves": moves, "complete": j.Complete, "monitored": j.Monitored,
		"artistAdded": j.ArtistAdded, "release": j.Release, "label": summary})
	now := j.FiledAt
	return s.DB.Tx(ctx, func(q *dbgen.Queries) error {
		for _, p := range j.Placed {
			st, err := os.Stat(p.To)
			if err != nil {
				return err
			}
			qid, info := s.trackFacts(p.To)
			if _, err := q.CreateMediaFile(ctx, dbgen.CreateMediaFileParams{Kind: "track", ItemID: j.AlbumID, Path: filepath.ToSlash(p.To), Size: st.Size(),
				QualityID: qid, RevisionVersion: 1, SceneName: row.Name, LanguagesJson: "[]", MediainfoJson: info, DateAdded: now}); err != nil {
				return fmt.Errorf("record %s: %w", filepath.Base(p.To), err)
			}
		}
		if err := q.SetAlbumMonitored(ctx, dbgen.SetAlbumMonitoredParams{ID: j.AlbumID, Monitored: b2i(j.Monitored)}); err != nil {
			return err
		}
		if _, err := q.AddHistory(ctx, dbgen.AddHistoryParams{At: now, ItemKind: "album", ItemID: j.AlbumID, ArtistID: j.ArtistID, Event: "imported",
			SourceTitle: row.Name, DataJson: string(data)}); err != nil {
			return err
		}
		return q.SetInboxJournal(ctx, dbgen.SetInboxJournalParams{ID: row.ID, State: StateFiled, Note: summary, PlanJson: string(b)})
	})
}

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
func (s *Service) removeOriginals(ctx context.Context, d Disk, row dbgen.MusicInbox, j *Journal, summary string) {
	for _, p := range j.Placed {
		if p.How != "link" {
			continue
		}
		a, errA := os.Stat(p.From)
		b, errB := os.Stat(p.To)
		if errA != nil || errB != nil || !os.SameFile(a, b) {
			continue // not the same file any more: left alone
		}
		if err := d.Remove(p.From); err != nil {
			s.Log.Warn("music inbox: a filed file's inbox name couldn't be removed; it is the same file as the library's", "file", p.From, "err", err)
		}
	}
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
	j.OriginalsRemoved = true
	if n := filesUnder(filepath.FromSlash(row.Path)); n > 0 && row.Loose == 0 {
		summary += fmt.Sprintf("; %d other %s (covers, notes) stay in its inbox folder", n, plural(n, "file", "files"))
	}
	if err := s.journal(ctx, row.ID, StateFiled, summary, *j); err != nil {
		s.Log.Warn("music inbox: note the originals removed", "name", row.Name, "err", err)
	}
}

// filesUnder counts the files left under a folder (0 when it's gone).
func filesUnder(dir string) int {
	n := 0
	_ = filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			n++
		}
		return nil
	})
	return n
}

// inboxRootOf is the inbox a unit is in.
func (s *Service) inboxRootOf(row dbgen.MusicInbox) string {
	root, err := s.DB.Q.GetRootFolder(context.Background(), row.RootFolderID)
	if err != nil {
		return filepath.FromSlash(row.Path)
	}
	return s.InboxOf(root.Path)
}
