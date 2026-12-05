// Package requests is the household's request flow (the Seerr
// replacement): asking for a film or series (from ⌘K, the phone or a Plex
// watchlist), quotas per kind and period, auto-approve, approve or decline
// with a note, per-season series requests, duplicates merged as "Me too",
// and the states pending → approved → searching → available / failed,
// kept in step with the library by listening to import events.
package requests

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/clock"
	"github.com/stayarrwhile/stayarrwhile/internal/db"
	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/events"
	"github.com/stayarrwhile/stayarrwhile/internal/jobs"
	"github.com/stayarrwhile/stayarrwhile/internal/library"
	"github.com/stayarrwhile/stayarrwhile/internal/metadata/tmdb"
	"github.com/stayarrwhile/stayarrwhile/internal/users"
)

// Events.
const (
	EventCreated   = "request.created"
	EventDecided   = "request.decided"
	EventAvailable = "request.available"
	EventChanged   = "request.changed"
)

// States.
const (
	Pending   = "pending"
	Approved  = "approved"
	Declined  = "declined"
	Searching = "searching"
	Available = "available"
	Failed    = "failed"
)

// Service runs requests.
type Service struct {
	DB    *db.DB
	Clock clock.Clock
	Bus   *events.Bus
	Log   *slog.Logger
	Users *users.Service
	// failMark, in tests, turns a carried item's mark down (item 168).
	failMark func(dbgen.MigrateItem) error
	Films    *library.Films
	Series   *library.Series
	TMDB     *tmdb.Client
	Jobs     *jobs.Queue
	// Zone formats "Tue 24 Nov" in the household's time zone.
	Zone *time.Location

	// createMu holds the duplicate and quota checks together with the save.
	createMu sync.Mutex
}

func (s *Service) zone() *time.Location {
	if s.Zone != nil {
		return s.Zone
	}
	return time.Local
}

func problem(status int, title, detail, fix string) error {
	return &library.Problem{Status: status, Title: title, Detail: detail, Fix: fix}
}

// NewRequest is what someone asks for.
type NewRequest struct {
	Kind      string  `json:"kind"` // film | series
	TMDbID    int     `json:"tmdbId"`
	Seasons   []int   `json:"seasons"`
	ProfileID int64   `json:"profileId"`
	Source    string  `json:"source"` // web | phone | palette | watchlist
	Note      string  `json:"note"`
	Meta      *Lookup `json:"-"` // pre-fetched details (watchlist sync)
	// "Add with…" (item 56, v0.3.2), owners and admins only.
	Options
	// OnBehalfOf is the person it is asked for: it is their request.
	OnBehalfOf int64 `json:"onBehalfOf"`
	// Remember keeps these choices as the actor's last for the kind.
	Remember bool `json:"remember"`
}

// Lookup is what the request needs to know about a title.
type Lookup struct {
	Kind          string
	TMDbID        int
	Title         string
	Year          int
	PosterPath    string
	Certification string
	// In the library already:
	ItemID    int64
	Monitored bool
	HasFile   bool
	// SearchNote: why the last automatic search grabbed nothing.
	SearchNote string
	// For series: seasons with episodes, and which are monitored.
	Seasons []int
}

// Created is the answer to Create.
type Created struct {
	Request View `json:"request"`
	// Merged means someone had already asked: the asker was added as "Me too".
	Merged bool `json:"merged"`
}

// lookup fetches a title from the library or TMDB.
func (s *Service) lookup(ctx context.Context, kind string, tmdbID int) (Lookup, error) {
	if l, ok := s.fromLibrary(ctx, kind, tmdbID); ok {
		return l, nil
	}
	country := s.Users.Country(ctx)
	l := Lookup{Kind: kind, TMDbID: tmdbID}
	switch kind {
	case "film":
		m, err := s.TMDB.Movie(ctx, tmdbID)
		if err != nil {
			return l, s.tmdbProblem(err)
		}
		l.Title, l.Year, l.PosterPath, l.Certification = m.Title, m.Year(), m.PosterPath, m.Dates(country).Certification
	case "series":
		t, err := s.TMDB.TV(ctx, tmdbID)
		if err != nil {
			return l, s.tmdbProblem(err)
		}
		l.Title, l.Year, l.PosterPath, l.Certification = t.Name, t.Year(), t.PosterPath, t.Certification(country)
		for _, se := range t.Seasons {
			if se.SeasonNumber > 0 {
				l.Seasons = append(l.Seasons, se.SeasonNumber)
			}
		}
	default:
		return l, &library.Problem{Status: 422, Title: "Films and series only", Detail: "Music requests arrive with the music library.", Fix: "", Field: "kind"}
	}
	return l, nil
}

func (s *Service) tmdbProblem(err error) error {
	switch {
	case errors.Is(err, tmdb.ErrNotFound):
		return problem(404, "Not on TMDB", "TMDB doesn't know that title.", "Search by name instead.")
	case errors.Is(err, tmdb.ErrNoKey):
		return problem(503, "TMDB isn't set up", "StayArrwhile can't look titles up until the owner adds a TMDB key.", "Ask the owner to add it under Settings · General.")
	}
	return problem(502, "TMDB didn't answer", "Couldn't look the title up just now.", "Try again in a moment.")
}

// Quota errors carry the reset time.
type QuotaError struct {
	Kind     string
	Limit    int
	ResetsAt time.Time
}

func (e *QuotaError) Error() string { return "quota used up" }

func kindPerm(kind string) string {
	switch kind {
	case "film":
		return users.PermRequestFilm
	case "series":
		return users.PermRequestSeries
	}
	return users.PermRequestMusic
}

func kindWord(kind string, n int) string {
	w := map[string]string{"film": "film", "series": "series", "music": "album"}[kind]
	if n != 1 && kind != "series" {
		w += "s"
	}
	return w
}

// Create asks for a title on behalf of actor. Duplicates of an open
// request become a "Me too" vote (no quota used). Auto-approved accounts
// (and the owner and admins) skip the queue.
func (s *Service) Create(ctx context.Context, actor users.User, in NewRequest) (Created, error) {
	if in.Kind != "film" && in.Kind != "series" {
		return Created{}, &library.Problem{Status: 422, Title: "Films and series only", Detail: "Pick a film or a series.", Fix: "", Field: "kind"}
	}
	if in.TMDbID <= 0 {
		return Created{}, &library.Problem{Status: 422, Title: "Pick a title", Detail: "That request doesn't name a title.", Fix: "Search for it first.", Field: "tmdbId"}
	}
	if actor.Suspended {
		return Created{}, problem(403, "Account suspended", "Your account is suspended, so it can't ask for anything.", "Ask the owner.")
	}
	if !actor.Can(kindPerm(in.Kind)) {
		return Created{}, problem(403, "Not switched on for you", fmt.Sprintf("Your account can't ask for %s.", kindWord(in.Kind, 2)), "Ask the owner to switch it on.")
	}
	// "Add with…": how it is got, and who it is for, are the owner's and
	// admins' to choose. The actor stays who decides; asker is whose
	// request it is.
	asker := actor
	if in.OnBehalfOf != 0 || in.set() {
		if !actor.IsAdmin() {
			return Created{}, problem(403, "Not available to your account", "Only the owner and admins can choose the folder, how it is followed, or who it is for.", "Ask without those choices.")
		}
		if err := s.checkFolder(ctx, in.Kind, in.RootFolderID); err != nil {
			return Created{}, err
		}
	}
	if in.OnBehalfOf != 0 && in.OnBehalfOf != actor.ID {
		who, err := s.Users.Get(ctx, in.OnBehalfOf)
		if err != nil || who.Suspended {
			return Created{}, &library.Problem{Status: 422, Title: "Unknown person", Detail: "That person isn't one of the household's accounts.", Fix: "Pick someone from the list.", Field: "onBehalfOf"}
		}
		asker = who
	}
	l := Lookup{}
	if in.Meta != nil {
		l = *in.Meta
	} else {
		var err error
		if l, err = s.lookup(ctx, in.Kind, in.TMDbID); err != nil {
			return Created{}, err
		}
	}
	country := s.Users.Country(ctx)
	if asker.Role == users.RoleKids && !users.CertAllowed(country, asker.MaxCertification, l.Certification) {
		if asker.ID != actor.ID {
			return Created{}, problem(403, "Above their age limit", "That title is above "+asker.DisplayName+"'s age limit, so they couldn't see it.", "Add it for yourself, or raise their limit in People.")
		}
		return Created{}, problem(403, "Not available for this account", "That title is above this account's age limit.", "Ask a grown-up.")
	}
	if l.HasFile {
		return Created{}, problem(409, "Already in the library", l.Title+" is already here, ready to watch.", "Find it under Films.")
	}
	seasons := normSeasons(in.Seasons)
	// From "has anyone asked already?" and the quota to the request being
	// saved, one request at a time: the same request sent twice at the same
	// moment was saved twice, past the quota (v0.2.3, hardening R6).
	s.createMu.Lock()
	saved := sync.OnceFunc(s.createMu.Unlock)
	defer saved()
	// "Me too": someone already asked.
	if open, err := s.DB.Q.FindOpenRequest(ctx, dbgen.FindOpenRequestParams{Kind: in.Kind, TmdbID: int64(in.TMDbID)}); err == nil &&
		(in.Kind == "film" || sameSeasons(open.SeasonsJson, seasons)) {
		if open.UserID == asker.ID {
			if asker.ID != actor.ID {
				return Created{}, problem(409, "Already asked for", asker.DisplayName+" has asked for "+open.Title+" already.", "See it under Requests.")
			}
			return Created{}, problem(409, "You already asked", "You asked for "+open.Title+" already.", "See it under Requests.")
		}
		approve := actor.AutoApprove && s.canDecide(actor) && open.Status == Pending
		if approve && in.ProfileID != 0 {
			// The profile the Add chose is the approval's, so it is checked
			// as Approve checks it (item 158 Q-3).
			if !actor.IsAdmin() && !actor.AllowsProfile(in.ProfileID) {
				return Created{}, &library.Problem{Status: 403, Title: "Profile not allowed", Detail: "Your account can't approve with that quality profile.", Fix: "Pick one of your allowed profiles, or leave the request's own.", Field: "profileId"}
			}
			if err := library.ProfileFor(ctx, s.DB.Q, in.ProfileID, in.Kind); err != nil {
				return Created{}, err
			}
		}
		if err := s.DB.Q.AddVote(ctx, dbgen.AddVoteParams{RequestID: open.ID, UserID: asker.ID, Source: or(in.Source, "web"), Now: s.Clock.Now().UnixMilli()}); err != nil {
			return Created{}, fmt.Errorf("add vote: %w", err)
		}
		s.Log.Info("request vote added", "request_id", open.ID, "user_id", asker.ID)
		// An Add from someone whose requests are approved at once and who may
		// decide requests (the owner, an admin, an approver) is a yes, not
		// only a "Me too": it approves the pending request it joins, so the
		// title is added and searched. A vote alone left it waiting for a yes
		// the owner thought they had given (field notes item 109: the owner's
		// Add on Wren, which a member had asked for, added nothing). Anyone
		// else's Me too is a vote: approving other people's requests is its
		// own permission (R7-7), and the asker's quota pays for theirs.
		// The Add's own choices, its profile, folder and how the title is
		// followed, are laid over the request's, as Approve with… does
		// (item 158 Q-3): approving with the asker's added the title in
		// their profile, followed and searched, whatever the owner chose.
		if approve {
			if in.set() {
				merged := optionsOf(open).Merge(in.Options)
				if err := s.DB.Q.SetRequestOptions(ctx, dbgen.SetRequestOptionsParams{ID: open.ID, OptionsJson: merged.json(), AddedBy: open.AddedBy}); err != nil {
					return Created{}, fmt.Errorf("save request options: %w", err)
				}
				open.OptionsJson = merged.json()
			}
			saved()
			if in.Remember {
				pid := in.ProfileID
				if pid == 0 && open.ProfileID != nil {
					pid = *open.ProfileID
				}
				s.remember(ctx, actor, in.Kind, pid, in.Options)
			}
			if decided, err := s.decide(ctx, actor, open, true, in.ProfileID, "", true); err != nil {
				s.Log.Warn("approving the request this Add joined failed; it stays pending", "request_id", open.ID, "err", err)
			} else {
				open = decided
			}
		}
		v, err := s.View(ctx, actor, open)
		if err != nil {
			return Created{}, err
		}
		s.publish(EventChanged, open, nil)
		return Created{Request: v, Merged: true}, nil
	}
	if in.Kind == "series" && l.ItemID != 0 && len(seasons) == 0 && l.Monitored {
		return Created{}, problem(409, "Already in the library", l.Title+" is already in the library and being followed.", "Ask for a missing season instead.")
	}
	// Quota (read fresh: a watchlist sync asks for several titles in a row).
	q := actor.QuotaFor(in.Kind)
	if fresh, err := s.Users.Get(ctx, actor.ID); err == nil {
		q = fresh.QuotaFor(in.Kind)
	}
	if !actor.IsAdmin() && q.Limit >= 0 && q.Used >= q.Limit {
		return Created{}, &QuotaError{Kind: in.Kind, Limit: q.Limit, ResetsAt: time.UnixMilli(q.ResetsAt)}
	}
	// Profile.
	pid := in.ProfileID
	if pid == 0 {
		// The default for the kind (Profiles · Defaults, v0.2.1) when the
		// account may use it; else the account's first allowed profile.
		if def := s.defaultProfile(ctx, in.Kind); def != 0 && len(actor.AllowedProfiles) > 0 && actor.AllowsProfile(def) {
			pid = def
		} else {
			pid = s.firstFitting(ctx, actor.AllowedProfiles, in.Kind)
		}
	}
	if pid == 0 && actor.IsAdmin() {
		pid = s.defaultProfile(ctx, in.Kind)
	}
	if pid == 0 {
		return Created{}, problem(422, "No profile allowed", "Your account has no quality profile to request with.", "Ask the owner to allow one.")
	}
	if !actor.AllowsProfile(pid) {
		return Created{}, &library.Problem{Status: 403, Title: "Profile not allowed", Detail: "Your account can't request with that quality profile.", Fix: "Pick one of your allowed profiles.", Field: "profileId"}
	}
	if err := library.ProfileFor(ctx, s.DB.Q, pid, in.Kind); err != nil {
		return Created{}, err
	}
	seasonsJSON, _ := json.Marshal(nonNilInts(seasons))
	var item *int64
	if l.ItemID != 0 {
		item = &l.ItemID
	}
	source := or(in.Source, "web")
	r, err := s.DB.Q.CreateRequest(ctx, dbgen.CreateRequestParams{UserID: asker.ID, Kind: in.Kind, TmdbID: int64(in.TMDbID),
		Title: l.Title, Year: int64(l.Year), PosterPath: l.PosterPath, Certification: l.Certification, SeasonsJson: string(seasonsJSON),
		ItemID: item, ProfileID: &pid, Status: Pending, Source: source, Note: strings.TrimSpace(in.Note), Now: s.Clock.Now().UnixMilli()})
	if err != nil {
		return Created{}, fmt.Errorf("save request: %w", err)
	}
	if in.set() || asker.ID != actor.ID {
		addedBy := int64(0)
		if asker.ID != actor.ID {
			addedBy = actor.ID
		}
		if err := s.DB.Q.SetRequestOptions(ctx, dbgen.SetRequestOptionsParams{ID: r.ID, OptionsJson: in.json(), AddedBy: addedBy}); err != nil {
			return Created{}, fmt.Errorf("save request options: %w", err)
		}
		r.OptionsJson, r.AddedBy = in.json(), addedBy
	}
	saved() // approving it (which may fetch from TMDB) doesn't hold the others up
	if in.Remember {
		s.remember(ctx, actor, in.Kind, pid, in.Options)
	}
	s.Log.Info("request created", "request_id", r.ID, "user_id", asker.ID, "by", actor.ID, "kind", r.Kind, "tmdb_id", r.TmdbID, "title", r.Title, "source", source)
	// Told after the auto-approve, with how it went: before, the owner was
	// told "Approved automatically and searching now" even when it failed
	// and the request waited for them (item 134, R10-6).
	extra := map[string]any{"by": asker.DisplayName, "auto": false}
	if actor.AutoApprove {
		if _, err := s.decide(ctx, actor, r, true, pid, "", true); err != nil {
			s.Log.Warn("auto-approve failed; request stays pending", "request_id", r.ID, "err", err)
			if _, err := s.DB.Q.SetRequestStatusFrom(ctx, dbgen.SetRequestStatusFromParams{Status: Pending, Reason: "Auto-approve couldn't add it: " + errText(err), Now: s.Clock.Now().UnixMilli(), ID: r.ID, FromStatus: Pending}); err != nil {
				s.Log.Warn("the request stays pending, but why wasn't saved on it", "request_id", r.ID, "err", err)
			}
			extra["autoFailed"] = errText(err)
		} else {
			extra["auto"] = true
		}
		r, _ = s.DB.Q.GetRequest(ctx, r.ID)
	}
	s.publish(EventCreated, r, extra)
	v, err := s.View(ctx, actor, r)
	return Created{Request: v}, err
}

func normSeasons(in []int) []int {
	seen := map[int]bool{}
	var out []int
	for _, n := range in {
		if n > 0 && !seen[n] {
			seen[n] = true
			out = append(out, n)
		}
	}
	sort.Ints(out)
	return out
}

func nonNilInts(x []int) []int {
	if x == nil {
		return []int{}
	}
	return x
}

func sameSeasons(raw string, want []int) bool {
	var have []int
	_ = json.Unmarshal([]byte(raw), &have)
	if len(have) != len(want) {
		return false
	}
	for i := range have {
		if have[i] != want[i] {
			return false
		}
	}
	return true
}

// --- decisions ---

func (s *Service) canDecide(actor users.User) bool {
	return actor.IsAdmin() || actor.Can(users.PermManage)
}

// Approve adds the title (monitored, with profileID or the request's
// profile) and queues a search. note is shown to the requester.
//
// with is "Approve with…" (v0.3.2): choices laid over the request's own.
func (s *Service) Approve(ctx context.Context, actor users.User, id int64, profileID int64, note string, with ...Options) (View, error) {
	if !s.canDecide(actor) {
		return View{}, problem(403, "Not available to your account", "Only the owner and admins can approve requests.", "Ask the owner.")
	}
	r, err := s.get(ctx, id)
	if err != nil {
		return View{}, err
	}
	if r.Status != Pending && r.Status != Failed && r.Status != Declined {
		return View{}, problem(409, "Already decided", "That request was already approved.", "Use Undo to change your mind.")
	}
	// What an owner or admin may choose when approving, an approver who
	// isn't one may not: "Add with…" and a profile outside their own list,
	// as when they ask (item 131, R7-7).
	if !actor.IsAdmin() {
		if len(with) > 0 && with[0].set() {
			return View{}, problem(403, "Not available to your account", "Only the owner and admins can choose the folder or how it is followed.", "Approve without those choices.")
		}
		if profileID != 0 && !actor.AllowsProfile(profileID) {
			return View{}, &library.Problem{Status: 403, Title: "Profile not allowed", Detail: "Your account can't approve with that quality profile.", Fix: "Pick one of your allowed profiles, or leave the request's own.", Field: "profileId"}
		}
	}
	if len(with) > 0 && with[0].set() {
		if err := s.checkFolder(ctx, r.Kind, with[0].RootFolderID); err != nil {
			return View{}, err
		}
		merged := optionsOf(r).Merge(with[0])
		if err := s.DB.Q.SetRequestOptions(ctx, dbgen.SetRequestOptionsParams{ID: r.ID, OptionsJson: merged.json(), AddedBy: r.AddedBy}); err != nil {
			return View{}, fmt.Errorf("save request options: %w", err)
		}
		r.OptionsJson = merged.json()
	}
	r, err = s.decide(ctx, actor, r, true, profileID, note, false)
	if err != nil {
		return View{}, err
	}
	return s.View(ctx, actor, r)
}

// Decline turns a request down; the quota slot returns to the asker.
func (s *Service) Decline(ctx context.Context, actor users.User, id int64, note string) (View, error) {
	if !s.canDecide(actor) {
		return View{}, problem(403, "Not available to your account", "Only the owner and admins can decline requests.", "Ask the owner.")
	}
	r, err := s.get(ctx, id)
	if err != nil {
		return View{}, err
	}
	if r.Status != Pending && r.Status != Failed {
		return View{}, problem(409, "Already decided", "That request was already decided.", "Use Undo first.")
	}
	r, err = s.decide(ctx, actor, r, false, 0, note, false)
	if err != nil {
		return View{}, err
	}
	return s.View(ctx, actor, r)
}

// errDecidedMeanwhile: the request changed between the read a decision was
// made on and its write.
var errDecidedMeanwhile = problem(409, "Already decided", "Someone else decided that request a moment ago.", "Reload Requests to see what they chose.")

func (s *Service) decide(ctx context.Context, actor users.User, r dbgen.Request, approve bool, profileID int64, note string, auto bool) (dbgen.Request, error) {
	now := s.Clock.Now()
	note = strings.TrimSpace(note)
	if len(note) > 500 {
		note = note[:500]
	}
	if !approve {
		params := dbgen.DecideRequestParams{ID: r.ID, Status: Declined, Note: note, DecidedBy: &actor.ID, Now: now.UnixMilli(),
			ProfileID: r.ProfileID, ItemID: r.ItemID, AddedItem: r.AddedItem, FromStatus: r.Status}
		if n, err := s.DB.Q.DecideRequest(ctx, params); err != nil {
			return r, fmt.Errorf("decline: %w", err)
		} else if n == 0 {
			return r, errDecidedMeanwhile
		}
		s.Log.Info("request declined", "request_id", r.ID, "by", actor.ID)
		r, _ = s.DB.Q.GetRequest(ctx, r.ID)
		s.publish(EventDecided, r, map[string]any{"by": actor.DisplayName, "approved": false})
		return r, nil
	}
	pid := profileID
	if pid == 0 && r.ProfileID != nil {
		pid = *r.ProfileID
	}
	if pid == 0 {
		pid = s.defaultProfile(ctx, r.Kind)
	}
	if err := library.ProfileFor(ctx, s.DB.Q, pid, r.Kind); err != nil {
		return r, err
	}
	// Claim the decision before anything is added to the library: if someone
	// else decided this request since it was read, nothing must be added on
	// its behalf (v0.2.3, hardening R3).
	claim := dbgen.DecideRequestParams{ID: r.ID, Status: Approved, Note: note, DecidedBy: &actor.ID, Now: now.UnixMilli(),
		ProfileID: &pid, ItemID: r.ItemID, AddedItem: r.AddedItem, FromStatus: r.Status}
	if n, err := s.DB.Q.DecideRequest(ctx, claim); err != nil {
		return r, fmt.Errorf("approve: %w", err)
	} else if n == 0 {
		return r, errDecidedMeanwhile
	}
	itemID, added, status, err := s.addToLibrary(ctx, r, pid)
	if err != nil {
		// It couldn't be added: the request goes back to how it was read.
		if _, rerr := s.DB.Q.RevertRequestDecision(context.WithoutCancel(ctx), dbgen.RevertRequestDecisionParams{ID: r.ID, Status: r.Status, Note: r.Note,
			Reason: r.Reason, DecidedBy: r.DecidedBy, DecidedAt: r.DecidedAt, Now: now.UnixMilli()}); rerr != nil {
			s.Log.Warn("put a failed approval back", "request_id", r.ID, "err", rerr)
		}
		return r, err
	}
	params := dbgen.DecideRequestParams{ID: r.ID, Status: status, Note: note, DecidedBy: &actor.ID, Now: now.UnixMilli(),
		ProfileID: &pid, ItemID: &itemID, AddedItem: b2i(added), FromStatus: Approved}
	if n, err := s.DB.Q.DecideRequest(ctx, params); err != nil {
		return r, fmt.Errorf("approve: %w", err)
	} else if n == 0 {
		// The reconciler may have moved a request for a title already in the
		// library on from approved while it was being added: that agrees
		// with the approval. Anything else is another decision.
		if cur, gerr := s.DB.Q.GetRequest(ctx, r.ID); gerr != nil || (cur.Status != Searching && cur.Status != Available) {
			return r, errDecidedMeanwhile
		}
	}
	s.Log.Info("request approved", "request_id", r.ID, "by", actor.ID, "auto", auto, "item_id", itemID, "status", status)
	r, _ = s.DB.Q.GetRequest(ctx, r.ID)
	s.publish(EventDecided, r, map[string]any{"by": actor.DisplayName, "approved": true, "auto": auto})
	return r, nil
}

func b2i(b bool) int64 {
	if b {
		return 1
	}
	return 0
}

// addToLibrary adds or re-monitors the title and queues its search. It
// returns the item id, whether this approval added it, and the request's
// new state (searching, or approved while it waits for its release).
func (s *Service) addToLibrary(ctx context.Context, r dbgen.Request, profileID int64) (int64, bool, string, error) {
	now := s.Clock.Now().UnixMilli()
	// "Add with…" (item 56): the folder, whether it is followed and whether
	// to look for it at once. Without choices: followed, searched for now.
	opt := optionsOf(r)
	follow, search := on(opt.Monitored), on(opt.SearchNow)
	switch r.Kind {
	case "film":
		var film dbgen.Film
		added := false
		if f, err := s.DB.Q.GetFilmByTMDB(ctx, r.TmdbID); err == nil {
			film = f
			if (follow && f.Monitored == 0) || f.ProfileID != profileID {
				tags, _ := s.Films.Tags(ctx, f.ID)
				if film, err = s.Films.Update(ctx, f.ID, library.UpdateFilm{Monitored: follow || f.Monitored != 0, ProfileID: profileID,
					MinimumAvailability: f.MinimumAvailability, WantedEdition: f.WantedEdition, Tags: tags}); err != nil {
					return 0, false, "", err
				}
			}
		} else {
			f, err := s.Films.Add(ctx, library.AddFilm{TMDbID: int(r.TmdbID), ProfileID: profileID, Monitored: follow, RootFolderID: opt.RootFolderID})
			if err != nil {
				return 0, false, "", err
			}
			film, added = f, true
		}
		if film.FileID != nil {
			return film.ID, added, Available, nil
		}
		if film.AvailableAt > now || !follow {
			// Not out yet (it is searched for when it is), or not followed.
			return film.ID, added, Approved, nil
		}
		if search {
			s.queue(ctx, "film_search", map[string]any{"filmId": film.ID})
		}
		// Without a search now, the next RSS sync or missing search finds it.
		return film.ID, added, Searching, nil
	case "series":
		var seasons []int
		_ = json.Unmarshal([]byte(r.SeasonsJson), &seasons)
		sr, err := s.DB.Q.GetSeriesByTMDB(ctx, r.TmdbID)
		added := false
		if err != nil {
			monitor := "all"
			if len(seasons) > 0 {
				monitor = "none"
			}
			// Future seasons: followed unless the dialog switched them off.
			// With seasons picked and no choice made, as before: only those.
			monitorNew := ""
			if opt.FutureSeasons != nil {
				monitorNew = "none"
				if *opt.FutureSeasons {
					monitorNew = "all"
				}
			}
			if opt.FutureOnly != nil && *opt.FutureOnly && len(seasons) == 0 {
				// Only what hasn't aired yet.
				monitor, monitorNew = "future", "all"
			}
			if !follow {
				monitor = "none"
			}
			if sr, err = s.Series.Add(ctx, library.AddSeries{TMDbID: int(r.TmdbID), ProfileID: profileID, Monitored: follow, Monitor: monitor,
				MonitorNew: monitorNew, RootFolderID: opt.RootFolderID}); err != nil {
				return 0, false, "", err
			}
			added = true
		} else if sr.Monitored == 0 && follow {
			if _, err := s.DB.SQL.ExecContext(ctx, "UPDATE series SET monitored = 1 WHERE id = ?", sr.ID); err != nil {
				return 0, false, "", fmt.Errorf("monitor series: %w", err)
			}
		}
		if follow {
			for _, n := range seasons {
				if err := s.Series.SetSeasonMonitored(ctx, sr.ID, int64(n), true); err != nil {
					return 0, false, "", err
				}
			}
		}
		if !follow {
			return sr.ID, added, Approved, nil
		}
		if search {
			s.queue(ctx, "series_search", map[string]any{"seriesId": sr.ID})
		}
		return sr.ID, added, Searching, nil
	}
	return 0, false, "", problem(422, "Films and series only", "Music requests arrive with the music library.", "")
}

func (s *Service) queue(ctx context.Context, kind string, args map[string]any) {
	if s.Jobs == nil {
		return
	}
	if _, _, err := s.Jobs.Enqueue(ctx, kind, args, jobs.EnqueueOptions{Trigger: jobs.TriggerSystem, Priority: 10}); err != nil {
		s.Log.Warn("queue search for request", "kind", kind, "err", err)
	}
}

// Withdraw cancels the actor's own pending request, or removes their
// "Me too" vote.
func (s *Service) Withdraw(ctx context.Context, actor users.User, id int64) error {
	r, err := s.get(ctx, id)
	if err != nil {
		return err
	}
	if r.UserID != actor.ID {
		n, err := s.DB.Q.RemoveVote(ctx, dbgen.RemoveVoteParams{RequestID: id, UserID: actor.ID})
		if err != nil {
			return err
		}
		if n == 0 {
			return problem(404, "Not yours", "You haven't asked for that.", "")
		}
		s.publish(EventChanged, r, nil)
		return nil
	}
	if r.Status != Pending {
		return problem(409, "Already decided", "That request was already decided, so it can't be withdrawn.", "Ask the owner.")
	}
	if err := s.DB.Q.DeleteRequest(ctx, id); err != nil {
		return fmt.Errorf("withdraw: %w", err)
	}
	s.Log.Info("request withdrawn", "request_id", id, "user_id", actor.ID)
	s.publish(EventChanged, r, nil)
	return nil
}

func (s *Service) get(ctx context.Context, id int64) (dbgen.Request, error) {
	r, err := s.DB.Q.GetRequest(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return r, library.ErrNotFound
	}
	return r, err
}

// --- events ---

// Event is the payload of request events (and what the notifier reads).
type Event struct {
	RequestID int64          `json:"requestId"`
	Kind      string         `json:"kind"`
	ItemID    int64          `json:"itemId"`
	Title     string         `json:"title"`
	Year      int64          `json:"year"`
	Status    string         `json:"status"`
	Note      string         `json:"note"`
	UserID    int64          `json:"userId"`
	Watchers  []int64        `json:"watchers"` // requester and "Me too" voters
	Extra     map[string]any `json:"extra,omitempty"`
}

func (s *Service) publish(typ string, r dbgen.Request, extra map[string]any) {
	if s.Bus == nil {
		return
	}
	ev := Event{RequestID: r.ID, Kind: r.Kind, Title: r.Title, Year: r.Year, Status: r.Status, Note: r.Note, UserID: r.UserID,
		Watchers: []int64{r.UserID}, Extra: extra}
	if r.ItemID != nil {
		ev.ItemID = *r.ItemID
	}
	if votes, err := s.DB.Q.ListVotes(context.Background(), r.ID); err == nil {
		for _, v := range votes {
			ev.Watchers = append(ev.Watchers, v.UserID)
		}
	}
	s.Bus.Publish(typ, events.Everyone, ev)
}

// Run keeps requests in step with the library: grabbed → searching,
// imported → available (and the watchers are told), removed → failed.
func (s *Service) Run(ctx context.Context) {
	// Queued: a dropped import.done leaves a request at "searching" until the
	// next scheduled sync (v0.2.3, hardening E2).
	sub := s.Bus.SubscribeQueued(func(e events.Event) bool {
		switch e.Type {
		case "import.done", "release.grabbed", "item.deleted":
			return true
		}
		return false
	})
	defer sub.Close()
	for {
		select {
		case <-ctx.Done():
			return
		case e, ok := <-sub.C:
			if !ok {
				return
			}
			kind, id := itemOf(e)
			if kind == "" {
				continue
			}
			if e.Type == "item.deleted" {
				s.itemRemoved(ctx, kind, id)
				continue
			}
			s.ReconcileItem(ctx, kind, id)
		}
	}
}

func itemOf(e events.Event) (string, int64) {
	switch d := e.Data.(type) {
	case map[string]any:
		k, _ := d["itemKind"].(string)
		var id int64
		switch v := d["itemId"].(type) {
		case int64:
			id = v
		case int:
			id = int64(v)
		case float64:
			id = int64(v)
		}
		return k, id
	case library.ItemEvent:
		return d.Kind, d.ID
	default:
		// Typed events (downloads.GrabbedEvent and friends) round-trip
		// through JSON.
		b, err := json.Marshal(d)
		if err != nil {
			return "", 0
		}
		var x struct {
			ItemKind string `json:"itemKind"`
			ItemID   int64  `json:"itemId"`
		}
		_ = json.Unmarshal(b, &x)
		return x.ItemKind, x.ItemID
	}
}

func (s *Service) itemRemoved(ctx context.Context, kind string, id int64) {
	rs, err := s.DB.Q.ListOpenRequestsForItem(ctx, dbgen.ListOpenRequestsForItemParams{Kind: kind, ItemID: &id})
	if err != nil {
		return
	}
	for _, r := range rs {
		n, err := s.DB.Q.SetRequestStatusFrom(ctx, dbgen.SetRequestStatusFromParams{Status: Failed, Reason: "It was removed from the library.", Now: s.Clock.Now().UnixMilli(), ID: r.ID, FromStatus: r.Status})
		if err != nil || n == 0 {
			continue // decided, undone or made available since the list was read
		}
		r.Status = Failed
		s.publish(EventChanged, r, nil)
	}
}

// ReconcileItem updates every open request for a library item.
func (s *Service) ReconcileItem(ctx context.Context, kind string, id int64) {
	rs, err := s.DB.Q.ListOpenRequestsForItem(ctx, dbgen.ListOpenRequestsForItemParams{Kind: kind, ItemID: &id})
	if err != nil {
		s.Log.Warn("requests for item", "kind", kind, "item_id", id, "err", err)
		return
	}
	for _, r := range rs {
		s.reconcile(ctx, r)
	}
}

// ReconcileAll updates every approved or searching request (scheduled).
func (s *Service) ReconcileAll(ctx context.Context) int {
	rs, err := s.DB.Q.ListActiveRequests(ctx)
	if err != nil {
		return 0
	}
	n := 0
	for _, r := range rs {
		if s.reconcile(ctx, r) {
			n++
		}
	}
	return n
}

// reconcile moves r on when the library says so; true if it changed.
func (s *Service) reconcile(ctx context.Context, r dbgen.Request) bool {
	if r.ItemID == nil {
		return false
	}
	now := s.Clock.Now()
	avail, found, released := s.itemState(ctx, r)
	switch {
	case avail:
		// Only the caller whose write lands announces it: the bus subscriber
		// and the scheduled sync both get here after an import (v0.2.3,
		// hardening R1).
		if n, err := s.DB.Q.MarkRequestAvailable(ctx, dbgen.MarkRequestAvailableParams{Now: now.UnixMilli(), ID: r.ID}); err != nil || n == 0 {
			return false
		}
		s.Log.Info("request available", "request_id", r.ID, "title", r.Title)
		r, _ = s.DB.Q.GetRequest(ctx, r.ID)
		s.publish(EventAvailable, r, nil)
		return true
	case r.Status == Approved && (found || released) && on(optionsOf(r).Monitored) && s.itemFollowed(ctx, r):
		// (A title added with "follow it" off stays approved: nothing looks
		// for it until someone follows it or searches by hand. So does one
		// the owner stopped following: an approved request carried from
		// Seerr re-searched a film unmonitored in Radarr, item 133 R9-3.)
		// From approved only: this row was read a while ago, and the request
		// may be available, undone or declined by now (v0.2.3, hardening R2).
		if n, err := s.DB.Q.SetRequestStatusFrom(ctx, dbgen.SetRequestStatusFromParams{Status: Searching, Now: now.UnixMilli(), ID: r.ID, FromStatus: Approved}); err != nil || n == 0 {
			return false
		}
		if r.Kind == "film" && released {
			s.queue(ctx, "film_search", map[string]any{"filmId": *r.ItemID})
		}
		r.Status = Searching
		s.publish(EventChanged, r, nil)
		return true
	}
	return false
}

// itemFollowed reports whether the request's title is followed (monitored)
// in the library now.
func (s *Service) itemFollowed(ctx context.Context, r dbgen.Request) bool {
	switch r.Kind {
	case "film":
		f, err := s.DB.Q.GetFilm(ctx, *r.ItemID)
		return err == nil && f.Monitored != 0
	case "series":
		sr, err := s.DB.Q.GetSeries(ctx, *r.ItemID)
		return err == nil && sr.Monitored != 0
	}
	return true
}

// itemState reads the library: on disk, a download found, released yet.
func (s *Service) itemState(ctx context.Context, r dbgen.Request) (avail, found, released bool) {
	now := s.Clock.Now().UnixMilli()
	switch r.Kind {
	case "film":
		f, err := s.DB.Q.GetFilm(ctx, *r.ItemID)
		if err != nil {
			return false, false, false
		}
		if f.FileID != nil {
			return true, true, true
		}
		_, derr := s.DB.Q.ActiveDownloadForItem(ctx, dbgen.ActiveDownloadForItemParams{ItemKind: "film", ItemID: f.ID})
		return false, derr == nil, f.AvailableAt <= now
	case "series":
		eps, err := s.DB.Q.ListEpisodes(ctx, *r.ItemID)
		if err != nil {
			return false, false, false
		}
		var seasons []int
		_ = json.Unmarshal([]byte(r.SeasonsJson), &seasons)
		want := map[int64]bool{}
		for _, n := range seasons {
			want[int64(n)] = true
		}
		aired, have := 0, 0
		for _, e := range eps {
			if e.SeasonNumber == 0 || (len(want) > 0 && !want[e.SeasonNumber]) || (len(want) == 0 && e.Monitored == 0) {
				continue
			}
			if e.AirDateUtc > 0 && e.AirDateUtc <= now {
				aired++
				if e.FileID != nil {
					have++
				}
			}
		}
		_, derr := s.DB.Q.ActiveDownloadForItem(ctx, dbgen.ActiveDownloadForItemParams{ItemKind: "series", ItemID: *r.ItemID})
		return aired > 0 && have == aired, derr == nil || have > 0, aired > 0
	}
	return false, false, false
}

// firstFitting is the first of ids that fits a title of kind (a music
// profile only for music), or 0 (item 131, R7-10).
func (s *Service) firstFitting(ctx context.Context, ids []int64, kind string) int64 {
	for _, id := range ids {
		if library.ProfileFor(ctx, s.DB.Q, id, kind) == nil {
			return id
		}
	}
	return 0
}

// defaultProfile is the profile a request gets when neither it nor the
// asker's account names one: the film or series default (v0.2.1).
func (s *Service) defaultProfile(ctx context.Context, kind string) int64 {
	if s.Films != nil && s.Films.Profiles != nil {
		if id, err := s.Films.Profiles.DefaultFor(ctx, kind); err == nil {
			return id
		}
	}
	if ps, err := s.DB.Q.ListQualityProfiles(ctx); err == nil {
		for _, p := range ps {
			if p.Kind != "music" {
				return p.ID
			}
		}
	}
	return 0
}
