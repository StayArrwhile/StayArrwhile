// Package users manages household accounts: roles, permissions, allowed
// quality profiles, request quotas, the certification limit for kids,
// per-user notification choices and the links to media server accounts.
// Sign-in itself lives in internal/auth.
package users

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/stayarrwhile/stayarrwhile/internal/clock"
	"github.com/stayarrwhile/stayarrwhile/internal/db"
	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/library"
	"github.com/stayarrwhile/stayarrwhile/internal/settings"
)

// Roles (mirroring internal/auth).
const (
	RoleOwner  = "owner"
	RoleAdmin  = "admin"
	RoleMember = "member"
	RoleKids   = "kids"
)

// Permissions.
const (
	PermRequestFilm   = "request_film"
	PermRequestSeries = "request_series"
	PermRequestMusic  = "request_music"
	PermSeeOthers     = "see_others"
	PermReport        = "report"
	PermManage        = "manage_requests"
)

// AllPerms in display order.
var AllPerms = []string{PermRequestFilm, PermRequestSeries, PermRequestMusic, PermSeeOthers, PermReport, PermManage}

// PermLabels are the switches on the user page.
var PermLabels = map[string]string{
	PermRequestFilm: "Request films", PermRequestSeries: "Request series", PermRequestMusic: "Request music",
	PermSeeOthers: "See what others have asked for", PermReport: "Report a problem with a title",
	PermManage: "Approve other people’s requests",
}

// DefaultPerms are a role's permissions until the owner changes them.
func DefaultPerms(role string) []string {
	switch role {
	case RoleOwner, RoleAdmin:
		return append([]string(nil), AllPerms...)
	case RoleKids:
		return []string{PermRequestFilm, PermRequestSeries}
	}
	return []string{PermRequestFilm, PermRequestSeries, PermSeeOthers, PermReport}
}

// Quota kinds.
var QuotaKinds = []string{"film", "series", "music"}

// DefaultQuotas are a new account's limits (fixtures: Sam 3 films and 2
// series a week; Theo 2 a week).
func DefaultQuotas(role string) map[string]int {
	switch role {
	case RoleOwner, RoleAdmin:
		return nil
	case RoleKids:
		return map[string]int{"film": 2, "series": 2}
	}
	return map[string]int{"film": 3, "series": 2}
}

// Notify is a user's own notifications.
type Notify struct {
	Approved  bool   `json:"approved"`
	Available bool   `json:"available"`
	Declined  bool   `json:"declined"`
	Upgraded  bool   `json:"upgraded"`
	Jellyfin  bool   `json:"jellyfin"`
	Plex      bool   `json:"plex"`
	Email     bool   `json:"email"`
	Ntfy      bool   `json:"ntfy"`
	NtfyTopic string `json:"ntfyTopic"`
}

// DefaultNotify is what a new account is told (fixture: Sam, approved and
// available, via Jellyfin and email).
func DefaultNotify() Notify {
	return Notify{Approved: true, Available: true, Declined: true, Jellyfin: true, Email: true}
}

// ParseNotify reads notify_json, filling defaults for an empty document.
func ParseNotify(raw string) Notify {
	n := DefaultNotify()
	if strings.TrimSpace(raw) == "" || raw == "{}" {
		return n
	}
	_ = json.Unmarshal([]byte(raw), &n)
	return n
}

// Service manages users.
type Service struct {
	DB       *db.DB
	Clock    clock.Clock
	Settings *settings.Store
	Profiles *library.Profiles
	Log      *slog.Logger
	// Zone is the household's time zone (quota weeks start Monday 00:00 there).
	Zone *time.Location
}

func (s *Service) zone() *time.Location {
	if s.Zone != nil {
		return s.Zone
	}
	return time.Local
}

// Quota is one kind's limit and use.
type Quota struct {
	Kind       string `json:"kind"`
	Limit      int    `json:"limit"` // -1 = no limit
	PeriodDays int    `json:"periodDays"`
	Used       int    `json:"used"`
	ResetsAt   int64  `json:"resetsAt"`
}

// Link is a media server account.
type Link struct {
	ServerID      int64  `json:"serverId"`
	ServerKind    string `json:"serverKind"`
	ServerName    string `json:"serverName"`
	ExternalID    string `json:"externalId"`
	DisplayName   string `json:"displayName"`
	Email         string `json:"email"`
	WatchlistSync bool   `json:"watchlistSync"`
	HasToken      bool   `json:"hasToken"`
	LastSignInAt  int64  `json:"lastSignInAt"`
	LastSyncAt    int64  `json:"lastSyncAt"`
	LastSyncNote  string `json:"lastSyncNote"`
}

// User is an account as the API shows it.
type User struct {
	ID               int64    `json:"id"`
	Username         string   `json:"username"`
	DisplayName      string   `json:"displayName"`
	Email            string   `json:"email"`
	Role             string   `json:"role"`
	AuthSource       string   `json:"authSource"`
	Suspended        bool     `json:"suspended"`
	HasPassword      bool     `json:"hasPassword"`
	CreatedAt        int64    `json:"createdAt"`
	LastSeenAt       int64    `json:"lastSeenAt"`
	AutoApprove      bool     `json:"autoApprove"`
	MaxCertification string   `json:"maxCertification"`
	Permissions      []string `json:"permissions"`
	AllowedProfiles  []int64  `json:"allowedProfiles"`
	// Pages the account may open, and where it lands (F7). The owner and
	// admins get every page and land on the Overview.
	Pages       []string `json:"pages"`
	LandingPage string   `json:"landingPage"`
	Quotas      []Quota  `json:"quotas"`
	Notify      Notify   `json:"notify"`
	Links       []Link   `json:"links"`
}

// IsAdmin reports owner or admin.
func (u User) IsAdmin() bool { return u.Role == RoleOwner || u.Role == RoleAdmin }

// Can reports a permission.
func (u User) Can(perm string) bool {
	if u.IsAdmin() {
		return true
	}
	for _, p := range u.Permissions {
		if p == perm {
			return true
		}
	}
	return false
}

// DefaultProfile is the first allowed profile (0 = none allowed; admins
// with no list may use any).
func (u User) DefaultProfile() int64 {
	if len(u.AllowedProfiles) > 0 {
		return u.AllowedProfiles[0]
	}
	return 0
}

// AllowsProfile reports whether the user may request with profile id.
func (u User) AllowsProfile(id int64) bool {
	if u.IsAdmin() && len(u.AllowedProfiles) == 0 {
		return true
	}
	for _, p := range u.AllowedProfiles {
		if p == id {
			return true
		}
	}
	return false
}

// Get loads a user with permissions, profiles, quotas and links.
func (s *Service) Get(ctx context.Context, id int64) (User, error) {
	u, err := s.DB.Q.GetUser(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, library.ErrNotFound
	}
	if err != nil {
		return User{}, err
	}
	return s.view(ctx, u)
}

func (s *Service) view(ctx context.Context, u dbgen.User) (User, error) {
	v := User{ID: u.ID, Username: u.Username, DisplayName: u.DisplayName, Email: u.Email, Role: u.Role, AuthSource: u.AuthSource,
		Suspended: u.Suspended != 0, HasPassword: u.PasswordHash != "", CreatedAt: u.CreatedAt, LastSeenAt: u.LastSeenAt,
		AutoApprove: u.AutoApprove != 0 || u.Role == RoleOwner || u.Role == RoleAdmin, MaxCertification: u.MaxCertification,
		Notify: ParseNotify(u.NotifyJson), Links: []Link{}, Quotas: []Quota{}}
	v.Pages, v.LandingPage = AccessOf(u)
	if u.PermsSet != 0 {
		perms, err := s.DB.Q.ListUserPermissions(ctx, u.ID)
		if err != nil {
			return v, err
		}
		v.Permissions = perms
	} else {
		v.Permissions = DefaultPerms(u.Role)
	}
	if v.Permissions == nil {
		v.Permissions = []string{}
	}
	profs, err := s.DB.Q.ListUserProfiles(ctx, u.ID)
	if err != nil {
		return v, err
	}
	v.AllowedProfiles = profs
	if v.AllowedProfiles == nil {
		v.AllowedProfiles = []int64{}
	}
	if v.Quotas, err = s.quotas(ctx, u); err != nil {
		return v, err
	}
	links, err := s.DB.Q.ListUserLinks(ctx, u.ID)
	if err != nil {
		return v, err
	}
	for _, l := range links {
		m, err := s.DB.Q.GetMediaServer(ctx, l.ServerID)
		if err != nil {
			continue
		}
		v.Links = append(v.Links, Link{ServerID: l.ServerID, ServerKind: m.Kind, ServerName: m.Name, ExternalID: l.ExternalID,
			DisplayName: l.DisplayName, Email: l.Email, WatchlistSync: l.WatchlistSync != 0, HasToken: l.TokenSecretRef != "",
			LastSignInAt: l.LastSignInAt, LastSyncAt: l.LastSyncAt, LastSyncNote: l.LastSyncNote})
	}
	return v, nil
}

// List returns every user.
func (s *Service) List(ctx context.Context) ([]User, error) {
	rows, err := s.DB.Q.ListUsers(ctx)
	if err != nil {
		return nil, fmt.Errorf("list users: %w", err)
	}
	out := make([]User, 0, len(rows))
	for _, u := range rows {
		v, err := s.view(ctx, u)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, nil
}

// WindowStart returns when the current quota period began: Monday 00:00
// for weekly quotas, the 1st for monthly ones, else a rolling window.
func WindowStart(now time.Time, periodDays int, zone *time.Location) (start, resets time.Time) {
	t := now.In(zone)
	switch periodDays {
	case 7:
		wd := (int(t.Weekday()) + 6) % 7 // Monday = 0
		start = time.Date(t.Year(), t.Month(), t.Day()-wd, 0, 0, 0, 0, zone)
		return start, start.AddDate(0, 0, 7)
	case 30:
		start = time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, zone)
		return start, start.AddDate(0, 1, 0)
	}
	start = now.Add(-time.Duration(periodDays) * 24 * time.Hour)
	return start, now.Add(24 * time.Hour)
}

func (s *Service) quotas(ctx context.Context, u dbgen.User) ([]Quota, error) {
	rows, err := s.DB.Q.ListQuotas(ctx, u.ID)
	if err != nil {
		return nil, err
	}
	set := map[string]dbgen.Quota{}
	for _, r := range rows {
		set[r.Kind] = r
	}
	now := s.Clock.Now()
	out := make([]Quota, 0, len(QuotaKinds))
	for _, k := range QuotaKinds {
		q := Quota{Kind: k, Limit: -1, PeriodDays: 7}
		if r, ok := set[k]; ok && u.Role != RoleOwner && u.Role != RoleAdmin {
			q.Limit, q.PeriodDays = int(r.Lim), int(r.PeriodDays)
		}
		start, resets := WindowStart(now, q.PeriodDays, s.zone())
		n, err := s.DB.Q.CountQuotaUse(ctx, dbgen.CountQuotaUseParams{UserID: u.ID, Kind: k, Since: start.UnixMilli()})
		if err != nil {
			return nil, err
		}
		q.Used, q.ResetsAt = int(n), resets.UnixMilli()
		out = append(out, q)
	}
	return out, nil
}

// QuotaFor returns one kind's quota.
func (u User) QuotaFor(kind string) Quota {
	for _, q := range u.Quotas {
		if q.Kind == kind {
			return q
		}
	}
	return Quota{Kind: kind, Limit: -1}
}

// --- create and change ---

// NewUser is the invite form.
type NewUser struct {
	DisplayName string `json:"displayName"`
	Username    string `json:"username"`
	Email       string `json:"email"`
	Role        string `json:"role"`
	Password    string `json:"password"`
	// AuthSource local | jellyfin | plex; jellyfin/plex accounts sign in
	// with their server password and need no password here.
	AuthSource string `json:"authSource"`
	// Link to an account on a connected server (from the server's user list).
	ServerID   int64  `json:"serverId"`
	ExternalID string `json:"externalId"`
}

// FieldError is a validation problem in plain words.
type FieldError = library.Problem

var usernameRe = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._@-]{1,63}$`)

func fieldProblem(field, msg string) error {
	return &library.Problem{Status: 422, Title: "Check this field", Detail: msg, Fix: "Correct it and try again.", Field: field}
}

// Hasher hashes passwords (auth's argon2id).
type Hasher func(ctx context.Context, password string) (string, error)

// Create adds a household account with the role's default permissions,
// quotas and (for kids) a PG limit.
func (s *Service) Create(ctx context.Context, in NewUser, hash Hasher) (User, error) {
	in.DisplayName, in.Username, in.Email = strings.TrimSpace(in.DisplayName), strings.TrimSpace(in.Username), strings.TrimSpace(in.Email)
	if in.Role == "" {
		in.Role = RoleMember
	}
	if in.AuthSource == "" {
		in.AuthSource = "local"
	}
	switch {
	case utf8.RuneCountInString(in.DisplayName) < 1 || utf8.RuneCountInString(in.DisplayName) > 40:
		return User{}, fieldProblem("displayName", "Enter a name of 1 to 40 characters.")
	case !usernameRe.MatchString(in.Username):
		return User{}, fieldProblem("username", "Use 2 to 64 letters, numbers, dots, dashes or underscores.")
	case in.Role != RoleAdmin && in.Role != RoleMember && in.Role != RoleKids:
		return User{}, fieldProblem("role", "Pick admin, member or kids.")
	case in.AuthSource != "local" && in.AuthSource != "jellyfin" && in.AuthSource != "plex":
		return User{}, fieldProblem("authSource", "Pick local, Jellyfin or Plex.")
	case in.AuthSource == "local" && utf8.RuneCountInString(in.Password) < 12:
		return User{}, fieldProblem("password", "Use at least 12 characters. A few unrelated words work well.")
	}
	if _, err := s.DB.Q.GetUserByUsername(ctx, in.Username); err == nil {
		return User{}, fieldProblem("username", "That username is taken.")
	}
	ph := ""
	if in.Password != "" {
		var err error
		if ph, err = hash(ctx, in.Password); err != nil {
			return User{}, err
		}
	}
	cert := ""
	if in.Role == RoleKids {
		cert = DefaultKidsLimit(s.country(ctx))
	}
	now := s.Clock.Now().UnixMilli()
	var row dbgen.User
	err := s.DB.Tx(ctx, func(q *dbgen.Queries) error {
		var err error
		row, err = q.CreateHouseholdUser(ctx, dbgen.CreateHouseholdUserParams{Username: in.Username, DisplayName: in.DisplayName,
			Email: in.Email, Role: in.Role, AuthSource: in.AuthSource, ExternalID: in.ExternalID, PasswordHash: ph,
			MaxCertification: cert, NotifyJson: "{}", Now: now})
		if err != nil {
			return err
		}
		return s.applyDefaultsTx(ctx, q, row)
	})
	if err != nil {
		return User{}, fmt.Errorf("create user: %w", err)
	}
	s.Log.Info("user created", "user_id", row.ID, "username", row.Username, "role", row.Role, "auth_source", row.AuthSource)
	return s.Get(ctx, row.ID)
}

// applyDefaultsTx gives a new account its role's quotas and its default
// profiles: kids a profile called "Kids" when there is one; everyone else
// (and kids without one) the film and series defaults (Profiles · Defaults,
// v0.2.1). Before defaults exist, the first fitting profile by name.
func (s *Service) applyDefaultsTx(ctx context.Context, q *dbgen.Queries, u dbgen.User) error {
	for k, lim := range DefaultQuotas(u.Role) {
		if err := q.PutQuota(ctx, dbgen.PutQuotaParams{UserID: u.ID, Kind: k, Lim: int64(lim), PeriodDays: 7}); err != nil {
			return err
		}
	}
	if u.Role == RoleOwner || u.Role == RoleAdmin {
		return nil
	}
	profs, err := q.ListQualityProfiles(ctx)
	if err != nil {
		return err
	}
	exists := map[int64]bool{}
	for _, p := range profs {
		exists[p.ID] = p.Kind != "music"
	}
	var picks []int64
	if u.Role == RoleKids {
		for _, p := range profs {
			if p.Kind != "music" && strings.Contains(strings.ToLower(p.Name), "kid") {
				picks = append(picks, p.ID)
				break
			}
		}
	}
	if len(picks) == 0 && s.Profiles != nil {
		if d, err := s.Profiles.Defaults(ctx); err == nil {
			for _, id := range []int64{d.FilmProfileID, d.SeriesProfileID} {
				if exists[id] && !slices.Contains(picks, id) {
					picks = append(picks, id)
				}
			}
		}
	}
	if len(picks) == 0 {
		var pick *dbgen.QualityProfile
		for i := range profs {
			isKids := strings.Contains(strings.ToLower(profs[i].Name), "kid")
			if (u.Role == RoleKids) == isKids && profs[i].Kind != "music" {
				pick = &profs[i]
				break
			}
		}
		if pick == nil && len(profs) > 0 {
			pick = &profs[0]
		}
		if pick != nil {
			picks = append(picks, pick.ID)
		}
	}
	for i, id := range picks {
		if err := q.AddUserProfile(ctx, dbgen.AddUserProfileParams{UserID: u.ID, ProfileID: id, Position: int64(i)}); err != nil {
			return err
		}
	}
	return nil
}

// Patch changes a user; nil fields stay as they are.
type Patch struct {
	DisplayName      *string        `json:"displayName"`
	Email            *string        `json:"email"`
	Role             *string        `json:"role"`
	AutoApprove      *bool          `json:"autoApprove"`
	MaxCertification *string        `json:"maxCertification"`
	Permissions      *[]string      `json:"permissions"`
	AllowedProfiles  *[]int64       `json:"allowedProfiles"`
	Quotas           *[]QuotaLimit  `json:"quotas"`
	Notify           *Notify        `json:"notify"`
	Suspended        *bool          `json:"suspended"`
	Watchlist        *WatchlistFlag `json:"watchlist"`
	// Pages and LandingPage apply to members and kids accounts (F7).
	Pages       *[]string `json:"pages"`
	LandingPage *string   `json:"landingPage"`
}

// QuotaLimit sets one kind's limit (-1 removes it).
type QuotaLimit struct {
	Kind       string `json:"kind"`
	Limit      int    `json:"limit"`
	PeriodDays int    `json:"periodDays"`
}

// WatchlistFlag turns one link's watchlist sync on or off.
type WatchlistFlag struct {
	ServerID int64 `json:"serverId"`
	On       bool  `json:"on"`
}

// Update applies a patch. The owner's role can't change, and only the
// owner may make or unmake admins, or suspend or reinstate one.
func (s *Service) Update(ctx context.Context, actorRole string, id int64, p Patch) (User, error) {
	u, err := s.DB.Q.GetUser(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, library.ErrNotFound
	}
	if err != nil {
		return User{}, err
	}
	if p.Suspended != nil && *p.Suspended != (u.Suspended == 1) && u.Role == RoleAdmin && actorRole != RoleOwner {
		return User{}, &library.Problem{Status: 403, Title: "Only the owner can do that", Detail: "Only the owner can suspend or reinstate an admin.", Fix: "Ask the owner."}
	}
	cur, err := s.view(ctx, u)
	if err != nil {
		return User{}, err
	}
	params := dbgen.UpdateUserProfileParams{ID: u.ID, DisplayName: u.DisplayName, Email: u.Email, Role: u.Role,
		AutoApprove: u.AutoApprove, MaxCertification: u.MaxCertification, NotifyJson: u.NotifyJson, Now: s.Clock.Now().UnixMilli()}
	if p.DisplayName != nil {
		d := strings.TrimSpace(*p.DisplayName)
		if utf8.RuneCountInString(d) < 1 || utf8.RuneCountInString(d) > 40 {
			return User{}, fieldProblem("displayName", "Enter a name of 1 to 40 characters.")
		}
		params.DisplayName = d
	}
	if p.Email != nil {
		e := strings.TrimSpace(*p.Email)
		if e != "" && !strings.Contains(e, "@") {
			return User{}, fieldProblem("email", "Enter an email address like sam@home.lan, or leave it empty.")
		}
		params.Email = e
	}
	if p.Role != nil && *p.Role != u.Role {
		switch {
		case u.Role == RoleOwner:
			return User{}, fieldProblem("role", "The owner stays the owner.")
		case *p.Role != RoleAdmin && *p.Role != RoleMember && *p.Role != RoleKids:
			return User{}, fieldProblem("role", "Pick admin, member or kids.")
		case (*p.Role == RoleAdmin || u.Role == RoleAdmin) && actorRole != RoleOwner:
			return User{}, &library.Problem{Status: 403, Title: "Only the owner can do that", Detail: "Only the owner can make someone an admin or remove an admin.", Fix: "Ask the owner."}
		}
		params.Role = *p.Role
		if params.Role == RoleKids && params.MaxCertification == "" {
			params.MaxCertification = DefaultKidsLimit(s.country(ctx))
		}
	}
	if p.AutoApprove != nil {
		params.AutoApprove = b2i(*p.AutoApprove)
	}
	if p.MaxCertification != nil {
		c := strings.TrimSpace(*p.MaxCertification)
		if c != "" {
			if _, ok := CertAge(s.country(ctx), c); !ok {
				return User{}, fieldProblem("maxCertification", "That isn't a certification StayArrwhile knows for "+s.country(ctx)+".")
			}
		}
		params.MaxCertification = c
	}
	if p.Notify != nil {
		n := *p.Notify
		n.NtfyTopic = strings.TrimSpace(n.NtfyTopic)
		if n.Ntfy && !ntfyTopicRe.MatchString(n.NtfyTopic) {
			return User{}, fieldProblem("notify.ntfyTopic", "Use 1 to 64 letters, numbers, dashes or underscores for the ntfy topic.")
		}
		b, _ := json.Marshal(n)
		params.NotifyJson = string(b)
	}
	if p.AllowedProfiles != nil {
		for _, pid := range *p.AllowedProfiles {
			if _, err := s.DB.Q.GetQualityProfile(ctx, pid); err != nil {
				return User{}, fieldProblem("allowedProfiles", "One of those profiles doesn't exist.")
			}
		}
	}
	if p.Permissions != nil {
		for _, perm := range *p.Permissions {
			if PermLabels[perm] == "" {
				return User{}, fieldProblem("permissions", "Unknown permission "+perm+".")
			}
		}
	}
	if p.Quotas != nil {
		for _, q := range *p.Quotas {
			if !contains(QuotaKinds, q.Kind) || q.Limit < -1 || q.Limit > 100 || (q.PeriodDays != 0 && (q.PeriodDays < 1 || q.PeriodDays > 365)) {
				return User{}, fieldProblem("quotas", "Quotas are 0 to 100 per period, for films, series or music.")
			}
		}
	}
	// Pages (F7): only for members and kids accounts; the owner and admins
	// see every page whatever is stored.
	var pagesJSON, landingPage string
	setPages := (p.Pages != nil || p.LandingPage != nil) && params.Role != RoleOwner && params.Role != RoleAdmin
	if setPages {
		if pagesJSON, landingPage, err = pagesPatch(u, p.Pages, p.LandingPage); err != nil {
			return User{}, err
		}
	}
	err = s.DB.Tx(ctx, func(q *dbgen.Queries) error {
		if err := q.UpdateUserProfile(ctx, params); err != nil {
			return err
		}
		if setPages {
			if err := q.SetUserPages(ctx, dbgen.SetUserPagesParams{PagesJson: pagesJSON, LandingPage: landingPage, Now: params.Now, ID: id}); err != nil {
				return err
			}
		}
		if p.Permissions != nil {
			if err := q.ClearUserPermissions(ctx, id); err != nil {
				return err
			}
			for _, perm := range *p.Permissions {
				if err := q.AddUserPermission(ctx, dbgen.AddUserPermissionParams{UserID: id, Perm: perm}); err != nil {
					return err
				}
			}
			if err := q.MarkUserPermsSet(ctx, dbgen.MarkUserPermsSetParams{Now: params.Now, ID: id}); err != nil {
				return err
			}
		}
		if p.AllowedProfiles != nil {
			if err := q.ClearUserProfiles(ctx, id); err != nil {
				return err
			}
			for i, pid := range *p.AllowedProfiles {
				if err := q.AddUserProfile(ctx, dbgen.AddUserProfileParams{UserID: id, ProfileID: pid, Position: int64(i)}); err != nil {
					return err
				}
			}
		}
		if p.Quotas != nil {
			for _, ql := range *p.Quotas {
				if ql.Limit < 0 {
					if err := q.DeleteQuota(ctx, dbgen.DeleteQuotaParams{UserID: id, Kind: ql.Kind}); err != nil {
						return err
					}
					continue
				}
				pd := ql.PeriodDays
				if pd == 0 {
					pd = 7
				}
				if err := q.PutQuota(ctx, dbgen.PutQuotaParams{UserID: id, Kind: ql.Kind, Lim: int64(ql.Limit), PeriodDays: int64(pd)}); err != nil {
					return err
				}
			}
		}
		if p.Suspended != nil {
			if u.Role == RoleOwner && *p.Suspended {
				return fieldProblem("suspended", "The owner can't be suspended.")
			}
			if err := q.SetUserSuspended(ctx, dbgen.SetUserSuspendedParams{Suspended: b2i(*p.Suspended), Now: params.Now, ID: id}); err != nil {
				return err
			}
			if *p.Suspended {
				if err := q.DeleteUserSessions(ctx, id); err != nil {
					return err
				}
			}
		}
		if p.Watchlist != nil {
			if err := q.SetLinkWatchlist(ctx, dbgen.SetLinkWatchlistParams{WatchlistSync: b2i(p.Watchlist.On), UserID: id, ServerID: p.Watchlist.ServerID}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		var lp *library.Problem
		if errors.As(err, &lp) {
			return User{}, err
		}
		return User{}, fmt.Errorf("save user: %w", err)
	}
	_ = cur
	s.Log.Info("user updated", "user_id", id)
	return s.Get(ctx, id)
}

var ntfyTopicRe = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// Delete removes a user (not the owner): their open requests are
// cancelled, available titles stay in the library, and media server
// accounts are untouched.
func (s *Service) Delete(ctx context.Context, id int64) error {
	u, err := s.DB.Q.GetUser(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return library.ErrNotFound
	}
	if err != nil {
		return err
	}
	if u.Role == RoleOwner {
		return &library.Problem{Status: 409, Title: "The owner stays", Detail: "The owner account can't be removed.", Fix: ""}
	}
	// Their requests go with them, and so did everyone else's "Me too" on
	// those: the voters no longer wanted the title anywhere, weren't told
	// when it arrived, and their watchlist never asked again. A request
	// someone else said "Me too" to passes to the earliest of them instead
	// (field notes item 136, D1-5).
	handed := 0
	if err := s.DB.Tx(ctx, func(q *dbgen.Queries) error {
		reqs, err := q.ListRequestsByUser(ctx, id)
		if err != nil {
			return fmt.Errorf("list their requests: %w", err)
		}
		for _, r := range reqs {
			votes, err := q.ListVotes(ctx, r.ID)
			if err != nil {
				return fmt.Errorf("list votes: %w", err)
			}
			for _, v := range votes {
				if v.UserID == id {
					continue
				}
				if err := q.HandRequestTo(ctx, dbgen.HandRequestToParams{UserID: v.UserID, ID: r.ID}); err != nil {
					return fmt.Errorf("hand the request on: %w", err)
				}
				if _, err := q.RemoveVote(ctx, dbgen.RemoveVoteParams{RequestID: r.ID, UserID: v.UserID}); err != nil {
					return fmt.Errorf("hand the request on: %w", err)
				}
				handed++
				break
			}
		}
		return q.DeleteUser(ctx, id)
	}); err != nil {
		return fmt.Errorf("delete user: %w", err)
	}
	s.Log.Info("user removed", "user_id", id, "username", u.Username, "requests_handed_on", handed)
	return nil
}

func (s *Service) country(ctx context.Context) string {
	if s.Settings == nil {
		return "GB"
	}
	g, err := s.Settings.General(ctx)
	if err != nil || g.Metadata.CertificationCountry == "" {
		return "GB"
	}
	return g.Metadata.CertificationCountry
}

// Country is the certification country (Settings · General · Metadata).
func (s *Service) Country(ctx context.Context) string { return s.country(ctx) }

// Touch records that the user was seen (at most once a minute).
func (s *Service) Touch(ctx context.Context, id int64) {
	_ = s.DB.Q.TouchUserSeen(ctx, dbgen.TouchUserSeenParams{Now: s.Clock.Now().UnixMilli(), ID: id})
}

func b2i(b bool) int64 {
	if b {
		return 1
	}
	return 0
}

func contains(xs []string, v string) bool {
	for _, x := range xs {
		if x == v {
			return true
		}
	}
	return false
}

// SortByRole orders owner, admins, members, kids, then by name.
func SortByRole(us []User) {
	rank := map[string]int{RoleOwner: 0, RoleAdmin: 1, RoleMember: 2, RoleKids: 3}
	sort.SliceStable(us, func(i, j int) bool {
		if rank[us[i].Role] != rank[us[j].Role] {
			return rank[us[i].Role] < rank[us[j].Role]
		}
		return strings.ToLower(us[i].DisplayName) < strings.ToLower(us[j].DisplayName)
	})
}
