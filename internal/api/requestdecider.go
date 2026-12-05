package api

import (
	"net/http"

	"github.com/stayarrwhile/stayarrwhile/internal/users"
)

// requestDecider is requestActorFor the requests page, for deciding other
// people's requests: the permission is checked before the body is read, as
// every access check is (the permission matrix, F35 stage 2). The requests
// service checks it again.
func (s *Server) requestDecider(w http.ResponseWriter, r *http.Request, verb string) (users.User, bool) {
	u, ok := s.requestActorFor(w, r, users.PageRequests)
	if !ok {
		return u, false
	}
	if !u.IsAdmin() && !u.Can(users.PermManage) {
		problem(w, http.StatusForbidden, "Not available to your account",
			"Only the owner, admins and accounts allowed to approve other people’s requests can "+verb+" them.", "Ask the owner.")
		return u, false
	}
	return u, true
}
