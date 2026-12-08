package api

import (
	"context"
	"net/http"
	"reflect"
	"strings"

	"github.com/stayarrwhile/stayarrwhile/internal/auth"
	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/mediaserver"
	"github.com/stayarrwhile/stayarrwhile/internal/settings"
)

// The API key acts as an admin but is no one's account, and other apps and
// scripts keep copies of it. So it never becomes, makes or brings back a
// signed-in person, and never changes who is trusted or how people sign in:
//
//   - Adding someone, setting someone's password, linking someone's media
//     server account, and the importer (which brings people in) are a
//     signed-in person's alone (requireAdminPerson, keyPersonDetail), as are
//     connecting and disconnecting a media server.
//   - Suspending an admin or lifting an admin's suspension is the owner's
//     alone, as making or unmaking an admin is (users.Update).
//   - Who is trusted (the reverse-proxy switch, the trusted proxies, the
//     public address the browser's changes are checked against, the address
//     and port StayArrwhile listens on) and how people sign in (the sign-in
//     methods, household sign-in, the media servers people sign in through)
//     refuse it when a save changes them. Saved as they are in effect, they
//     stay open to it, so a script that sends the whole form back keeps
//     working, and so does every other setting.

const (
	keyTrustDetail  = "Who is trusted and how people sign in change only when you're signed in, never with an API key."
	keyPersonDetail = "An API key isn't anyone's account, so it doesn't add people, set their passwords, link their accounts or run an import, which brings people in."
)

// keyMayNotChangeTrust writes the API key's 403 and returns true when the
// caller is the API key and the save changes who is trusted or how people
// sign in; where says where a signed-in person makes the change instead.
func keyMayNotChangeTrust(w http.ResponseWriter, p auth.Principal, changes bool, where string) bool {
	if p.Via != "apikey" || !changes {
		return false
	}
	problem(w, http.StatusForbidden, "Not with an API key", keyTrustDetail,
		"Sign in as the owner or an admin, then change it in "+where+".")
	return true
}

// generalTrustChanges reports whether saving next changes Settings ·
// General's Security group, the public address, or the address or port
// StayArrwhile listens on. It compares General in effect now, as Settings
// shows it (until General is first saved, the address and port are the
// ones StayArrwhile listens on), with next as SaveGeneral would store it and
// as it would then be in effect. The Security group is compared whole, so a
// field added to it later is covered without a change here. Unread, they
// count as changed.
func (s *Server) generalTrustChanges(ctx context.Context, next settings.General) bool {
	cur, err := s.Settings.General(ctx)
	if err != nil {
		return true
	}
	savedAt, err := s.generalSavedAt(ctx)
	if err != nil {
		return true
	}
	was, _ := s.generalInEffect(cur, savedAt > 0)
	will, _ := s.generalInEffect(next.Tidied(), true)
	a, b := was.Tidied(), will.Tidied()
	return !reflect.DeepEqual(a.Security, b.Security) || a.Server.PublicURL != b.Server.PublicURL ||
		a.Server.Bind != b.Server.Bind || a.Server.Port != b.Server.Port
}

// mediaServerSignInChanges reports whether a patch changes how people sign
// in through a connected media server: its sign-in switch, the connection
// switched on or off (the owner signs in through a Plex server they
// connected even with its sign-in off), or a new address (a Jellyfin
// server checks its users' passwords there).
func mediaServerSignInChanges(m dbgen.MediaServer, in mediaserver.Patch) bool {
	if in.URL != nil && strings.TrimRight(strings.TrimSpace(*in.URL), "/") != m.Url {
		return true
	}
	return (in.SignIn != nil && *in.SignIn != (m.SignIn == 1)) || (in.Enabled != nil && *in.Enabled != (m.Enabled == 1))
}
