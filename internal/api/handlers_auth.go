package api

import (
	"net/http"
	"time"

	apigen "github.com/stayarrwhile/stayarrwhile/internal/api/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/users"
)

func (s *Server) loc() *time.Location {
	if s.cfg.Location != nil {
		return s.cfg.Location
	}
	return time.UTC
}

// Login implements POST /auth/login.
func (s *Server) Login(w http.ResponseWriter, r *http.Request) {
	var in apigen.LoginInput
	if !decode(w, r, &in) {
		return
	}
	tok, u, err := s.Auth.Login(r.Context(), in.Username, in.Password, s.clientIP(r), r.UserAgent())
	if err != nil {
		if !errorFor(w, err, s.loc()) {
			s.serverError(w, r, "sign you in", err)
		}
		return
	}
	s.setSessionCookie(w, r, tok)
	writeJSON(w, http.StatusOK, meFrom(u, "session"))
}

// Logout implements POST /auth/logout.
func (s *Server) Logout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(CookieName); err == nil && c.Value != "" {
		if err := s.Auth.Logout(r.Context(), c.Value); err != nil {
			s.serverError(w, r, "sign you out", err)
			return
		}
	}
	s.clearSessionCookie(w, r)
	s.accessChanged() // this session's open streams end
	w.WriteHeader(http.StatusNoContent)
}

// GetMe implements GET /auth/me.
func (s *Server) GetMe(w http.ResponseWriter, r *http.Request) {
	p, ok := requireUser(w, r)
	if !ok {
		return
	}
	if p.Via == "apikey" {
		all := make([]apigen.Page, 0, len(users.AllPages))
		for _, pg := range users.AllPages {
			all = append(all, apigen.Page(pg))
		}
		writeJSON(w, http.StatusOK, apigen.Me{Id: 0, Username: "apikey", DisplayName: p.Name, Role: apigen.Role(p.Role), Via: apigen.MeViaApikey,
			Pages: all, LandingPage: apigen.Page(users.PageOverview)})
		return
	}
	u, err := s.Auth.User(r.Context(), p.UserID)
	if err != nil {
		s.serverError(w, r, "load your account", err)
		return
	}
	writeJSON(w, http.StatusOK, meFrom(u, p.Via))
}

// tz is the IANA time-zone name the UI formats times in.
func (s *Server) tz() string {
	if s.cfg.TimeZone == "" {
		return "UTC"
	}
	return s.cfg.TimeZone
}
