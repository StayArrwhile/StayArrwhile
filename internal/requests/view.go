package requests

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/users"
)

// Person is a name for display.
type Person struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

// View is a request as a viewer sees it.
type View struct {
	ID            int64    `json:"id"`
	Kind          string   `json:"kind"`
	TMDbID        int64    `json:"tmdbId"`
	Title         string   `json:"title"`
	Year          int64    `json:"year"`
	PosterPath    string   `json:"posterPath"`
	Certification string   `json:"certification"`
	Seasons       []int    `json:"seasons"`
	ItemID        *int64   `json:"itemId"`
	Status        string   `json:"status"`
	Source        string   `json:"source"`
	Note          string   `json:"note"`
	Reason        string   `json:"reason"`
	CreatedAt     int64    `json:"createdAt"`
	DecidedAt     int64    `json:"decidedAt"`
	AvailableAt   int64    `json:"availableAt"`
	User          Person   `json:"user"`
	DecidedBy     *Person  `json:"decidedBy"`
	Votes         []Person `json:"votes"`
	ProfileID     *int64   `json:"profileId"`
	ProfileName   string   `json:"profileName"`
	// Mine: the viewer asked (or voted).
	Mine  bool `json:"mine"`
	Voted bool `json:"voted"`
	// Step is how far along it is for the phone: 1 asked, 2 approved,
	// 3 found, 4 ready.
	Step int `json:"step"`
	// Waiting: approved but not released yet (shown "… waiting").
	Waiting bool `json:"waiting"`
	// Next is "what happens next", in plain words for the viewer.
	Next string `json:"next"`
	// AddedBy is who asked on this person's behalf ("" = they asked).
	AddedBy string `json:"addedBy"`
}

func (s *Service) names(ctx context.Context) map[int64]string {
	us, _ := s.DB.Q.ListUsers(ctx)
	out := make(map[int64]string, len(us))
	for _, u := range us {
		out[u.ID] = u.DisplayName
	}
	return out
}

// View builds one request's view for viewer.
func (s *Service) View(ctx context.Context, viewer users.User, r dbgen.Request) (View, error) {
	vs, err := s.views(ctx, viewer, []dbgen.Request{r})
	if err != nil || len(vs) == 0 {
		return View{}, err
	}
	return vs[0], nil
}

func (s *Service) views(ctx context.Context, viewer users.User, rs []dbgen.Request) ([]View, error) {
	names := s.names(ctx)
	votes := map[int64][]Person{}
	if all, err := s.DB.Q.ListAllVotes(ctx); err == nil {
		for _, v := range all {
			votes[v.RequestID] = append(votes[v.RequestID], Person{ID: v.UserID, Name: v.DisplayName})
		}
	}
	profiles := map[int64]string{}
	if ps, err := s.DB.Q.ListQualityProfiles(ctx); err == nil {
		for _, p := range ps {
			profiles[p.ID] = p.Name
		}
	}
	owner := "the owner"
	if o, err := s.DB.Q.GetOwner(ctx); err == nil {
		owner = o.DisplayName
	}
	out := make([]View, 0, len(rs))
	for _, r := range rs {
		v := View{ID: r.ID, Kind: r.Kind, TMDbID: r.TmdbID, Title: r.Title, Year: r.Year, PosterPath: r.PosterPath,
			Certification: r.Certification, ItemID: r.ItemID, Status: r.Status, Source: r.Source, Note: r.Note, Reason: r.Reason,
			CreatedAt: r.CreatedAt, DecidedAt: r.DecidedAt, AvailableAt: r.AvailableAt, ProfileID: r.ProfileID,
			User: Person{ID: r.UserID, Name: names[r.UserID]}, Votes: votes[r.ID], Seasons: []int{}}
		_ = json.Unmarshal([]byte(r.SeasonsJson), &v.Seasons)
		if v.Votes == nil {
			v.Votes = []Person{}
		}
		if r.DecidedBy != nil {
			v.DecidedBy = &Person{ID: *r.DecidedBy, Name: names[*r.DecidedBy]}
		}
		if r.ProfileID != nil {
			v.ProfileName = profiles[*r.ProfileID]
		}
		if r.AddedBy != 0 {
			v.AddedBy = names[r.AddedBy]
		}
		v.Mine = r.UserID == viewer.ID
		for _, p := range v.Votes {
			if p.ID == viewer.ID {
				v.Voted = true
			}
		}
		s.describe(ctx, viewer, &v, owner)
		if v.Status == Approved && !on(optionsOf(r).Monitored) {
			v.Next = "In the library, not followed: nothing looks for it until someone follows it or searches by hand."
		}
		out = append(out, v)
	}
	return out, nil
}

func (s *Service) day(ms int64) string {
	return time.UnixMilli(ms).In(s.zone()).Format("Mon 2 Jan")
}

func (s *Service) dateDay(d string) string {
	t, err := time.ParseInLocation("2006-01-02", d, s.zone())
	if err != nil {
		return d
	}
	return t.Format("Mon 2 Jan")
}

// describe fills Step, Waiting and Next.
func (s *Service) describe(ctx context.Context, viewer users.User, v *View, owner string) {
	admin := viewer.IsAdmin() || viewer.Can(users.PermManage)
	who := v.User.Name
	if v.Mine {
		who = "you"
	}
	decider := owner
	if v.DecidedBy != nil && v.DecidedBy.Name != "" {
		decider = v.DecidedBy.Name
		if v.DecidedBy.ID == viewer.ID {
			decider = "you"
		}
	}
	v.Step = 1
	switch v.Status {
	case Pending:
		if admin {
			v.Next = "Needs your decision. Nothing is searched until then."
		} else {
			v.Next = fmt.Sprintf("Waiting for %s to approve it.", owner)
		}
		if v.Reason != "" {
			v.Next += " " + v.Reason
		}
	case Declined:
		v.Next = fmt.Sprintf("Declined by %s.", decider)
		if v.Note != "" {
			v.Next += " “" + v.Note + "”"
		}
		if admin {
			v.Next += " " + upperFirst(who) + " got the quota slot back."
		}
	case Failed:
		v.Step = 2
		v.Next = "Something went wrong: " + or(v.Reason, "it couldn't be added.")
	case Available:
		v.Step = 4
		v.Next = "On disk since " + s.day(or64(v.AvailableAt, v.DecidedAt)) + "."
		if !v.Mine && admin {
			v.Next += " " + v.User.Name + " was notified."
		} else {
			v.Next += " Ready to watch."
		}
	case Approved, Searching:
		v.Step = 2
		v.Next = s.progress(ctx, v, decider)
	}
}

func upperFirst(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

func or64(a, b int64) int64 {
	if a != 0 {
		return a
	}
	return b
}

// foundWords says where a request's download stands, in the harbour's words
// (v0.3.3), as its flight card does: waiting, at sea, unloading or delayed.
// It names no indexer or release: a member reads it too.
func foundWords(dl dbgen.Download) string {
	pct := int(dl.Progress * 100)
	switch dl.Status {
	case "queued":
		return "Found. Waiting for a download slot."
	case "paused":
		return fmt.Sprintf("Found. At sea, paused at %d%%.", pct)
	case "completed", "importing":
		return "Found and downloaded. Unloading: the files are being moved."
	case "blocked":
		return "Found and downloaded. Delayed: the import needs a look."
	}
	return fmt.Sprintf("Found. At sea, %d%% done.", pct)
}

// progress words an approved request: waiting for release, searching, or
// found and on its way.
func (s *Service) progress(ctx context.Context, v *View, decider string) string {
	approved := fmt.Sprintf("Approved by %s %s.", decider, s.day(v.DecidedAt))
	if v.ItemID == nil {
		return approved
	}
	now := s.Clock.Now().UnixMilli()
	switch v.Kind {
	case "film":
		f, err := s.DB.Q.GetFilm(ctx, *v.ItemID)
		if err != nil {
			return approved
		}
		if dl, err := s.DB.Q.ActiveDownloadForItem(ctx, dbgen.ActiveDownloadForItemParams{ItemKind: "film", ItemID: f.ID}); err == nil {
			v.Step = 3
			return foundWords(dl)
		}
		if f.AvailableAt > now {
			v.Waiting = true
			switch {
			case f.DigitalRelease != "" && f.MinimumAvailability == "released":
				return "Digital release " + s.dateDay(f.DigitalRelease) + ". The first search runs that day."
			case f.PhysicalRelease != "":
				return "Blu-ray release " + s.dateDay(f.PhysicalRelease) + ". The first search runs that day."
			}
			return "Not released yet. The first search runs on release day."
		}
		if f.LastSearchAt > 0 {
			return "Searched " + s.day(f.LastSearchAt) + "; nothing good enough yet. Searched again every few hours."
		}
		return "Searching your indexers now."
	case "series":
		if dl, err := s.DB.Q.ActiveDownloadForItem(ctx, dbgen.ActiveDownloadForItemParams{ItemKind: "series", ItemID: *v.ItemID}); err == nil {
			v.Step = 3
			return foundWords(dl)
		}
		eps, _ := s.DB.Q.ListEpisodes(ctx, *v.ItemID)
		aired, have := 0, 0
		for _, e := range eps {
			if e.Monitored != 0 && e.SeasonNumber > 0 && e.AirDateUtc > 0 && e.AirDateUtc <= now {
				aired++
				if e.FileID != nil {
					have++
				}
			}
		}
		if have > 0 {
			v.Step = 3
			return fmt.Sprintf("%d of %d aired episodes on disk. The rest are searched for.", have, aired)
		}
		if aired == 0 {
			v.Waiting = true
			return "Nothing has aired yet. Episodes are grabbed as they air."
		}
		return "Searching your indexers now."
	}
	return approved
}

// Filter for List.
type Filter struct {
	UserID int64  // 0 = everyone the viewer may see
	Group  string // "" all | open | available | pending
	Limit  int
}

// List returns requests the viewer may see, newest first. Members without
// "see what others have asked for" see only their own and their votes.
func (s *Service) List(ctx context.Context, viewer users.User, f Filter) ([]View, error) {
	var rows []dbgen.Request
	var err error
	seeAll := viewer.IsAdmin() || viewer.Can(users.PermSeeOthers) || viewer.Can(users.PermManage)
	switch {
	case f.UserID != 0:
		if f.UserID != viewer.ID && !seeAll {
			return []View{}, nil
		}
		rows, err = s.DB.Q.ListRequestsByUser(ctx, f.UserID)
		if err == nil && f.UserID == viewer.ID {
			// Your own list includes the ones you said "Me too" to.
			voted, _ := s.DB.Q.ListRequestsVotedBy(ctx, viewer.ID)
			rows = append(rows, voted...)
		}
	case !seeAll:
		rows, err = s.DB.Q.ListRequestsByUser(ctx, viewer.ID)
		if err == nil {
			voted, _ := s.DB.Q.ListRequestsVotedBy(ctx, viewer.ID)
			rows = append(rows, voted...)
		}
	default:
		lim := f.Limit
		if lim <= 0 {
			lim = 500
		}
		rows, err = s.DB.Q.ListRequests(ctx, int64(lim))
	}
	if err != nil {
		return nil, fmt.Errorf("list requests: %w", err)
	}
	country := s.Users.Country(ctx)
	var keep []dbgen.Request
	for _, r := range rows {
		if viewer.Role == users.RoleKids && !users.CertAllowed(country, viewer.MaxCertification, r.Certification) {
			continue
		}
		switch f.Group {
		case "open":
			if r.Status != Pending && r.Status != Approved && r.Status != Searching && r.Status != Failed {
				continue
			}
		case "available":
			if r.Status != Available {
				continue
			}
		case "pending":
			if r.Status != Pending {
				continue
			}
		}
		keep = append(keep, r)
	}
	sort.SliceStable(keep, func(i, j int) bool { return keep[i].CreatedAt > keep[j].CreatedAt })
	return s.views(ctx, viewer, keep)
}

// Counts are the Requests gauges.
type Counts struct {
	Pending    int `json:"pending"`
	InProgress int `json:"inProgress"`
	Available  int `json:"available"`
	Declined   int `json:"declined"`
	Failed     int `json:"failed"`
	Total      int `json:"total"`
}

// CountAll counts requests by state.
func (s *Service) CountAll(ctx context.Context) (Counts, error) {
	rows, err := s.DB.Q.CountRequestsByStatus(ctx)
	if err != nil {
		return Counts{}, err
	}
	var c Counts
	for _, r := range rows {
		n := int(r.N)
		c.Total += n
		switch r.Status {
		case Pending:
			c.Pending += n
		case Approved, Searching:
			c.InProgress += n
		case Available:
			c.Available += n
		case Declined:
			c.Declined += n
		case Failed:
			c.Failed += n
		}
	}
	return c, nil
}

// Get returns one request if the viewer may see it.
func (s *Service) Get(ctx context.Context, viewer users.User, id int64) (View, error) {
	r, err := s.get(ctx, id)
	if err != nil {
		return View{}, err
	}
	seeAll := viewer.IsAdmin() || viewer.Can(users.PermSeeOthers) || viewer.Can(users.PermManage)
	v, err := s.View(ctx, viewer, r)
	if err != nil {
		return View{}, err
	}
	if !seeAll && !v.Mine && !v.Voted {
		return View{}, problem(404, "Not found", "That request doesn't exist (any more).", "")
	}
	return v, nil
}
