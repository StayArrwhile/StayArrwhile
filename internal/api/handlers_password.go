package api

import (
	"errors"
	"net/http"

	apigen "github.com/stayarrwhile/stayarrwhile/internal/api/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/auth"
)

// Passwords (field notes item 130, R6-7): reset-owner, setup and the
// sign-in page all promised a way to change or reset one.

// ChangePassword implements POST /auth/password: your own, with the
// current one.
func (s *Server) ChangePassword(w http.ResponseWriter, r *http.Request) {
	p, ok := requirePerson(w, r)
	if !ok {
		return
	}
	var in apigen.PasswordChange
	if !decode(w, r, &in) {
		return
	}
	tok := ""
	if c, err := r.Cookie(CookieName); err == nil {
		tok = c.Value
	}
	err := s.Auth.ChangePassword(r.Context(), p.UserID, tok, in.CurrentPassword, in.NewPassword, s.clientIP(r))
	switch {
	case err == nil:
		s.accessChanged() // your other sessions ended: their streams too
		w.WriteHeader(http.StatusNoContent)
	case errors.Is(err, auth.ErrNoPassword):
		problem(w, http.StatusConflict, "No password here", "You sign in with Jellyfin or Plex, so there's no StayArrwhile password to change.",
			"Change it on your media server.")
	default:
		if !errorFor(w, err, s.loc()) {
			s.serverError(w, r, "change your password", err)
		}
	}
}

// SetUserPassword implements POST /users/{id}/password: the owner or an
// admin, signed in, sets a new one for someone who forgot theirs (never
// the API key, which would then know it). Only the owner sets an admin's;
// the owner's own, and your own, change in Your account, which asks for
// the current one.
func (s *Server) SetUserPassword(w http.ResponseWriter, r *http.Request, id int64) {
	p, ok := requireAdminPerson(w, r, keyPersonDetail, "Sign in as the owner or an admin to set their password.")
	if !ok {
		return
	}
	var in apigen.SetUserPasswordJSONRequestBody
	if !decode(w, r, &in) {
		return
	}
	target, err := s.DB.Q.GetUser(r.Context(), id)
	if err != nil {
		problem(w, http.StatusNotFound, "No such person", "That account doesn't exist any more.", "Go back to People.")
		return
	}
	switch {
	case target.ID == p.UserID:
		problem(w, http.StatusForbidden, "Change your own in Your account", "Your own password changes in Your account, which asks for the current one.", "")
		return
	case target.Role == auth.RoleOwner:
		problem(w, http.StatusForbidden, "Only the owner can do that", "The owner changes their own password in Your account, or with reset-owner on the box.", "")
		return
	case target.Role == auth.RoleAdmin && p.Role != auth.RoleOwner:
		problem(w, http.StatusForbidden, "Only the owner can do that", "Only the owner sets an admin's password.", "Ask the owner.")
		return
	}
	err = s.Auth.SetPassword(r.Context(), id, in.Password)
	switch {
	case err == nil:
		s.log.Warn("password set for someone else", "user_id", id, "by", p.Name, "ip", s.clientIP(r))
		s.accessChanged() // their sessions ended: their streams too
		w.WriteHeader(http.StatusNoContent)
	case errors.Is(err, auth.ErrNoPassword):
		problem(w, http.StatusConflict, "No password here", target.DisplayName+" signs in with Jellyfin or Plex, so there's no StayArrwhile password to set.",
			"They change it on the media server.")
	default:
		if !errorFor(w, err, s.loc()) {
			s.serverError(w, r, "set the password", err)
		}
	}
}
