package found

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/jobs"
	"github.com/stayarrwhile/stayarrwhile/internal/library"
)

// Add all sure matches. A music root of 121 artist folders meant 121 Adds,
// and Automatic added only films and series. Now each section of Found on
// disk can add every row whose match is sure, as one background job, one
// title at a time: a film or series whose TMDB match is sure, or an artist
// folder whose name MusicBrainz has exactly one artist for (looked up when
// it is added, at MusicBrainz's one request a second). Each add is the same
// as pressing Add, with the same history lines. Everything else stays
// listed with its reason: an unsure match, an album folder, Various Artists.
// The job can be stopped between titles, and ends with a summary.

// AddAllJob adds a section's sure matches.
const AddAllJob = "found_add_all"

// notSure starts an artist folder's note once Add all (or Automatic) looked
// it up and MusicBrainz couldn't settle it. The note stays at later scans,
// so the folder isn't looked up again until the owner adds or matches it.
const notSure = "Not added: "

// AddAllArgs are the job's: a section, and for music which albums are
// followed. Each title gets the default profile, as a row's own Add does.
type AddAllArgs struct {
	Kind    string `json:"kind"`              // film | tv | music
	Monitor string `json:"monitor,omitempty"` // music: existing (default), all or none
}

// addAllTakes says whether Add all adds a row: a sure TMDB match, or an
// artist folder (not an album folder, not Various Artists) that hasn't been
// found unsure.
func addAllTakes(r dbgen.FoundOnDisk) bool {
	if r.Status != "new" {
		return false
	}
	if r.Kind == "music" {
		// An album folder's, a compilation's and a Various Artists folder's
		// rows carry a note saying so (readMusicRow), as does an artist
		// folder MusicBrainz couldn't settle (notSure).
		return r.Note == "" && !isCompilationsFolder(r.Name)
	}
	return r.MatchTmdbID != 0 && r.Confidence >= Sure
}

// AddAllRunning is a section's Add all, queued or running.
type AddAllRunning struct {
	Kind string
	Job  jobs.View
}

// AddingAll lists the sections' Add all jobs queued or running.
func (s *Service) AddingAll(ctx context.Context) ([]AddAllRunning, error) {
	js, err := s.DB.Q.ActiveJobsOfKind(ctx, AddAllJob)
	if err != nil {
		return nil, fmt.Errorf("list the add-all jobs: %w", err)
	}
	out := make([]AddAllRunning, 0, len(js))
	for _, j := range js {
		var a AddAllArgs
		if s.jobs == nil || json.Unmarshal([]byte(j.ArgsJson), &a) != nil {
			continue
		}
		out = append(out, AddAllRunning{Kind: a.Kind, Job: s.jobs.View(j)})
	}
	return out, nil
}

// StartAddAll queues a section's Add all, or returns the one already
// queued or running for that section.
func (s *Service) StartAddAll(ctx context.Context, a AddAllArgs, trigger string) (AddAllRunning, error) {
	switch a.Kind {
	case "film", "tv":
		a.Monitor = ""
	case "music":
		if a.Monitor == "" {
			a.Monitor = "existing"
		}
		if a.Monitor != "existing" && a.Monitor != "all" && a.Monitor != "none" {
			return AddAllRunning{}, &library.Problem{Status: 422, Title: "Unknown monitoring option",
				Detail: "An artist from disk monitors the albums it has (existing), every album (all) or none.", Fix: "Pick existing, all or none.", Field: "monitor"}
		}
	default:
		return AddAllRunning{}, &library.Problem{Status: 422, Title: "Unknown section", Detail: "Add all is for films, series (tv) or music.",
			Fix: "Pick film, tv or music.", Field: "kind"}
	}
	if s.jobs == nil {
		return AddAllRunning{}, &library.Problem{Status: 503, Title: "Can't add them here", Detail: "This server has no background jobs.", Fix: "Restart StayArrwhile."}
	}
	running, err := s.AddingAll(ctx)
	if err != nil {
		return AddAllRunning{}, err
	}
	for _, r := range running {
		if r.Kind == a.Kind {
			return r, nil // one at a time per section; it takes in rows found meanwhile
		}
	}
	v, _, err := s.jobs.Enqueue(ctx, AddAllJob, a, jobs.EnqueueOptions{Trigger: trigger, Priority: 10})
	if err != nil {
		return AddAllRunning{}, fmt.Errorf("queue add all: %w", err)
	}
	return AddAllRunning{Kind: a.Kind, Job: v}, nil
}

// addAllDone is what a run did.
type addAllDone struct {
	added, left, later int
	looked             int // titles taken in hand
}

var (
	// errNotNow: the row was added, ignored or changed since the list.
	errNotNow = errors.New("no longer listed as it was")
	// errAlbumNow: a music folder that reads as one album now.
	errAlbumNow = errors.New("it reads as one album now")
)

// runAddAll is the job. It takes the section's rows one at a time and adds
// each sure one as Add does; a row found since it started is taken in
// before it ends. A stop asked for waits for the title in hand.
func (s *Service) runAddAll(ctx context.Context, run *jobs.Run) error {
	var a AddAllArgs
	if err := run.Args(&a); err != nil {
		return err
	}
	tried := map[int64]bool{}
	var done addAllDone
	for {
		rows, err := s.addAllRows(ctx, a.Kind, tried)
		if err != nil {
			return err
		}
		if len(rows) == 0 {
			break
		}
		total := done.looked + len(rows)
		for _, r := range rows {
			if ctx.Err() != nil {
				// Stopped by the owner (or a shutdown, after which the job
				// runs again): what is done stays done.
				run.Progress(context.WithoutCancel(ctx), float64(done.looked)/float64(total), done.stopped(a.Kind, total))
				return nil
			}
			tried[r.ID] = true
			done.looked++
			run.Progress(ctx, float64(done.looked-1)/float64(total), fmt.Sprintf("Adding %d of %d · %s", done.looked, total, shownName(r)))
			// The title in hand is finished even when a stop is asked for:
			// half an add (an artist without its files) would be worse.
			err := s.addOne(context.WithoutCancel(ctx), r, a)
			var p *library.Problem
			isProblem := errors.As(err, &p)
			switch {
			case err == nil:
				done.added++
			case errors.Is(err, errNotNow):
				done.looked-- // added, ignored or changed meanwhile: not this run's
				total--
			case isProblem && p.Status == 502:
				// MusicBrainz (or TMDB) stopped answering: the rest wait for
				// the job's next try.
				run.Progress(ctx, float64(done.looked)/float64(total), done.summary(a.Kind, total))
				return fmt.Errorf("%s stopped answering after %d added: %s", provider(a.Kind), done.added, p.Detail)
			case isProblem && unsure(p):
				done.left++
				s.leaveUnsure(ctx, r, p)
			case errors.Is(err, errAlbumNow):
				done.left++ // the next look notes it as an album
			default:
				// Busy (being moved or imported), or a fault: it stays listed
				// as it was, and the next Add all or look tries it again.
				done.later++
				s.Log.Info("found on disk: add all left one for later", "name", r.Name, "err", err)
			}
		}
	}
	run.Progress(ctx, 1, done.summary(a.Kind, done.looked))
	s.Log.Info("found on disk: add all finished", "kind", a.Kind, "added", done.added, "left", done.left, "later", done.later)
	return nil
}

// addAllRows lists the section's rows Add all takes and hasn't tried.
func (s *Service) addAllRows(ctx context.Context, kind string, tried map[int64]bool) ([]dbgen.FoundOnDisk, error) {
	all, err := s.DB.Q.ListFound(ctx)
	if err != nil {
		return nil, fmt.Errorf("list found on disk: %w", err)
	}
	var out []dbgen.FoundOnDisk
	for _, r := range all {
		if r.Kind == kind && !tried[r.ID] && addAllTakes(r) {
			out = append(out, r)
		}
	}
	return out, nil
}

// unsure says whether an add's refusal means the match isn't sure: no
// artist of that name, more than one, or one the library has already.
func unsure(p *library.Problem) bool {
	return p.Field == "mbid" || p.Field == "tmdbId" || p.Status == 404 || p.Title == "Already in the library"
}

// addOne adds one row as Add does. A music folder is checked again: one
// that reads as an album now (its tracks changed since the look) is left for
// its own Add, never added as an artist by Add all.
func (s *Service) addOne(ctx context.Context, r dbgen.FoundOnDisk, a AddAllArgs) error {
	cur, err := s.DB.Q.GetFound(ctx, r.ID)
	if err != nil || !addAllTakes(cur) {
		return errNotNow
	}
	if cur.Kind == "music" {
		if _, ok := s.albumAt(ctx, filepath.FromSlash(cur.Path)); ok {
			return errAlbumNow
		}
	}
	_, err = s.Add(ctx, cur.ID, AddInput{Monitor: a.Monitor})
	return err
}

// leaveUnsure notes why an artist folder wasn't added, so the page says so
// and Automatic doesn't look it up again at every scan. A film's or a
// series' row already says how sure its match is.
func (s *Service) leaveUnsure(ctx context.Context, r dbgen.FoundOnDisk, p *library.Problem) {
	if r.Kind != "music" {
		return
	}
	note := notSure + strings.TrimSpace(p.Detail)
	if p.Fix != "" {
		note += " " + strings.TrimSpace(p.Fix)
	}
	if err := s.DB.Q.SetFoundGuess(ctx, dbgen.SetFoundGuessParams{ID: r.ID, Title: r.Title, Year: r.Year, Note: note}); err != nil {
		s.Log.Warn("found on disk: note why a folder wasn't added", "path", r.Path, "err", err)
	}
	s.changed()
}

// shownName is a row's name in the job's progress: the match, else the
// folder's or file's name.
func shownName(r dbgen.FoundOnDisk) string {
	if r.Kind != "music" && r.MatchTitle != "" {
		if r.MatchYear > 0 {
			return fmt.Sprintf("%s (%d)", r.MatchTitle, r.MatchYear)
		}
		return r.MatchTitle
	}
	return r.Name
}

func provider(kind string) string {
	if kind == "music" {
		return "MusicBrainz"
	}
	return "TMDB"
}

// noun is a section's titles: "artist folders", "films", "series".
func noun(kind string, n int) string {
	switch kind {
	case "music":
		return plural(n, "artist folder", "artist folders")
	case "tv":
		return "series"
	}
	return plural(n, "film", "films")
}

// summary is the job's last line: "Added 75 of 98 artist folders · 20 not
// sure, left listed with why".
func (d addAllDone) summary(kind string, total int) string {
	out := fmt.Sprintf("Added %d of %d %s", d.added, total, noun(kind, total))
	if d.left > 0 {
		out += fmt.Sprintf(" · %d not sure, left listed with why", d.left)
	}
	if d.later > 0 {
		out += fmt.Sprintf(" · %d couldn't be added just now and stay listed", d.later)
	}
	return out
}

// stopped is the last line when the owner stopped it: "Stopped: added 35
// of 98 artist folders; the rest stay listed".
func (d addAllDone) stopped(kind string, total int) string {
	return "Stopped: a" + strings.TrimPrefix(d.summary(kind, total), "A") + "; the rest stay listed"
}

// queueMusic is Automatic's part for music: the artist folders it hasn't
// tried are added by Add all's job (following the albums on disk, so
// nothing else downloads), since each takes MusicBrainz a few seconds.
func (s *Service) queueMusic(ctx context.Context) {
	if s.jobs == nil {
		return
	}
	rows, err := s.addAllRows(ctx, "music", nil)
	if err != nil || len(rows) == 0 {
		return
	}
	if _, err := s.StartAddAll(ctx, AddAllArgs{Kind: "music", Monitor: "existing"}, jobs.TriggerSystem); err != nil {
		s.Log.Warn("found on disk: queue the artist folders' adds", "err", err)
	}
}
