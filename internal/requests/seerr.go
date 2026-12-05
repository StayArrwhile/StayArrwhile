package requests

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/db"
	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/users"
)

// The phase 3 import carried Seerr's users, quotas and requests (outcome
// "carried" in migrate_items). ConsumeSeerr brings them in: users become
// household accounts (signing in with Plex or Jellyfin as they did in
// Seerr), their quotas carry over, and every request keeps its state.
// It is idempotent: consumed rows are skipped next time.

// SeerrResult counts what came over.
type SeerrResult struct {
	Users    int `json:"users"`
	Owner    bool
	Requests int `json:"requests"`
	Skipped  int `json:"skipped"`
	// Waiting counts users and requests that couldn't be saved because the
	// database was busy; they stay carried for the next sync.
	Waiting int `json:"waiting"`
}

// ErrSeerrWaiting means some carried Seerr users or requests couldn't be
// saved this run (the database was busy) and come in with the next sync.
var ErrSeerrWaiting = errors.New("some Seerr users or requests couldn't be saved yet because the database was busy; the next sync brings them in")

// busy reports a SQLite "database is locked" error: another job held the
// write lock past the busy timeout. Trying again later works.
func busy(err error) bool { return db.IsBusy(err) }

type carriedUser struct {
	User   json.RawMessage `json:"user"`
	Quota  json.RawMessage `json:"quota"`
	MapTo  string          `json:"mapTo"`
	Role   string          `json:"role"`
	SignIn string          `json:"signIn"`
}

type seerrUserRaw struct {
	ID               int     `json:"id"`
	Email            string  `json:"email"`
	Username         *string `json:"username"`
	PlexUsername     string  `json:"plexUsername"`
	JellyfinUsername string  `json:"jellyfinUsername"`
	DisplayName      string  `json:"displayName"`
	PlexID           int64   `json:"plexId"`
	JellyfinUserID   string  `json:"jellyfinUserId"`
	MovieQuotaLimit  *int    `json:"movieQuotaLimit"`
	MovieQuotaDays   *int    `json:"movieQuotaDays"`
	TVQuotaLimit     *int    `json:"tvQuotaLimit"`
	TVQuotaDays      *int    `json:"tvQuotaDays"`
}

func (u seerrUserRaw) name() string {
	for _, s := range []string{u.DisplayName, deref(u.Username), u.JellyfinUsername, u.PlexUsername} {
		if strings.TrimSpace(s) != "" {
			return strings.TrimSpace(s)
		}
	}
	if i := strings.IndexByte(u.Email, '@'); i > 0 {
		return u.Email[:i]
	}
	return "User " + strconv.Itoa(u.ID)
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

type seerrQuota struct {
	Movie struct {
		Days  *int `json:"days"`
		Limit *int `json:"limit"`
	} `json:"movie"`
	TV struct {
		Days  *int `json:"days"`
		Limit *int `json:"limit"`
	} `json:"tv"`
}

type seerrRequestRaw struct {
	ID        int    `json:"id"`
	Status    int    `json:"status"`
	Type      string `json:"type"`
	CreatedAt string `json:"createdAt"`
	UpdatedAt string `json:"updatedAt"`
	Media     struct {
		TmdbID int `json:"tmdbId"`
		Status int `json:"status"`
	} `json:"media"`
	RequestedBy *struct {
		ID int `json:"id"`
	} `json:"requestedBy"`
	ModifiedBy *struct {
		ID int `json:"id"`
	} `json:"modifiedBy"`
	Seasons []struct {
		SeasonNumber int `json:"seasonNumber"`
	} `json:"seasons"`
}

// PendingSeerr counts carried Seerr rows not yet brought in.
func (s *Service) PendingSeerr(ctx context.Context) int {
	n := 0
	for _, k := range []string{"user", "request"} {
		items, err := s.DB.Q.ListCarriedItems(ctx, k)
		if err == nil {
			n += len(items)
		}
	}
	return n
}

// ConsumeSeerr brings carried Seerr users and requests in.
func (s *Service) ConsumeSeerr(ctx context.Context) (SeerrResult, error) {
	var res SeerrResult
	owner, err := s.DB.Q.GetOwner(ctx)
	if err != nil {
		return res, fmt.Errorf("owner: %w", err)
	}
	// mark records a carried item as brought in (or skipped). A mark the
	// database turns down leaves the item for the next sync, and the log
	// says so (item 168: the error was dropped, so the item stayed carried
	// for good, with no retry, while its user or request was already in).
	mark := func(it dbgen.MigrateItem, target *int64, reason string) {
		if err := s.consume(ctx, it, target, reason); err != nil {
			s.markFailed(it, err)
			res.Waiting++
		}
	}
	items, err := s.DB.Q.ListCarriedItems(ctx, "user")
	if err != nil {
		return res, err
	}
	for _, it := range items {
		var c carriedUser
		var u seerrUserRaw
		if err := json.Unmarshal([]byte(it.PayloadJson), &c); err != nil || json.Unmarshal(c.User, &u) != nil {
			mark(it, nil, "skipped: unreadable")
			res.Skipped++
			continue
		}
		if c.MapTo == "owner" {
			res.Owner = true
			mark(it, &owner.ID, "mapped to the owner")
			continue
		}
		// The user and its mark commit together: a mark turned down takes
		// the user back out, so the next sync brings them in once (item 168).
		var row dbgen.User
		err := s.DB.Tx(ctx, func(q *dbgen.Queries) error {
			var err error
			if row, err = s.bringUser(ctx, q, c, u); err != nil {
				return err
			}
			if err := s.consumeWith(ctx, q, it, &row.ID, "brought in as "+row.Role); err != nil {
				return &markError{err}
			}
			return nil
		})
		var me *markError
		switch {
		case errors.As(err, &me):
			s.markFailed(it, me.err)
			res.Waiting++
		case busy(err):
			s.Log.Warn("carried Seerr user waits for the next sync: the database was busy", "seerr_id", u.ID, "err", err)
			res.Waiting++
		case err != nil:
			s.Log.Warn("carried Seerr user", "seerr_id", u.ID, "err", err)
			mark(it, nil, "skipped: "+err.Error())
			res.Skipped++
		default:
			res.Users++
		}
	}
	// A user still to come in would leave their requests mapped to the
	// owner: requests wait for the next sync too.
	if res.Waiting > 0 {
		return res, ErrSeerrWaiting
	}
	// Seerr user id → StayArrwhile user id.
	ids := map[string]int64{}
	if rows, err := s.DB.Q.ListConsumedSeerrUsers(ctx); err == nil {
		for _, r := range rows {
			if r.TargetID != nil {
				ids[r.SourceID] = *r.TargetID
			}
		}
	}
	reqs, err := s.DB.Q.ListCarriedItems(ctx, "request")
	if err != nil {
		return res, err
	}
	for _, it := range reqs {
		var r seerrRequestRaw
		if err := json.Unmarshal([]byte(it.PayloadJson), &r); err != nil || r.Media.TmdbID == 0 {
			mark(it, nil, "skipped: no TMDB id")
			res.Skipped++
			continue
		}
		if _, err := s.DB.Q.GetRequestBySeerr(ctx, int64(r.ID)); busy(err) {
			res.Waiting++
			continue
		} else if err == nil {
			// In already: a mark turned down by an earlier sync (item 168).
			mark(it, nil, "already brought in")
			continue
		}
		uid := owner.ID
		if r.RequestedBy != nil {
			if v, ok := ids[strconv.Itoa(r.RequestedBy.ID)]; ok {
				uid = v
			}
		}
		row, err := s.bringRequest(ctx, uid, r)
		if busy(err) {
			// Field notes item 26: this used to mark the request skipped for
			// good, so it never came in (the flaky import test).
			s.Log.Warn("carried Seerr request waits for the next sync: the database was busy", "seerr_id", r.ID, "err", err)
			res.Waiting++
			continue
		}
		if err != nil {
			s.Log.Warn("carried Seerr request", "seerr_id", r.ID, "err", err)
			mark(it, nil, "skipped: "+err.Error())
			res.Skipped++
			continue
		}
		mark(it, &row.ID, "brought in as "+row.Status)
		res.Requests++
	}
	if res.Users+res.Requests > 0 {
		s.Log.Info("Seerr users and requests brought in", "users", res.Users, "requests", res.Requests, "skipped", res.Skipped, "waiting", res.Waiting)
	}
	if res.Waiting > 0 {
		return res, ErrSeerrWaiting
	}
	return res, nil
}

// markError is a mark turned down inside a user's transaction.
type markError struct{ err error }

func (e *markError) Error() string { return e.err.Error() }
func (e *markError) Unwrap() error { return e.err }

// markFailed says in the log that a carried item couldn't be marked as
// brought in, and that the next sync tries again (item 168).
func (s *Service) markFailed(it dbgen.MigrateItem, err error) {
	s.Log.Warn("a carried Seerr "+it.Kind+" couldn't be marked as brought in; the next sync tries again",
		"source_id", it.SourceID, "err", err)
}

func (s *Service) consume(ctx context.Context, it dbgen.MigrateItem, target *int64, reason string) error {
	return s.consumeWith(ctx, s.DB.Q, it, target, reason)
}

// consumeWith marks a carried item as brought in, in q's transaction.
func (s *Service) consumeWith(ctx context.Context, q *dbgen.Queries, it dbgen.MigrateItem, target *int64, reason string) error {
	if s.failMark != nil {
		if err := s.failMark(it); err != nil {
			return err
		}
	}
	return q.ConsumeCarriedItem(ctx, dbgen.ConsumeCarriedItemParams{Now: s.Clock.Now().UnixMilli(), TargetID: target,
		Reason: reason, Source: it.Source, Kind: it.Kind, SourceID: it.SourceID})
}

// bringUser brings a carried user in, in q's transaction; every write's
// error counts (item 168).
func (s *Service) bringUser(ctx context.Context, q *dbgen.Queries, c carriedUser, u seerrUserRaw) (dbgen.User, error) {
	source, ext := "local", ""
	switch c.SignIn {
	case "plex":
		if u.PlexID != 0 {
			source, ext = "plex", strconv.FormatInt(u.PlexID, 10)
		}
	case "jellyfin":
		if u.JellyfinUserID != "" {
			source, ext = "jellyfin", strings.ReplaceAll(u.JellyfinUserID, "-", "")
		}
	}
	if ext != "" {
		if existing, err := q.GetUserByExternal(ctx, dbgen.GetUserByExternalParams{AuthSource: source, ExternalID: ext}); err == nil {
			return existing, nil
		}
	}
	row, err := s.Users.CreateExternalTx(ctx, q, source, ext, u.name(), u.Email)
	if err != nil {
		return row, err
	}
	role := c.Role
	if role != users.RoleAdmin {
		role = users.RoleMember
	}
	if role != row.Role {
		if err := q.UpdateUserProfile(ctx, dbgen.UpdateUserProfileParams{ID: row.ID, DisplayName: row.DisplayName, Email: row.Email,
			Role: role, AutoApprove: row.AutoApprove, MaxCertification: row.MaxCertification, NotifyJson: row.NotifyJson, Now: s.Clock.Now().UnixMilli()}); err != nil {
			return row, fmt.Errorf("set %s's role: %w", row.DisplayName, err)
		}
		row.Role = role
	}
	// Quotas: the per-user limits Seerr had (the /quota answer, else the
	// user's own fields); none means no limit.
	var quota seerrQuota
	_ = json.Unmarshal(c.Quota, &quota)
	set := func(kind string, lim, days *int) error {
		if lim == nil {
			return q.DeleteQuota(ctx, dbgen.DeleteQuotaParams{UserID: row.ID, Kind: kind})
		}
		d := 7
		if days != nil && *days > 0 {
			d = *days
		}
		return q.PutQuota(ctx, dbgen.PutQuotaParams{UserID: row.ID, Kind: kind, Lim: int64(*lim), PeriodDays: int64(d)})
	}
	ml, md := quota.Movie.Limit, quota.Movie.Days
	if ml == nil {
		ml, md = u.MovieQuotaLimit, u.MovieQuotaDays
	}
	tl, td := quota.TV.Limit, quota.TV.Days
	if tl == nil {
		tl, td = u.TVQuotaLimit, u.TVQuotaDays
	}
	if err := set("film", ml, md); err != nil {
		return row, fmt.Errorf("%s's film quota: %w", row.DisplayName, err)
	}
	if err := set("series", tl, td); err != nil {
		return row, fmt.Errorf("%s's series quota: %w", row.DisplayName, err)
	}
	return row, nil
}

func (s *Service) bringRequest(ctx context.Context, userID int64, r seerrRequestRaw) (dbgen.Request, error) {
	kind := "film"
	if r.Type == "tv" {
		kind = "series"
	}
	status := Pending
	switch {
	case r.Media.Status == 5 || r.Status == 5:
		status = Available
	case r.Status == 3:
		status = Declined
	case r.Status == 4:
		status = Failed
	case r.Status == 2:
		status = Approved
	}
	var seasons []int
	for _, se := range r.Seasons {
		if se.SeasonNumber > 0 {
			seasons = append(seasons, se.SeasonNumber)
		}
	}
	title, year, poster, cert := "", int64(0), "", ""
	var item *int64
	switch kind {
	case "film":
		if f, err := s.DB.Q.GetFilmByTMDB(ctx, int64(r.Media.TmdbID)); err == nil {
			title, year, poster, cert, item = f.Title, f.Year, f.PosterPath, f.Certification, &f.ID
		}
	case "series":
		if sr, err := s.DB.Q.GetSeriesByTMDB(ctx, int64(r.Media.TmdbID)); err == nil {
			title, year, poster, cert, item = sr.Title, sr.Year, sr.PosterPath, sr.Certification, &sr.ID
		}
	}
	if title == "" && s.TMDB != nil {
		if l, err := s.lookup(ctx, kind, r.Media.TmdbID); err == nil {
			title, year, poster, cert = l.Title, int64(l.Year), l.PosterPath, l.Certification
		}
	}
	if title == "" {
		// v0.3.3: say it is unknown, not a bare number.
		title = fmt.Sprintf("Unknown title (TMDB %d)", r.Media.TmdbID)
	}
	created := parseTime(r.CreatedAt, s.Clock.Now())
	seasonsJSON, _ := json.Marshal(nonNilInts(normSeasons(seasons)))
	row, err := s.DB.Q.CreateRequest(ctx, dbgen.CreateRequestParams{UserID: userID, Kind: kind, TmdbID: int64(r.Media.TmdbID),
		Title: title, Year: year, PosterPath: poster, Certification: cert, SeasonsJson: string(seasonsJSON), ItemID: item,
		Status: status, Source: "seerr", SeerrID: int64(r.ID), Now: created.UnixMilli()})
	if err != nil {
		return row, err
	}
	if status != Pending {
		upd := parseTime(r.UpdatedAt, created).UnixMilli()
		if _, err := s.DB.SQL.ExecContext(ctx, "UPDATE requests SET decided_at = ?, available_at = ? WHERE id = ?",
			upd, map[bool]int64{true: upd, false: 0}[status == Available], row.ID); err != nil {
			return row, err
		}
	}
	return row, nil
}

func parseTime(s string, def time.Time) time.Time {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return def
	}
	return t
}

// FillTitles looks up titles for requests brought in without one (a
// Seerr request for something not in the library, imported before the
// TMDB key was added). It does at most limit a run.
func (s *Service) FillTitles(ctx context.Context, limit int) int {
	if s.TMDB == nil {
		return 0
	}
	// Both placeholders: "TMDB n" before v0.3.3, "Unknown title (TMDB n)"
	// since (item 134, R10-5: those were never filled in).
	rows, err := s.DB.SQL.QueryContext(ctx, "SELECT id, kind, tmdb_id FROM requests WHERE (title LIKE 'TMDB %' OR title LIKE 'Unknown title (TMDB %)') AND tmdb_id > 0 LIMIT ?", limit)
	if err != nil {
		s.Log.Warn("request titles weren't filled in: the requests couldn't be read; the next run tries again", "err", err)
		return 0
	}
	type row struct {
		id, tmdb int64
		kind     string
	}
	var todo []row
	func() {
		defer func() { _ = rows.Close() }()
		for rows.Next() {
			var r row
			if err := rows.Scan(&r.id, &r.kind, &r.tmdb); err != nil {
				s.Log.Warn("a request's title wasn't filled in: it couldn't be read", "err", err)
				continue
			}
			todo = append(todo, r)
		}
		// Best effort (item 175): what was read is filled in, the rest next run.
		if err := rows.Err(); err != nil {
			s.Log.Warn("filling in request titles stopped early; the next run carries on", "read", len(todo), "err", err)
		}
	}()
	n := 0
	for _, r := range todo {
		l, err := s.lookup(ctx, r.kind, int(r.tmdb))
		if err != nil || l.Title == "" {
			continue
		}
		if _, err := s.DB.SQL.ExecContext(ctx, "UPDATE requests SET title = ?, year = ?, poster_path = ?, certification = ? WHERE id = ?",
			l.Title, l.Year, l.PosterPath, l.Certification, r.id); err == nil {
			n++
		}
	}
	return n
}
