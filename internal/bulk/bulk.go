// Package bulk is F29 (v0.4.1): select many titles and change them
// together. Every change is planned first (a dry run says what will
// happen, in words, for the confirm dialog), then applied: the quick ones
// (quality profile, monitoring, subtitle profile) in one transaction with a
// History line per title and an Undo for a few minutes; the slow ones
// (search, refresh, delete) as a job with progress. Each leaves one
// Activity line (a job) with its summary.
package bulk

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/clock"
	"github.com/stayarrwhile/stayarrwhile/internal/db"
	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/events"
	"github.com/stayarrwhile/stayarrwhile/internal/jobs"
	"github.com/stayarrwhile/stayarrwhile/internal/library"
	"github.com/stayarrwhile/stayarrwhile/internal/quality"
)

// Kinds of title.
const (
	Films   = "film"
	Series  = "series"
	Artists = "artist"
)

// Actions.
const (
	ActProfile   = "profile"
	ActMonitored = "monitored"
	ActSubtitles = "subtitleProfile"
	ActSearch    = "search"
	ActRefresh   = "refresh"
	ActDelete    = "delete"
)

// Subtitle modes (as subtitles.Assign takes them).
const (
	SubInherit = "inherit" // the quality profile's
	SubNone    = "none"
	SubProfile = "profile"
)

// MaxSearch is the most titles one bulk search takes (as Search wanted).
const MaxSearch = 5000

// UndoFor is how long a change can be undone.
const UndoFor = 5 * time.Minute

// JobKind is the job a bulk change leaves in Activity (and runs the slow
// part of it).
const JobKind = "bulk_change"

// Change is the one change a bulk request makes.
type Change struct {
	Action            string `json:"action"`
	ProfileID         int64  `json:"profileId,omitempty"`
	Monitored         *bool  `json:"monitored,omitempty"`
	SubtitleMode      string `json:"subtitleMode,omitempty"`
	SubtitleProfileID int64  `json:"subtitleProfileId,omitempty"`
	DeleteFiles       bool   `json:"deleteFiles,omitempty"`
	// RootFolderID is where rootFolder moves them (item 104).
	RootFolderID int64 `json:"rootFolderId,omitempty"`
}

// Request is a bulk change: the titles (ids, or every film the Films
// grid's filters match) and the change.
type Request struct {
	Kind   string
	IDs    []int64
	Filter *library.PageQuery
	Change Change
	DryRun bool
	// Confirm is what the owner typed when the dialog asks (the count, for
	// a delete that removes files).
	Confirm string
}

// Skip is titles left as they are, and why.
type Skip struct {
	Reason string `json:"reason"`
	Count  int    `json:"count"`
}

// Result is the plan (dry run) or what was done.
type Result struct {
	Kind          string   `json:"kind"`
	Action        string   `json:"action"`
	Count         int      `json:"count"`
	Changes       int      `json:"changes"`
	Skipped       []Skip   `json:"skipped"`
	Sample        []string `json:"sample"`
	More          int      `json:"more"`
	Question      string   `json:"question"`
	Detail        string   `json:"detail"`
	Cost          string   `json:"cost"`
	Size          int64    `json:"size"`
	ConfirmLabel  string   `json:"confirmLabel"`
	TypeToConfirm string   `json:"typeToConfirm"`
	Done          bool     `json:"done"`
	Summary       string   `json:"summary"`
	UndoToken     string   `json:"undoToken"`
	UndoUntil     int64    `json:"undoUntil"`
	JobID         int64    `json:"jobId"`
}

// Problem is a refusal in plain words (the API turns it into a problem).
type Problem = library.Problem

// Service runs bulk changes.
type Service struct {
	DB       *db.DB
	Clock    clock.Clock
	Log      *slog.Logger
	Bus      *events.Bus
	Profiles *library.Profiles
	Films    *library.Films
	Jobs     *jobs.Queue
	// Recycle moves a file to the recycle bin (the importer's); nil: deletes
	// keep files.
	Recycle func(ctx context.Context, folder, path string) (string, error)
	// Do runs the per-title slow work (refresh, remove).
	Do Refresher
	// Upgrade search pacing, for the words ("20 every 12 hours").
	UpgradeBatch int
	UpgradeEvery time.Duration
	MissingEvery time.Duration

	// Moving titles to another root folder (item 104). Disk is the file
	// work (its zero value uses the disk); LockItem is the importer's own
	// lock for a film, series or album, held while its files move; Refresh
	// asks the media servers to look again at folders files left and
	// reached; Floor is the free-space floor in bytes.
	Disk     Disk
	LockItem func(kind string, id int64) (unlock func())
	Refresh  func(ctx context.Context, title string, files []string)
	Floor    func(ctx context.Context) int64

	mu   sync.Mutex
	undo map[string]undoRec
	// moving is each title whose move is queued or running, and where to.
	moving map[string]movingMark
}

type row struct {
	id        int64
	title     string
	profileID int64
	monitored bool
	size      int64
	sub       sub
	path      string
	rootID    *int64
}

type sub struct {
	mode      string
	profileID int64
}

type undoRec struct {
	kind   string
	action string
	until  time.Time
	prev   []row
	label  string
}

func noun(kind string, n int) string {
	switch kind {
	case Films:
		if n == 1 {
			return "1 film"
		}
		return fmt.Sprintf("%d films", n)
	case Series:
		return fmt.Sprintf("%d series", n)
	}
	if n == 1 {
		return "1 artist"
	}
	return fmt.Sprintf("%d artists", n)
}

// historyKind is the item kind a title's History lines use.
func historyKind(kind string) string { return kind }

// rows loads every title of a kind: what a bulk change reads and writes.
func (s *Service) rows(ctx context.Context, kind string) ([]row, error) {
	var out []row
	switch kind {
	case Films:
		rs, err := s.DB.Q.ListFilmBulkRows(ctx)
		if err != nil {
			return nil, fmt.Errorf("list films: %w", err)
		}
		for _, r := range rs {
			t := r.Title
			if r.Year > 0 {
				t += " (" + strconv.FormatInt(r.Year, 10) + ")"
			}
			out = append(out, row{id: r.ID, title: t, profileID: r.ProfileID, monitored: r.Monitored != 0, size: r.FileSize, path: r.Path, rootID: r.RootFolderID})
		}
	case Series:
		rs, err := s.DB.Q.ListSeriesBulkRows(ctx)
		if err != nil {
			return nil, fmt.Errorf("list series: %w", err)
		}
		for _, r := range rs {
			t := r.Title
			if r.Year > 0 {
				t += " (" + strconv.FormatInt(r.Year, 10) + ")"
			}
			out = append(out, row{id: r.ID, title: t, profileID: r.ProfileID, monitored: r.Monitored != 0, size: r.FileSize, path: r.Path, rootID: r.RootFolderID})
		}
	case Artists:
		rs, err := s.DB.Q.ListArtistBulkRows(ctx)
		if err != nil {
			return nil, fmt.Errorf("list artists: %w", err)
		}
		for _, r := range rs {
			out = append(out, row{id: r.ID, title: r.Name, profileID: r.ProfileID, monitored: r.Monitored != 0, size: r.FileSize, path: r.Path, rootID: r.RootFolderID})
		}
	default:
		return nil, &Problem{Status: 422, Title: "Unknown kind", Detail: "Bulk changes are for films, series and artists.", Fix: "Pick films, series or artists."}
	}
	if kind != Artists {
		as, err := s.DB.Q.ListSubtitleAssignments(ctx, kind)
		if err != nil {
			return nil, fmt.Errorf("list subtitle assignments: %w", err)
		}
		bySub := map[int64]sub{}
		for _, a := range as {
			if a.ProfileID == nil {
				bySub[a.TargetID] = sub{mode: SubNone}
			} else {
				bySub[a.TargetID] = sub{mode: SubProfile, profileID: *a.ProfileID}
			}
		}
		for i := range out {
			if v, ok := bySub[out[i].id]; ok {
				out[i].sub = v
			} else {
				out[i].sub = sub{mode: SubInherit}
			}
		}
	}
	return out, nil
}

// selection resolves the request's titles, in the grid's order; unknown
// ids are counted apart.
func (s *Service) selection(ctx context.Context, req Request, all []row) (sel []row, gone int, err error) {
	ids := req.IDs
	if len(ids) == 0 && req.Filter != nil {
		if req.Kind != Films {
			// Series and artists: every title on one profile ("Move titles…").
			// Every one (a default's "apply to the library"), or every one on
			// a profile ("Move titles…").
			if req.Filter.ProfileID == 0 {
				return all, 0, nil
			}
			for _, r := range all {
				if r.profileID == req.Filter.ProfileID {
					sel = append(sel, r)
				}
			}
			return sel, 0, nil
		}
		if s.Films == nil {
			return nil, 0, errors.New("films aren't set up")
		}
		if ids, err = s.Films.MatchingIDs(ctx, *req.Filter); err != nil {
			return nil, 0, err
		}
	}
	byID := make(map[int64]int, len(all))
	for i, r := range all {
		byID[r.id] = i
	}
	seen := map[int64]bool{}
	for _, id := range ids {
		if seen[id] {
			continue
		}
		seen[id] = true
		if i, ok := byID[id]; ok {
			sel = append(sel, all[i])
		} else {
			gone++
		}
	}
	return sel, gone, nil
}

// Run plans a bulk change and, unless it's a dry run, applies it.
func (s *Service) Run(ctx context.Context, req Request) (Result, error) {
	c := req.Change
	switch c.Action {
	case ActProfile, ActMonitored, ActSearch, ActRefresh, ActDelete, ActRootFolder:
	case ActSubtitles:
		if req.Kind == Artists {
			return Result{}, &Problem{Status: 422, Title: "No subtitles for music", Detail: "Subtitle profiles are for films and series.", Fix: "Pick another change.", Field: "change.action"}
		}
	default:
		return Result{}, &Problem{Status: 422, Title: "Unknown change", Detail: "Pick one change: profile, monitored, subtitleProfile, search, refresh, delete or rootFolder.",
			Fix: "Pick one of the seven.", Field: "change.action"}
	}
	all, err := s.rows(ctx, req.Kind)
	if err != nil {
		return Result{}, err
	}
	sel, gone, err := s.selection(ctx, req, all)
	if err != nil {
		return Result{}, err
	}
	if len(sel) == 0 {
		return Result{}, &Problem{Status: 422, Title: "Nothing selected", Detail: "None of those titles is in the library.", Fix: "Select some titles, then try again."}
	}
	p, err := s.plan(ctx, req, sel)
	if err != nil {
		return Result{}, err
	}
	if gone > 0 {
		p.res.Skipped = append(p.res.Skipped, Skip{Reason: "no longer in the library", Count: gone})
	}
	if req.DryRun {
		return p.res, nil
	}
	if p.res.TypeToConfirm != "" && strings.TrimSpace(req.Confirm) != p.res.TypeToConfirm {
		does := "deletes"
		if c.Action == ActRootFolder {
			does = "moves"
		}
		return p.res, &Problem{Status: 422, Title: "Type to confirm", Detail: fmt.Sprintf("This %s files: type %s to go ahead.", does, p.res.TypeToConfirm),
			Fix: "Type it exactly, then confirm.", Field: "confirm"}
	}
	if p.res.Changes == 0 {
		p.res.Done = true
		p.res.Summary = "Nothing to change: " + skipWords(p.res.Skipped)
		return p.res, nil
	}
	return s.apply(ctx, req, p)
}

type plan struct {
	res      Result
	change   []row
	toName   string
	toSub    sub
	subName  string
	fromName string
	dest     dbgen.RootFolder // rootFolder: where they move
}

// cutoffWords is a profile's cutoff in plain words, as " (1080p Blu-ray)",
// or nothing when it can't be read (polish's quality words, v0.4.1).
func (s *Service) cutoffWords(ctx context.Context, id int64) string {
	if s.Profiles == nil {
		return ""
	}
	p, err := s.Profiles.Get(ctx, id)
	if err != nil {
		return ""
	}
	if n := quality.Words(p.CutoffName()); n != "" {
		return " (" + n + ")"
	}
	return ""
}

func (s *Service) profileName(ctx context.Context, id int64) string {
	if r, err := s.DB.Q.GetQualityProfile(ctx, id); err == nil {
		return r.Name
	}
	return ""
}

func (s *Service) plan(ctx context.Context, req Request, sel []row) (plan, error) {
	c := req.Change
	n := len(sel)
	p := plan{res: Result{Kind: req.Kind, Action: c.Action, Count: n, Skipped: []Skip{}, Sample: []string{}}}
	skips := map[string]int{}
	var order []string
	skip := func(why string) {
		if skips[why] == 0 {
			order = append(order, why)
		}
		skips[why]++
	}
	what := noun(req.Kind, 0)
	what = strings.TrimPrefix(what, "0 ")
	switch c.Action {
	case ActProfile:
		dest, err := s.DB.Q.GetQualityProfile(ctx, c.ProfileID)
		if err != nil {
			return p, &Problem{Status: 422, Title: "Unknown profile", Detail: "That quality profile doesn't exist.", Fix: "Pick a profile from the list.", Field: "change.profileId"}
		}
		if (dest.Kind == "music") != (req.Kind == Artists) {
			return p, &Problem{Status: 422, Title: "Not the same kind", Detail: "Music needs a music profile, and films and series a film or series one.",
				Fix: "Pick a profile of the same kind.", Field: "change.profileId"}
		}
		p.toName = dest.Name
		from := map[int64]bool{}
		for _, r := range sel {
			if r.profileID == c.ProfileID {
				skip("already on " + dest.Name)
				continue
			}
			from[r.profileID] = true
			p.change = append(p.change, r)
		}
		k := len(p.change)
		if len(from) == 1 {
			for id := range from {
				p.fromName = s.profileName(ctx, id)
			}
		}
		if p.fromName != "" {
			p.res.Question = fmt.Sprintf("Move %s from %s to %s?", noun(req.Kind, k), p.fromName, dest.Name)
		} else {
			p.res.Question = fmt.Sprintf("Move %s to %s?", noun(req.Kind, k), dest.Name)
		}
		p.res.ConfirmLabel = "Move " + noun(req.Kind, k)
		switch req.Kind {
		case Films:
			p.res.Detail = fmt.Sprintf("StayArrwhile then checks them against %s: films below its cutoff%s go first in the upgrade search (%s), and those with no file stay with the missing search.",
				dest.Name, s.cutoffWords(ctx, dest.ID), s.upgradePace())
		case Series:
			p.res.Detail = fmt.Sprintf("Their episodes are checked against %s at the next missing and upgrade searches.", dest.Name)
		default:
			p.res.Detail = fmt.Sprintf("Their albums are checked against %s at the next missing and upgrade searches.", dest.Name)
		}
		p.res.Cost = "Upgrades those searches find are downloaded."
	case ActMonitored:
		if c.Monitored == nil {
			return p, &Problem{Status: 422, Title: "Monitored on or off?", Detail: "Say whether to monitor them or stop.", Fix: "Send monitored: true or false.", Field: "change.monitored"}
		}
		on := *c.Monitored
		for _, r := range sel {
			if r.monitored == on {
				if on {
					skip("already monitored")
				} else {
					skip("already not monitored")
				}
				continue
			}
			p.change = append(p.change, r)
		}
		k := len(p.change)
		if on {
			p.res.Question = fmt.Sprintf("Monitor %s?", noun(req.Kind, k))
			p.res.ConfirmLabel = "Monitor " + noun(req.Kind, k)
			p.res.Detail = fmt.Sprintf("What's missing is searched for by the missing search (%s), and new releases are grabbed as they appear.", s.missingPace())
			p.res.Cost = "Downloads follow for what's found."
		} else {
			p.res.Question = fmt.Sprintf("Stop monitoring %s?", noun(req.Kind, k))
			p.res.ConfirmLabel = "Stop monitoring " + noun(req.Kind, k)
			p.res.Detail = "StayArrwhile stops searching for them and upgrading them. Their files stay on disk."
		}
	case ActSubtitles:
		to := sub{mode: c.SubtitleMode}
		switch c.SubtitleMode {
		case SubInherit, SubNone:
		case SubProfile:
			sp, err := s.DB.Q.GetSubtitleProfile(ctx, c.SubtitleProfileID)
			if err != nil {
				return p, &Problem{Status: 422, Title: "Unknown subtitle profile", Detail: "That subtitle profile doesn't exist.", Fix: "Pick one from the list.", Field: "change.subtitleProfileId"}
			}
			to.profileID = sp.ID
			p.subName = sp.Name
		default:
			return p, &Problem{Status: 422, Title: "Which subtitles?", Detail: "Pick a subtitle profile, none, or the quality profile's.", Fix: "Send subtitleMode profile, none or inherit.", Field: "change.subtitleMode"}
		}
		p.toSub = to
		for _, r := range sel {
			if r.sub == to {
				skip("already set that way")
				continue
			}
			p.change = append(p.change, r)
		}
		k := len(p.change)
		switch to.mode {
		case SubProfile:
			p.res.Question = fmt.Sprintf("Use the %s subtitle profile for %s?", p.subName, noun(req.Kind, k))
			p.res.ConfirmLabel = fmt.Sprintf("Use %s for %s", p.subName, noun(req.Kind, k))
			p.res.Detail = "Subtitles they lack are searched for by the subtitle search, a hundred searches every six hours."
		case SubNone:
			p.res.Question = fmt.Sprintf("Want no subtitles for %s?", noun(req.Kind, k))
			p.res.ConfirmLabel = "No subtitles for " + noun(req.Kind, k)
			p.res.Detail = "No subtitles are searched for them. Subtitles already on disk stay."
		default:
			p.res.Question = fmt.Sprintf("Let %s use their quality profile's subtitles?", noun(req.Kind, k))
			p.res.ConfirmLabel = "Use the quality profile's for " + noun(req.Kind, k)
			p.res.Detail = "Each then follows the subtitle profile its quality profile names, or the default."
		}
	case ActSearch:
		if n > MaxSearch {
			return p, &Problem{Status: 422, Title: "Too many to search at once", Detail: fmt.Sprintf("Search at most %d at a time.", MaxSearch), Fix: "Select fewer, or let the missing search pace them."}
		}
		p.change = sel
		p.res.Question = fmt.Sprintf("Search for %s now?", noun(req.Kind, n))
		p.res.ConfirmLabel = "Search " + noun(req.Kind, n)
		p.res.Detail = "One after another, within each indexer's limits."
		p.res.Cost = "Downloads follow for what's found."
	case ActRefresh:
		p.change = sel
		source := "TMDB"
		if req.Kind == Artists {
			source = "MusicBrainz (one request a second, so this takes a while)"
		}
		p.res.Question = fmt.Sprintf("Refresh %s from %s?", noun(req.Kind, n), source)
		p.res.ConfirmLabel = "Refresh " + noun(req.Kind, n)
		p.res.Detail = "Titles, dates, artwork and track lists are read again. Nothing is searched or downloaded."
	case ActDelete:
		p.change = sel
		var size int64
		for _, r := range sel {
			size += r.size
		}
		files := c.DeleteFiles && req.Kind != Artists && s.Recycle != nil
		p.res.Question = fmt.Sprintf("Remove %s from StayArrwhile?", noun(req.Kind, n))
		p.res.ConfirmLabel = "Remove " + noun(req.Kind, n)
		switch {
		case files:
			p.res.Size = size
			p.res.Detail = "Their files go to the recycle bin, and Plex and Jellyfin stop finding them."
			p.res.Cost = fmt.Sprintf("Moves %s of files to the recycle bin.", humanBytes(size))
			p.res.ConfirmLabel += " and their files"
			p.res.TypeToConfirm = strconv.Itoa(n)
		case req.Kind == Artists && c.DeleteFiles:
			p.res.Detail = "An artist's files stay on disk: remove them in the folder yourself if you want them gone."
		default:
			p.res.Detail = "Their files stay on disk, and Plex and Jellyfin keep playing them."
		}
	case ActRootFolder:
		if err := s.planMove(ctx, req, sel, &p, skip); err != nil {
			return p, err
		}
	}
	for _, why := range order {
		p.res.Skipped = append(p.res.Skipped, Skip{Reason: why, Count: skips[why]})
	}
	p.res.Changes = len(p.change)
	for i, r := range p.change {
		if i == 5 {
			p.res.More = len(p.change) - 5
			break
		}
		p.res.Sample = append(p.res.Sample, r.title)
	}
	_ = what
	return p, nil
}

// pace says how a schedule takes them: "20 every 12 hours", or that it's
// switched off (System · Schedules).
func (s *Service) pace(kind string, fallback time.Duration) string {
	b := s.UpgradeBatch
	if b <= 0 {
		b = 20
	}
	every := fallback
	if sc, err := s.DB.Q.GetSchedule(context.Background(), kind); err == nil {
		if sc.Enabled == 0 {
			return "which is switched off under System · Schedules"
		}
		if sc.IntervalS > 0 {
			every = time.Duration(sc.IntervalS) * time.Second
		}
	}
	return fmt.Sprintf("%d every %s", b, hours(every))
}

func (s *Service) upgradePace() string { return s.pace("upgrade_search", s.UpgradeEvery) }

func (s *Service) missingPace() string { return s.pace("missing_search", s.MissingEvery) }

func hours(d time.Duration) string {
	h := int(d.Hours())
	switch {
	case h == 1:
		return "hour"
	case h >= 1:
		return fmt.Sprintf("%d hours", h)
	}
	return fmt.Sprintf("%d minutes", int(d.Minutes()))
}

func humanBytes(n int64) string {
	switch {
	case n >= 1<<40:
		return fmt.Sprintf("%.1f TB", float64(n)/(1<<40))
	case n >= 1<<30:
		return fmt.Sprintf("%.1f GB", float64(n)/(1<<30))
	case n >= 1<<20:
		return fmt.Sprintf("%.0f MB", float64(n)/(1<<20))
	}
	return fmt.Sprintf("%d KB", n>>10)
}

func skipWords(sk []Skip) string {
	var out []string
	for _, k := range sk {
		out = append(out, fmt.Sprintf("%d %s", k.Count, k.Reason))
	}
	return strings.Join(out, " · ")
}

// apply makes the change.
func (s *Service) apply(ctx context.Context, req Request, p plan) (Result, error) {
	res := p.res
	res.Done = true
	k := len(p.change)
	switch req.Change.Action {
	case ActProfile, ActMonitored, ActSubtitles:
		if err := s.write(ctx, req.Kind, req.Change.Action, p.change, func(r row) row {
			switch req.Change.Action {
			case ActProfile:
				r.profileID = req.Change.ProfileID
			case ActMonitored:
				r.monitored = *req.Change.Monitored
			case ActSubtitles:
				r.sub = p.toSub
			}
			return r
		}, false); err != nil {
			return res, err
		}
		switch req.Change.Action {
		case ActProfile:
			res.Summary = fmt.Sprintf("Moved %s to %s", noun(req.Kind, k), p.toName)
		case ActMonitored:
			if *req.Change.Monitored {
				res.Summary = "Monitored " + noun(req.Kind, k)
			} else {
				res.Summary = "Stopped monitoring " + noun(req.Kind, k)
			}
		case ActSubtitles:
			switch p.toSub.mode {
			case SubProfile:
				res.Summary = fmt.Sprintf("%s now use the %s subtitle profile", noun(req.Kind, k), p.subName)
			case SubNone:
				res.Summary = fmt.Sprintf("%s now want no subtitles", noun(req.Kind, k))
			default:
				res.Summary = fmt.Sprintf("%s now use their quality profile's subtitles", noun(req.Kind, k))
			}
		}
		if len(res.Skipped) > 0 {
			res.Summary += " · " + skipWords(res.Skipped)
		}
		res.UndoToken, res.UndoUntil = s.remember(req.Kind, req.Change.Action, p.change, res.Summary)
	case ActSearch:
		res.Summary = "Searching " + noun(req.Kind, k)
	case ActRefresh:
		res.Summary = "Refreshing " + noun(req.Kind, k)
	case ActDelete:
		res.Summary = "Removing " + noun(req.Kind, k)
		if res.TypeToConfirm != "" {
			res.Summary += " and their files"
		}
	case ActRootFolder:
		res.Summary = fmt.Sprintf("Moving %s to %s", noun(req.Kind, k), slashPath(p.dest.Path))
	}
	ids := make([]int64, 0, k)
	for _, r := range p.change {
		ids = append(ids, r.id)
	}
	if req.Change.Action == ActRootFolder {
		// The move is the job: without it nothing would happen.
		if s.Jobs == nil {
			return res, errors.New("moving files isn't set up")
		}
		s.markMoving(req.Kind, ids, slashPath(p.dest.Path))
		v, _, err := s.Jobs.Enqueue(ctx, MoveJobKind, followArgs{Kind: req.Kind, Action: ActRootFolder, IDs: ids, Summary: res.Summary, RootFolderID: p.dest.ID},
			jobs.EnqueueOptions{Trigger: jobs.TriggerManual, Priority: 10})
		if err != nil {
			s.unmarkMoving(req.Kind, ids, 0)
			return res, fmt.Errorf("queue the move: %w", err)
		}
		s.movingJob(req.Kind, ids, v.ID)
		res.JobID = v.ID
		s.Log.Info("bulk change", "kind", req.Kind, "action", ActRootFolder, "titles", k, "summary", res.Summary)
		return res, nil
	}
	if s.Jobs != nil {
		v, _, err := s.Jobs.Enqueue(ctx, JobKind, followArgs{Kind: req.Kind, Action: req.Change.Action, IDs: ids, Summary: res.Summary,
			DeleteFiles: res.TypeToConfirm != ""}, jobs.EnqueueOptions{Trigger: jobs.TriggerManual, Priority: 10})
		if err != nil {
			s.Log.Warn("bulk change: the follow-up job wasn't queued", "action", req.Change.Action, "err", err)
		} else {
			res.JobID = v.ID
		}
	}
	s.Log.Info("bulk change", "kind", req.Kind, "action", req.Change.Action, "titles", k, "summary", res.Summary)
	return res, nil
}

// write sets one field on many titles in one transaction, with a History
// line for each. set gives each title's new values.
func (s *Service) write(ctx context.Context, kind, action string, rows []row, set func(row) row, undo bool) error {
	now := s.Clock.Now().UnixMilli()
	names := map[int64]string{}
	name := func(id int64) string {
		if n, ok := names[id]; ok {
			return n
		}
		names[id] = s.profileName(ctx, id)
		return names[id]
	}
	subName := func(v sub) string {
		switch v.mode {
		case SubNone:
			return "none"
		case SubInherit:
			return "the quality profile's"
		}
		if sp, err := s.DB.Q.GetSubtitleProfile(ctx, v.profileID); err == nil {
			return sp.Name
		}
		return ""
	}
	err := s.DB.Tx(ctx, func(q *dbgen.Queries) error {
		for _, r := range rows {
			next := set(r)
			data := map[string]any{"what": action, "bulk": true}
			if undo {
				data["undo"] = true
			}
			switch action {
			case ActProfile:
				var err error
				switch kind {
				case Films:
					err = q.SetFilmProfileBulk(ctx, dbgen.SetFilmProfileBulkParams{ID: r.id, ProfileID: next.profileID})
				case Series:
					err = q.SetSeriesProfileBulk(ctx, dbgen.SetSeriesProfileBulkParams{ID: r.id, ProfileID: next.profileID})
				default:
					err = q.SetArtistProfileBulk(ctx, dbgen.SetArtistProfileBulkParams{ID: r.id, ProfileID: next.profileID})
				}
				if err != nil {
					return err
				}
				data["from"], data["to"] = name(r.profileID), name(next.profileID)
			case ActMonitored:
				m := int64(0)
				if next.monitored {
					m = 1
				}
				var err error
				switch kind {
				case Films:
					err = q.SetFilmMonitoredBulk(ctx, dbgen.SetFilmMonitoredBulkParams{ID: r.id, Monitored: m})
				case Series:
					err = q.SetSeriesMonitoredBulk(ctx, dbgen.SetSeriesMonitoredBulkParams{ID: r.id, Monitored: m})
				default:
					err = q.SetArtistMonitoredBulk(ctx, dbgen.SetArtistMonitoredBulkParams{ID: r.id, Monitored: m})
				}
				if err != nil {
					return err
				}
				data["from"], data["to"] = r.monitored, next.monitored
			case ActSubtitles:
				var err error
				switch next.sub.mode {
				case SubInherit:
					err = q.ClearSubtitleAssignment(ctx, dbgen.ClearSubtitleAssignmentParams{TargetKind: kind, TargetID: r.id})
				case SubNone:
					err = q.SetSubtitleAssignment(ctx, dbgen.SetSubtitleAssignmentParams{TargetKind: kind, TargetID: r.id})
				default:
					pid := next.sub.profileID
					err = q.SetSubtitleAssignment(ctx, dbgen.SetSubtitleAssignmentParams{TargetKind: kind, TargetID: r.id, ProfileID: &pid})
				}
				if err != nil {
					return err
				}
				data["from"], data["to"] = subName(r.sub), subName(next.sub)
			}
			dj, _ := json.Marshal(data)
			h := dbgen.AddHistoryParams{At: now, ItemKind: historyKind(kind), ItemID: r.id, Event: "changed", SourceTitle: r.title, DataJson: string(dj)}
			switch kind {
			case Series:
				h.SeriesID = r.id
			case Artists:
				h.ArtistID = r.id
			}
			if _, err := q.AddHistory(ctx, h); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("bulk change: %w", err)
	}
	if s.Bus != nil {
		s.Bus.Publish(library.EventItemUpdated, events.Everyone, library.ItemEvent{Kind: kind})
	}
	return nil
}

func (s *Service) remember(kind, action string, prev []row, label string) (string, int64) {
	b := make([]byte, 12)
	if _, err := rand.Read(b); err != nil {
		return "", 0
	}
	tok := hex.EncodeToString(b)
	until := s.Clock.Now().Add(UndoFor)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.undo == nil {
		s.undo = map[string]undoRec{}
	}
	for k, u := range s.undo {
		if s.Clock.Now().After(u.until) {
			delete(s.undo, k)
		}
	}
	s.undo[tok] = undoRec{kind: kind, action: action, until: until, prev: append([]row(nil), prev...), label: label}
	return tok, until.UnixMilli()
}

// ErrUndoGone means the change can no longer be undone.
var ErrUndoGone = errors.New("that change can't be undone any more")

// Undo puts back what a bulk change of profile, monitoring or subtitle
// profile changed, within a few minutes of it.
func (s *Service) Undo(ctx context.Context, token string) (Result, error) {
	s.mu.Lock()
	u, ok := s.undo[token]
	if ok {
		delete(s.undo, token)
	}
	s.mu.Unlock()
	if !ok || s.Clock.Now().After(u.until) {
		return Result{}, &Problem{Status: 410, Title: "Too late to undo", Detail: "Undo lasts a few minutes after a change.", Fix: "Make the change again the other way."}
	}
	all, err := s.rows(ctx, u.kind)
	if err != nil {
		return Result{}, err
	}
	now := map[int64]row{}
	for _, r := range all {
		now[r.id] = r
	}
	var cur []row
	prev := map[int64]row{}
	for _, p := range u.prev {
		if r, ok := now[p.id]; ok {
			cur = append(cur, r)
			prev[p.id] = p
		}
	}
	sort.Slice(cur, func(i, j int) bool { return cur[i].id < cur[j].id })
	if err := s.write(ctx, u.kind, u.action, cur, func(r row) row {
		p := prev[r.id]
		switch u.action {
		case ActProfile:
			if _, err := s.DB.Q.GetQualityProfile(ctx, p.profileID); err != nil {
				return r // the old profile is gone: it stays where it is
			}
			r.profileID = p.profileID
		case ActMonitored:
			r.monitored = p.monitored
		case ActSubtitles:
			r.sub = p.sub
		}
		return r
	}, true); err != nil {
		return Result{}, err
	}
	res := Result{Kind: u.kind, Action: u.action, Count: len(cur), Changes: len(cur), Done: true, Skipped: []Skip{}, Sample: []string{},
		Summary: "Undone: " + u.label}
	if s.Jobs != nil {
		if v, _, err := s.Jobs.Enqueue(ctx, JobKind, followArgs{Kind: u.kind, Action: "undo", Summary: res.Summary},
			jobs.EnqueueOptions{Trigger: jobs.TriggerManual, Priority: 10}); err == nil {
			res.JobID = v.ID
		}
	}
	s.Log.Info("bulk change undone", "kind", u.kind, "action", u.action, "titles", len(cur))
	return res, nil
}
