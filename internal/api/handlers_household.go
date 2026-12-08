package api

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	apigen "github.com/stayarrwhile/stayarrwhile/internal/api/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/auth"
	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/downloads"
	"github.com/stayarrwhile/stayarrwhile/internal/forecast"
	"github.com/stayarrwhile/stayarrwhile/internal/library"
	"github.com/stayarrwhile/stayarrwhile/internal/mediaserver"
	"github.com/stayarrwhile/stayarrwhile/internal/requests"
	"github.com/stayarrwhile/stayarrwhile/internal/users"
)

// requirePerson is requireUser for /users/me: the API key is no one's
// account (it acts as an admin, item 130 R6-1), so it can't read or change
// the owner's settings or link a Plex account to them (R6-2).
func requirePerson(w http.ResponseWriter, r *http.Request) (auth.Principal, bool) {
	p, ok := requireUser(w, r)
	if !ok {
		return p, false
	}
	if p.Via == "apikey" {
		problem(w, http.StatusForbidden, "Not with an API key", "An API key isn't anyone's account, so it has no settings or links of its own.",
			"Sign in to change your own account.")
		return p, false
	}
	return p, true
}

// requireAdminPerson is requireAdmin for what needs a signed-in person (as
// keytrust.go lists): Connect Plex links the approving Plex account to
// whoever connects (the API key is no one, and actor would make it the
// owner: item 159 A-1), and adding or linking people, an import or a new
// media server could sign someone in. detail and fix say why. A setting
// the key may save as it is refuses it only when it changes.
func requireAdminPerson(w http.ResponseWriter, r *http.Request, detail, fix string) (auth.Principal, bool) {
	p, ok := requireAdmin(w, r)
	if !ok {
		return p, false
	}
	if p.Via == "apikey" {
		problem(w, http.StatusForbidden, "Not with an API key", detail, fix)
		return p, false
	}
	return p, true
}

// actor loads the caller's household account. The API key, which belongs
// to no one, stands for the owner where something needs a person (a
// request's requester, Home's rows); /users/me refuses it (requirePerson).
func (s *Server) actor(ctx context.Context, p auth.Principal) (users.User, error) {
	if p.Via == "apikey" || p.UserID == 0 {
		o, err := s.DB.Q.GetOwner(ctx)
		if err != nil {
			return users.User{}, fmt.Errorf("owner: %w", err)
		}
		return s.Users.Get(ctx, o.ID)
	}
	return s.Users.Get(ctx, p.UserID)
}

// viewFilter is what the caller may see: kids accounts only titles within
// their certification limit.
func (s *Server) viewFilter(ctx context.Context, p auth.Principal) users.Filter {
	if p.Role != auth.RoleKids || s.Users == nil {
		return users.Filter{}
	}
	u, err := s.DB.Q.GetUser(ctx, p.UserID)
	if err != nil {
		return users.Filter{Country: "GB", Limit: "U"}
	}
	limit := u.MaxCertification
	if limit == "" {
		limit = users.DefaultKidsLimit(s.Users.Country(ctx))
	}
	return users.Filter{Country: s.Users.Country(ctx), Limit: limit}
}

// --- sign-in with media server accounts ---

// GetSignInMethods implements GET /auth/methods.
func (s *Server) GetSignInMethods(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	out := apigen.SignInMethods{Local: true}
	g, _ := s.Settings.General(ctx)
	media := g.Security.SignInMethods != "local"
	if s.Media != nil && media {
		servers, _ := s.DB.Q.ListMediaServers(ctx)
		for _, m := range servers {
			if m.Enabled == 0 || m.SignIn == 0 {
				continue
			}
			switch m.Kind {
			case mediaserver.Jellyfin:
				out.Jellyfin = g.Security.SignInMethods != "plex"
			case mediaserver.Plex:
				out.Plex = g.Security.SignInMethods != "jellyfin"
			}
		}
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) lockedProblem(w http.ResponseWriter, err error) bool {
	var le *auth.LockedError
	if errors.As(err, &le) {
		problem(w, http.StatusLocked, "Too many tries", "Sign-in is paused after too many failed attempts.",
			"Try again after "+le.Until.In(s.loc()).Format("15:04")+".")
		return true
	}
	return false
}

// mediaSignIn reports whether Settings · General's Sign-in methods lets
// people in with a Jellyfin or Plex account, as GetSignInMethods shows it.
// The endpoints didn't ask: "Plex only" still let any Jellyfin user make
// themselves an account, and "Local account only" still signed in linked
// accounts (item 131, R7-3). If it's off, it says so in plain words.
func (s *Server) mediaSignIn(w http.ResponseWriter, r *http.Request, kind string) bool {
	g, _ := s.Settings.General(r.Context())
	if m := g.Security.SignInMethods; m == "local+media" || m == kind {
		return true
	}
	name := map[string]string{mediaserver.Jellyfin: "Jellyfin", mediaserver.Plex: "Plex"}[kind]
	problem(w, http.StatusForbidden, name+" sign-in is off", "The owner hasn't turned on signing in here with a "+name+" account.",
		"Sign in with your StayArrwhile username and password, or ask the owner.")
	return false
}

// LoginJellyfin implements POST /auth/jellyfin.
func (s *Server) LoginJellyfin(w http.ResponseWriter, r *http.Request) {
	var in apigen.LoginInput
	if !decode(w, r, &in) {
		return
	}
	ctx, ip := r.Context(), s.clientIP(r)
	if s.lockedProblem(w, s.Auth.IPLocked(ctx, ip)) || !s.mediaSignIn(w, r, mediaserver.Jellyfin) {
		return
	}
	acc, err := s.Media.SignInJellyfin(ctx, strings.TrimSpace(in.Username), in.Password)
	switch {
	case errors.Is(err, mediaserver.ErrNoServer):
		problem(w, http.StatusForbidden, "Jellyfin sign-in is off", "No connected Jellyfin server lets the household sign in here.",
			"Ask the owner, or sign in with a StayArrwhile account.")
		return
	case errors.Is(err, mediaserver.ErrSignInRefused):
		if s.lockedProblem(w, s.Auth.FailedExternal(ctx, ip)) {
			return
		}
		problem(w, http.StatusUnauthorized, "That didn't work", "Jellyfin didn't accept that username and password.",
			"Use the same details you use in the Jellyfin app.")
		return
	case err != nil:
		problem(w, http.StatusBadGateway, "Jellyfin didn't answer", "StayArrwhile couldn't check your Jellyfin account just now.",
			"Try again in a moment, or sign in with a StayArrwhile account.")
		s.log.Warn("jellyfin sign-in", "err", err)
		return
	}
	u, err := s.externalUser(ctx, "jellyfin", acc.ServerID, acc.UserID, acc.Name, "", "")
	if err != nil {
		s.signInFail(w, r, err)
		return
	}
	s.startSession(w, r, u, "jellyfin")
}

// externalUser finds (or, with household sign-in on, creates) the user
// behind a media server account and records the link.
func (s *Server) externalUser(ctx context.Context, source string, serverID int64, externalID, name, email, token string) (dbgen.User, error) {
	if l, err := s.DB.Q.GetUserLinkByExternal(ctx, dbgen.GetUserLinkByExternalParams{ServerID: serverID, ExternalID: externalID}); err == nil {
		u, err := s.DB.Q.GetUser(ctx, l.UserID)
		if err == nil {
			_ = s.Media.SaveLink(ctx, u.ID, serverID, externalID, name, email, token, true)
		}
		return u, err
	}
	// A user carried from Seerr (or invited) with this account.
	if u, err := s.DB.Q.GetUserByExternal(ctx, dbgen.GetUserByExternalParams{AuthSource: source, ExternalID: externalID}); err == nil {
		return u, s.Media.SaveLink(ctx, u.ID, serverID, externalID, name, email, token, true)
	}
	g, _ := s.Settings.General(ctx)
	if g.Security.SignInMethods == "local" {
		return dbgen.User{}, errNoHousehold
	}
	u, err := s.Users.CreateExternal(ctx, source, externalID, name, email)
	if err != nil {
		return u, err
	}
	return u, s.Media.SaveLink(ctx, u.ID, serverID, externalID, name, email, token, true)
}

var errNoHousehold = errors.New("household sign-in is off")

func (s *Server) signInFail(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, errNoHousehold):
		problem(w, http.StatusForbidden, "Not invited yet", "Your account isn't set up here yet.", "Ask the owner to invite you.")
	case errors.Is(err, auth.ErrSuspended):
		problem(w, http.StatusForbidden, "Account suspended", "This account is suspended.", "Ask the owner.")
	default:
		s.serverError(w, r, "sign you in", err)
	}
}

func (s *Server) startSession(w http.ResponseWriter, r *http.Request, u dbgen.User, via string) {
	tok, err := s.Auth.SignInUser(r.Context(), u, s.clientIP(r), r.UserAgent(), via)
	if err != nil {
		s.signInFail(w, r, err)
		return
	}
	s.setSessionCookie(w, r, tok)
	writeJSON(w, http.StatusOK, meFrom(u, "session"))
}

// StartPlexSignIn implements POST /auth/plex/pin.
func (s *Server) StartPlexSignIn(w http.ResponseWriter, r *http.Request) {
	if s.lockedProblem(w, s.Auth.IPLocked(r.Context(), s.clientIP(r))) || !s.mediaSignIn(w, r, mediaserver.Plex) {
		return
	}
	f, err := s.Media.StartPin(r.Context(), mediaserver.PurposeSignIn, 0)
	if err != nil {
		s.fail(w, r, "start the Plex sign-in", err)
		return
	}
	writeJSON(w, http.StatusCreated, f)
}

// CheckPlexSignIn implements GET /auth/plex/pin/{flow}.
func (s *Server) CheckPlexSignIn(w http.ResponseWriter, r *http.Request, flow string) {
	f, err := s.Media.CheckPin(r.Context(), flow, mediaserver.PurposeSignIn, 0)
	if err != nil {
		s.fail(w, r, "check the Plex sign-in", err)
		return
	}
	f.Servers = []mediaserver.PlexServerOpt{} // never list servers to someone not signed in
	writeJSON(w, http.StatusOK, f)
}

// FinishPlexSignIn implements POST /auth/plex/pin/{flow}/finish.
func (s *Server) FinishPlexSignIn(w http.ResponseWriter, r *http.Request, flow string) {
	ctx := r.Context()
	if !s.mediaSignIn(w, r, mediaserver.Plex) {
		return
	}
	acc, err := s.Media.FinishPlexSignIn(ctx, flow)
	if err != nil {
		var p *library.Problem
		if errors.As(err, &p) && p.Status == http.StatusForbidden {
			_ = s.Auth.FailedExternal(ctx, s.clientIP(r))
		}
		s.fail(w, r, "finish the Plex sign-in", err)
		return
	}
	u, err := s.externalUser(ctx, "plex", acc.ServerID, strconv.FormatInt(acc.Account.ID, 10), acc.Account.Name(), acc.Account.Email, acc.Token)
	if err != nil {
		s.signInFail(w, r, err)
		return
	}
	s.startSession(w, r, u, "plex")
}

// --- users ---

type householdUser struct {
	users.User
	Profiles []apigen.NamedProfile `json:"profiles"`
	Stats    apigen.UserStats      `json:"stats"`
	Via      map[string]string     `json:"via"`
}

func (s *Server) householdView(ctx context.Context, u users.User) householdUser {
	out := householdUser{User: u, Profiles: []apigen.NamedProfile{}, Via: map[string]string{}}
	names := map[int64]string{}
	if ps, err := s.DB.Q.ListQualityProfiles(ctx); err == nil {
		for _, p := range ps {
			names[p.ID] = p.Name
		}
	}
	for _, id := range u.AllowedProfiles {
		out.Profiles = append(out.Profiles, apigen.NamedProfile{Id: id, Name: names[id]})
	}
	if rs, err := s.DB.Q.ListRequestsByUser(ctx, u.ID); err == nil {
		for _, r := range rs {
			out.Stats.Total++
			switch r.Status {
			case requests.Available:
				out.Stats.Available++
			case requests.Pending:
				out.Stats.Pending++
			case requests.Declined:
				out.Stats.Declined++
			default:
				out.Stats.InProgress++
			}
		}
	}
	if s.Notify != nil {
		out.Via = s.Notify.UserVia(ctx, u)
	}
	return out
}

// ListUsers implements GET /users.
func (s *Server) ListUsers(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	us, err := s.Users.List(r.Context())
	if err != nil {
		s.fail(w, r, "list users", err)
		return
	}
	users.SortByRole(us)
	out := make([]householdUser, 0, len(us))
	for _, u := range us {
		out = append(out, s.householdView(r.Context(), u))
	}
	writeJSON(w, http.StatusOK, out)
}

// CreateUser implements POST /users.
func (s *Server) CreateUser(w http.ResponseWriter, r *http.Request) {
	p, ok := requireAdminPerson(w, r, keyPersonDetail, "Sign in as the owner or an admin to add someone.")
	if !ok {
		return
	}
	var in users.NewUser
	if !decode(w, r, &in) {
		return
	}
	if in.Role == users.RoleAdmin && p.Role != auth.RoleOwner {
		problem(w, http.StatusForbidden, "Only the owner can do that", "Only the owner can make someone an admin.", "Ask the owner.")
		return
	}
	ctx := r.Context()
	if in.ServerID != 0 && in.ExternalID != "" {
		if _, err := s.DB.Q.GetUserLinkByExternal(ctx, dbgen.GetUserLinkByExternalParams{ServerID: in.ServerID, ExternalID: in.ExternalID}); err == nil {
			problem(w, http.StatusConflict, "Already linked", "That account is already linked to someone here.", "Open their page instead.")
			return
		}
		if m, err := s.DB.Q.GetMediaServer(ctx, in.ServerID); err == nil && in.AuthSource == "" {
			in.AuthSource = m.Kind
		}
	}
	u, err := s.Users.Create(ctx, in, s.Auth.Hash)
	if err != nil {
		s.fail(w, r, "add the user", err)
		return
	}
	if in.ServerID != 0 && in.ExternalID != "" {
		if err := s.Media.SaveLink(ctx, u.ID, in.ServerID, in.ExternalID, in.DisplayName, in.Email, "", false); err != nil {
			s.log.Warn("link new user", "user_id", u.ID, "err", err)
		}
		u, _ = s.Users.Get(ctx, u.ID)
	}
	writeJSON(w, http.StatusCreated, s.householdView(ctx, u))
}

// GetUserOptions implements GET /users/options.
func (s *Server) GetUserOptions(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	ctx := r.Context()
	out := apigen.UserOptions{Country: s.Users.Country(ctx), Certifications: users.Certifications(s.Users.Country(ctx)),
		Profiles: []apigen.NamedProfile{}, ServerUsers: []apigen.ServerUser{}}
	for _, k := range users.AllPerms {
		out.Permissions = append(out.Permissions, struct {
			Key   string `json:"key"`
			Label string `json:"label"`
		}{k, users.PermLabels[k]})
	}
	for _, pg := range users.AllPages {
		out.Pages = append(out.Pages, struct {
			Key   apigen.Page `json:"key"`
			Label string      `json:"label"`
		}{apigen.Page(pg), users.PageLabels[pg]})
	}
	if ps, err := s.DB.Q.ListQualityProfiles(ctx); err == nil {
		for _, p := range ps {
			out.Profiles = append(out.Profiles, apigen.NamedProfile{Id: p.ID, Name: p.Name})
		}
	}
	if su, err := s.Media.ServerUsers(ctx); err == nil {
		for _, u := range su {
			out.ServerUsers = append(out.ServerUsers, apigen.ServerUser{ServerId: u.ServerID, Server: u.Server, ExternalId: u.ExternalID,
				Name: u.Name, Admin: u.Admin, LinkedTo: u.LinkedTo})
		}
	}
	writeJSON(w, http.StatusOK, out)
}

// GetMyAccount implements GET /users/me.
func (s *Server) GetMyAccount(w http.ResponseWriter, r *http.Request) {
	p, ok := requirePerson(w, r)
	if !ok {
		return
	}
	u, err := s.actor(r.Context(), p)
	if err != nil {
		s.fail(w, r, "load your account", err)
		return
	}
	writeJSON(w, http.StatusOK, s.householdView(r.Context(), u))
}

// PatchMyAccount implements PATCH /users/me: members may change their own
// notifications and watchlist sync, nothing else.
func (s *Server) PatchMyAccount(w http.ResponseWriter, r *http.Request) {
	p, ok := requirePerson(w, r)
	if !ok {
		return
	}
	var in users.Patch
	if !decode(w, r, &in) {
		return
	}
	u, err := s.actor(r.Context(), p)
	if err != nil {
		s.fail(w, r, "load your account", err)
		return
	}
	own := users.Patch{Notify: in.Notify, Watchlist: in.Watchlist}
	if p.IsAdmin() {
		own.DisplayName, own.Email = in.DisplayName, in.Email
	} else if in.DisplayName != nil || in.Email != nil || in.Role != nil || in.Permissions != nil || in.Quotas != nil ||
		in.AllowedProfiles != nil || in.AutoApprove != nil || in.MaxCertification != nil || in.Suspended != nil ||
		in.Pages != nil || in.LandingPage != nil {
		problem(w, http.StatusForbidden, "Not available to your account", "You can change your own notifications here; the owner sets the rest.",
			"Ask the owner if you need something else changed.")
		return
	}
	out, err := s.Users.Update(r.Context(), p.Role, u.ID, own)
	if err != nil {
		s.fail(w, r, "save your settings", err)
		return
	}
	writeJSON(w, http.StatusOK, s.householdView(r.Context(), out))
}

// StartPlexLink implements POST /users/me/plex/pin.
func (s *Server) StartPlexLink(w http.ResponseWriter, r *http.Request) {
	p, ok := requirePerson(w, r)
	if !ok {
		return
	}
	u, err := s.actor(r.Context(), p)
	if err != nil {
		s.fail(w, r, "load your account", err)
		return
	}
	f, err := s.Media.StartPin(r.Context(), mediaserver.PurposeLink, u.ID)
	if err != nil {
		s.fail(w, r, "start linking Plex", err)
		return
	}
	writeJSON(w, http.StatusCreated, f)
}

// CheckPlexLink implements GET /users/me/plex/pin/{flow}.
func (s *Server) CheckPlexLink(w http.ResponseWriter, r *http.Request, flow string) {
	p, ok := requirePerson(w, r)
	if !ok {
		return
	}
	u, err := s.actor(r.Context(), p)
	if err != nil {
		s.fail(w, r, "load your account", err)
		return
	}
	f, err := s.Media.CheckPin(r.Context(), flow, mediaserver.PurposeLink, u.ID)
	if err != nil {
		s.fail(w, r, "check the Plex sign-in", err)
		return
	}
	f.Servers = []mediaserver.PlexServerOpt{}
	writeJSON(w, http.StatusOK, f)
}

// FinishPlexLink implements POST /users/me/plex/pin/{flow}.
func (s *Server) FinishPlexLink(w http.ResponseWriter, r *http.Request, flow string) {
	p, ok := requirePerson(w, r)
	if !ok {
		return
	}
	u, err := s.actor(r.Context(), p)
	if err != nil {
		s.fail(w, r, "load your account", err)
		return
	}
	if err := s.Media.LinkPlex(r.Context(), flow, u.ID); err != nil {
		s.fail(w, r, "link Plex", err)
		return
	}
	u, _ = s.Users.Get(r.Context(), u.ID)
	writeJSON(w, http.StatusOK, s.householdView(r.Context(), u))
}

// GetUser implements GET /users/{id}.
func (s *Server) GetUser(w http.ResponseWriter, r *http.Request, id int64) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	u, err := s.Users.Get(r.Context(), id)
	if err != nil {
		s.fail(w, r, "load the user", err)
		return
	}
	writeJSON(w, http.StatusOK, s.householdView(r.Context(), u))
}

// PatchUser implements PATCH /users/{id}.
func (s *Server) PatchUser(w http.ResponseWriter, r *http.Request, id int64) {
	p, ok := requireAdmin(w, r)
	if !ok {
		return
	}
	var in users.Patch
	if !decode(w, r, &in) {
		return
	}
	if target, err := s.DB.Q.GetUser(r.Context(), id); err == nil && target.Role == auth.RoleOwner && p.Role != auth.RoleOwner {
		problem(w, http.StatusForbidden, "Only the owner can do that", "Only the owner can change the owner's account.", "")
		return
	}
	u, err := s.Users.Update(r.Context(), p.Role, id, in)
	if err != nil {
		s.fail(w, r, "save the user", err)
		return
	}
	s.accessChanged()
	writeJSON(w, http.StatusOK, s.householdView(r.Context(), u))
}

// DeleteUser implements DELETE /users/{id}.
func (s *Server) DeleteUser(w http.ResponseWriter, r *http.Request, id int64) {
	p, ok := requireAdmin(w, r)
	if !ok {
		return
	}
	if target, err := s.DB.Q.GetUser(r.Context(), id); err == nil && target.Role == auth.RoleAdmin && p.Role != auth.RoleOwner {
		problem(w, http.StatusForbidden, "Only the owner can do that", "Only the owner can remove an admin.", "")
		return
	}
	if err := s.Users.Delete(r.Context(), id); err != nil {
		s.fail(w, r, "remove the user", err)
		return
	}
	s.accessChanged()
	w.WriteHeader(http.StatusNoContent)
}

// mayChangeLinks refuses linking or unlinking accounts on the owner, or on
// an admin other than the caller, unless the caller is the owner: a linked
// account signs in as that person, so an admin who linked their own
// Jellyfin account to the owner signed in as the owner (item 130, R6-2).
func (s *Server) mayChangeLinks(w http.ResponseWriter, r *http.Request, p auth.Principal, id int64) bool {
	if p.Role == auth.RoleOwner && p.Via != "apikey" {
		return true
	}
	target, err := s.DB.Q.GetUser(r.Context(), id)
	if err != nil {
		return true // the handler says what's missing
	}
	if target.Role == auth.RoleOwner || (target.Role == auth.RoleAdmin && (target.ID != p.UserID || p.Via == "apikey")) {
		problem(w, http.StatusForbidden, "Only the owner can do that",
			"A linked account signs in as that person, so only the owner links or unlinks accounts on the owner and on admins.", "Ask the owner.")
		return false
	}
	return true
}

// LinkUser implements POST /users/{id}/links.
func (s *Server) LinkUser(w http.ResponseWriter, r *http.Request, id int64) {
	p, ok := requireAdminPerson(w, r, keyPersonDetail, "Sign in as the owner or an admin to link their account.")
	if !ok || !s.mayChangeLinks(w, r, p, id) {
		return
	}
	var in struct {
		ServerID   int64  `json:"serverId"`
		ExternalID string `json:"externalId"`
	}
	if !decode(w, r, &in) {
		return
	}
	ctx := r.Context()
	if l, err := s.DB.Q.GetUserLinkByExternal(ctx, dbgen.GetUserLinkByExternalParams{ServerID: in.ServerID, ExternalID: in.ExternalID}); err == nil && l.UserID != id {
		problem(w, http.StatusConflict, "Already linked", "That account is linked to someone else.", "Unlink it there first.")
		return
	}
	name := ""
	if su, err := s.Media.ServerUsers(ctx); err == nil {
		for _, x := range su {
			if x.ServerID == in.ServerID && x.ExternalID == in.ExternalID {
				name = x.Name
			}
		}
	}
	if name == "" {
		problem(w, http.StatusUnprocessableEntity, "Unknown account", "That server doesn't list that account.", "Pick one from the list.")
		return
	}
	if err := s.Media.SaveLink(ctx, id, in.ServerID, in.ExternalID, name, "", "", false); err != nil {
		s.fail(w, r, "link the account", err)
		return
	}
	u, err := s.Users.Get(ctx, id)
	if err != nil {
		s.fail(w, r, "load the user", err)
		return
	}
	writeJSON(w, http.StatusOK, s.householdView(ctx, u))
}

// UnlinkUser implements DELETE /users/{id}/links/{serverId}.
func (s *Server) UnlinkUser(w http.ResponseWriter, r *http.Request, id int64, serverID int64) {
	p, ok := requireAdmin(w, r)
	if !ok || !s.mayChangeLinks(w, r, p, id) {
		return
	}
	if err := s.Media.Unlink(r.Context(), id, serverID); err != nil {
		s.fail(w, r, "unlink the account", err)
		return
	}
	u, err := s.Users.Get(r.Context(), id)
	if err != nil {
		s.fail(w, r, "load the user", err)
		return
	}
	writeJSON(w, http.StatusOK, s.householdView(r.Context(), u))
}

// --- requests ---

func (s *Server) requestActor(w http.ResponseWriter, r *http.Request) (users.User, bool) {
	p, ok := requireUser(w, r)
	if !ok {
		return users.User{}, false
	}
	u, err := s.actor(r.Context(), p)
	if err != nil {
		s.fail(w, r, "load your account", err)
		return users.User{}, false
	}
	return u, true
}

// ListRequests implements GET /requests.
func (s *Server) ListRequests(w http.ResponseWriter, r *http.Request, params apigen.ListRequestsParams) {
	u, ok := s.requestActorFor(w, r, users.PageRequests)
	if !ok {
		return
	}
	f := requests.Filter{}
	if params.Group != nil && *params.Group != "all" {
		f.Group = string(*params.Group)
	}
	if params.UserId != nil {
		f.UserID = *params.UserId
	}
	list, err := s.Requests.List(r.Context(), u, f)
	if err != nil {
		s.fail(w, r, "list requests", err)
		return
	}
	var counts requests.Counts
	if u.IsAdmin() || u.Can(users.PermSeeOthers) {
		counts, _ = s.Requests.CountAll(r.Context())
	} else {
		mine, _ := s.Requests.List(r.Context(), u, requests.Filter{})
		for _, v := range mine {
			counts.Total++
			switch v.Status {
			case requests.Pending:
				counts.Pending++
			case requests.Available:
				counts.Available++
			case requests.Declined:
				counts.Declined++
			case requests.Failed:
				counts.Failed++
			default:
				counts.InProgress++
			}
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"requests": s.withFlights(r.Context(), u, list), "counts": counts})
}

// requestWithFlight is a request and where it stands, as the harbour
// board shows it (v0.3.3).
type requestWithFlight struct {
	requests.View
	Flight *apigen.Flight `json:"flight,omitempty"`
}

// withFlights gives each request its Flight. Only owners and admins get a
// download's client, indexer, score and release name (flightOf).
func (s *Server) withFlights(ctx context.Context, u users.User, list []requests.View) []requestWithFlight {
	out := make([]requestWithFlight, 0, len(list))
	var byTitle map[string]downloads.QueueItem
	if s.Downloads != nil {
		if q, err := s.Downloads.Queue(ctx); err == nil {
			byTitle = queueByTitle(q)
		}
	}
	for _, v := range list {
		href := ""
		if (v.Kind == "film" || v.Kind == "series") && v.TMDbID > 0 &&
			(u.CanSee(users.PageDiscover) || u.CanSee(kindPage(v.Kind))) {
			href = titleHref(v.Kind, v.TMDbID)
		}
		out = append(out, requestWithFlight{View: v, Flight: requestFlight(v, byTitle, u.IsAdmin(), href)})
	}
	return out
}

// CreateRequest implements POST /requests.
func (s *Server) CreateRequest(w http.ResponseWriter, r *http.Request) {
	u, ok := s.requestActorFor(w, r, users.PageDiscover, users.PageRequests)
	if !ok {
		return
	}
	var in requests.NewRequest
	if !decode(w, r, &in) {
		return
	}
	if in.Source == "watchlist" || in.Source == "seerr" {
		in.Source = "web"
	}
	res, err := s.Requests.Create(r.Context(), u, in)
	if err != nil {
		var qe *requests.QuotaError
		if errors.As(err, &qe) {
			kind := map[string]string{"film": "films", "series": "series"}[qe.Kind]
			reset := qe.ResetsAt.In(s.loc()).Format("Monday 2 January")
			detail := fmt.Sprintf("That was your last %s request for now (%d allowed).", strings.TrimSuffix(kind, "s"), qe.Limit)
			if qe.Limit == 0 {
				detail = "Your account can't ask for " + kind + " right now."
			}
			problem(w, http.StatusTooManyRequests, "Quota used up", detail, "You can ask again on "+reset+".")
			return
		}
		s.fail(w, r, "ask for it", err)
		return
	}
	writeJSON(w, http.StatusCreated, res)
}

// SearchToAsk implements GET /requests/search.
func (s *Server) SearchToAsk(w http.ResponseWriter, r *http.Request, params apigen.SearchToAskParams) {
	u, ok := s.requestActorFor(w, r, users.PageDiscover, users.PageRequests)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()
	res, err := s.Requests.Search(ctx, u, params.Term)
	if err != nil {
		s.fail(w, r, "search", err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// GetRequest implements GET /requests/{id}.
func (s *Server) GetRequest(w http.ResponseWriter, r *http.Request, id int64) {
	u, ok := s.requestActorFor(w, r, users.PageDiscover, users.PageRequests)
	if !ok {
		return
	}
	v, err := s.Requests.Get(r.Context(), u, id)
	if err != nil {
		s.fail(w, r, "load the request", err)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

// WithdrawRequest implements DELETE /requests/{id}.
func (s *Server) WithdrawRequest(w http.ResponseWriter, r *http.Request, id int64) {
	u, ok := s.requestActorFor(w, r, users.PageDiscover, users.PageRequests)
	if !ok {
		return
	}
	if err := s.Requests.Withdraw(r.Context(), u, id); err != nil {
		s.fail(w, r, "withdraw the request", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type decideInput struct {
	ProfileID int64  `json:"profileId"`
	Note      string `json:"note"`
	// Approve with… (v0.3.2): the same choices as Add with….
	requests.Options
}

func decodeOptional(w http.ResponseWriter, r *http.Request, dst any) bool {
	if r.ContentLength == 0 {
		return true
	}
	return decode(w, r, dst)
}

// ApproveRequest implements POST /requests/{id}/approve.
func (s *Server) ApproveRequest(w http.ResponseWriter, r *http.Request, id int64) {
	u, ok := s.requestDecider(w, r, "approve")
	if !ok {
		return
	}
	var in decideInput
	if !decodeOptional(w, r, &in) {
		return
	}
	v, err := s.Requests.Approve(r.Context(), u, id, in.ProfileID, in.Note, in.Options)
	if err != nil {
		s.fail(w, r, "approve the request", err)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

// DeclineRequest implements POST /requests/{id}/decline.
func (s *Server) DeclineRequest(w http.ResponseWriter, r *http.Request, id int64) {
	u, ok := s.requestDecider(w, r, "decline")
	if !ok {
		return
	}
	var in decideInput
	if !decodeOptional(w, r, &in) {
		return
	}
	v, err := s.Requests.Decline(r.Context(), u, id, in.Note)
	if err != nil {
		s.fail(w, r, "decline the request", err)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

// UndoRequest implements POST /requests/{id}/undo.
func (s *Server) UndoRequest(w http.ResponseWriter, r *http.Request, id int64) {
	u, ok := s.requestDecider(w, r, "undo")
	if !ok {
		return
	}
	v, err := s.Requests.Undo(r.Context(), u, id)
	if err != nil {
		s.fail(w, r, "undo the decision", err)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

var _ = sql.ErrNoRows

// filterSeriesRows drops series a kids filter hides.
func (s *Server) filterSeriesRows(ctx context.Context, vf users.Filter, rows []apigen.SeriesRow) []apigen.SeriesRow {
	if vf.Unlimited() {
		return rows
	}
	out := []apigen.SeriesRow{}
	for _, r := range rows {
		if sr, err := s.DB.Q.GetSeries(ctx, r.Id); err == nil && vf.Allows(sr.Certification) {
			out = append(out, r)
		}
	}
	return out
}

// itemAllowed reports whether a kids filter shows a library item.
func (s *Server) itemAllowed(ctx context.Context, vf users.Filter, kind string, id int64) bool {
	if vf.Unlimited() {
		return true
	}
	switch kind {
	case "film":
		f, err := s.DB.Q.GetFilm(ctx, id)
		return err == nil && vf.Allows(f.Certification)
	case "series", "episode":
		sr, err := s.DB.Q.GetSeries(ctx, id)
		return err == nil && vf.Allows(sr.Certification)
	}
	return false
}

// viewerForecast strips what members don't see (storm warnings and
// advisories) and, for kids, titles above their limit.
func (s *Server) viewerForecast(ctx context.Context, p auth.Principal, fc *forecast.Forecast) {
	vf := s.viewFilter(ctx, p)
	fc.Warnings, fc.Advisories = []forecast.Warning{}, []forecast.Advisory{}
	keep := func(items []forecast.Item) []forecast.Item {
		out := []forecast.Item{}
		for _, it := range items {
			kind := it.Kind
			if kind == "episode" {
				kind = "series"
			}
			if !s.itemAllowed(ctx, vf, kind, it.ItemID) {
				continue
			}
			if it.State == "warning" || it.State == "fixed" {
				it.State, it.Tag, it.WarningID = "waiting", "", 0
			}
			out = append(out, it)
		}
		return out
	}
	for i := range fc.Days {
		fc.Days[i].Series, fc.Days[i].Films, fc.Days[i].Music = keep(fc.Days[i].Series), keep(fc.Days[i].Films), keep(fc.Days[i].Music)
		fc.Days[i].Warnings = 0
	}
}

// readyFor is how long an arrived request counts as "ready" on a member's Requests tab.
const readyFor = 72 * time.Hour

// householdCounts adjusts the sidebar counts: requests waiting on the
// owner (admins) or the member's own requests that are ready for them,
// nothing about indexers, the queue or system health for members, and
// only titles within the limit for kids.
func (s *Server) householdCounts(ctx context.Context, p auth.Principal, out *apigen.ShellSummary) {
	if s.Requests != nil {
		if p.IsAdmin() {
			if c, err := s.Requests.CountAll(ctx); err == nil {
				out.Counts.Requests = c.Pending
			}
		} else if u, err := s.actor(ctx, p); err == nil {
			// v0.3.3 (the design review): a member's Requests tab speaks only
			// when something of theirs is ready: arrived in the last three days.
			since := s.Clock.Now().Add(-readyFor).UnixMilli()
			if mine, err := s.Requests.List(ctx, u, requests.Filter{UserID: u.ID, Group: "available"}); err == nil {
				for _, v := range mine {
					if v.User.ID == u.ID && max(v.AvailableAt, v.DecidedAt) >= since {
						out.Counts.Requests++
					}
				}
			}
		}
	}
	if p.IsAdmin() {
		return
	}
	out.Counts.IndexersUp, out.Counts.IndexersTotal, out.Counts.Activity, out.Counts.SystemIssues = 0, 0, 0, 0
	out.Counts.NeedsYou = 0
	out.Counts.IndexersResting, out.Counts.IndexersFailing = nil, nil
	out.ThroughputBps = 0
	// No counts for pages the member can't open (F7).
	defer func() {
		if !s.canSee(ctx, p, users.PageFilms) {
			out.Counts.Films = 0
		}
		if !s.canSee(ctx, p, users.PageSeries) {
			out.Counts.Series = 0
		}
		if !s.canSee(ctx, p, users.PageMusic) {
			out.Counts.Artists = 0
		}
		if !s.canSee(ctx, p, users.PageForecast) {
			out.Counts.Forecast = 0
		}
	}()
	vf := s.viewFilter(ctx, p)
	if vf.Unlimited() {
		return
	}
	if _, total, err := s.Films.Page(ctx, library.PageQuery{Limit: 1, Now: s.Clock.Now().UnixMilli(), CertFilter: true,
		Certs: users.AllowedCerts(vf.Country, vf.Limit)}); err == nil {
		out.Counts.Films = total
	}
	if all, err := s.DB.Q.ListAllSeries(ctx); err == nil {
		n := 0
		for _, sr := range all {
			if vf.Allows(sr.Certification) {
				n++
			}
		}
		out.Counts.Series = n
	}
}
