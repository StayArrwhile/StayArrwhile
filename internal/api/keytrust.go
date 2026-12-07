package api

import (
	"net/http"
	"reflect"
	"strings"

	"github.com/stayarrwhile/stayarrwhile/internal/auth"
	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/mediaserver"
	"github.com/stayarrwhile/stayarrwhile/internal/proxytrust"
	"github.com/stayarrwhile/stayarrwhile/internal/settings"
)

// Who is trusted and how people sign in change only from a signed-in
// person's session. The API key acts as an admin, so it keeps every other
// setting; it can't change who is trusted (the reverse-proxy switch, the
// trusted proxies, the public address the browser's changes are checked
// against, the address StayArrwhile listens on) or how people sign in (the
// sign-in methods, household sign-in, the media servers people sign in
// through). Saving those as they are stays open to it, so a script that
// sends the whole form back keeps working. Connecting or disconnecting a
// media server is a signed-in person's alone (requireAdminPerson).

const keyTrustDetail = "Who is trusted and how people sign in change only when you're signed in, never with an API key."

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

// generalTrustChanges reports whether saving next over cur changes
// Settings · General's Security group, the public address or the listening
// address. The Security group is compared whole, so a field added to it
// later is covered without a change here.
func generalTrustChanges(cur, next settings.General) bool {
	a, b := cur.Security, next.Security
	a.TrustedProxies, b.TrustedProxies = proxytrust.Tidy(a.TrustedProxies), proxytrust.Tidy(b.TrustedProxies)
	if !reflect.DeepEqual(a, b) {
		return true
	}
	tidyURL := func(s string) string { return strings.TrimRight(strings.TrimSpace(s), "/") }
	return tidyURL(cur.Server.PublicURL) != tidyURL(next.Server.PublicURL) ||
		strings.TrimSpace(cur.Server.Bind) != strings.TrimSpace(next.Server.Bind)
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
