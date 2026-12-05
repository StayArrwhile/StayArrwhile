package app_test

import (
	"fmt"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

// Field notes item 130 (audit R6): the owner's account and the backups,
// which hold every password and key, stay the owner's alone.

func backupNow(t *testing.T, c *client) {
	t.Helper()
	var job struct{ ID int64 }
	expect(t, c.do("POST", "/api/v1/system/backups", nil, &job), http.StatusAccepted)
	waitFor(t, "the manual backup", 20*time.Second, func() bool {
		var j map[string]any
		c.do("GET", "/api/v1/system/jobs/"+jsonNum(float64(job.ID)), nil, &j)
		return j["status"] == "done"
	})
}

// invite adds someone with a local password and signs them in.
func invite(t *testing.T, h *harness, owner *client, name, role string) (*client, int64) {
	t.Helper()
	var u map[string]any
	user := strings.ToLower(name)
	expect(t, owner.do("POST", "/api/v1/users", map[string]any{"displayName": name, "username": user, "email": user + "@home.lan",
		"role": role, "password": "a long local password " + user}, &u), http.StatusCreated)
	c := h.client()
	expect(t, c.do("POST", "/api/v1/auth/login", map[string]any{"username": user, "password": "a long local password " + user}, nil), http.StatusOK)
	return c, int64(u["id"].(float64))
}

// R6-1: an admin can reveal the API key (Settings · General, or the
// calendar feed's address), so the key acts as an admin, never as the
// owner, and is no one's account.
func TestTheAPIKeyNeverActsAsTheOwner(t *testing.T) {
	h := boot(t, t.TempDir())
	c := h.client()
	createOwner(t, c)
	backupNow(t, c)
	var list struct {
		CanRestore bool
		Items      []struct{ Name, Kind string }
	}
	expect(t, c.do("GET", "/api/v1/system/backups", nil, &list), http.StatusOK)
	name := list.Items[0].Name
	ada, adaID := invite(t, h, c, "Ada", "admin")
	_, boID := invite(t, h, c, "Bo", "admin")

	var secret struct{ Key string }
	expect(t, ada.do("POST", "/api/v1/settings/apikey/reveal", nil, &secret), http.StatusOK)
	var feed map[string]string
	expect(t, ada.do("GET", "/api/v1/forecast/feed", nil, &feed), http.StatusOK)
	if !strings.Contains(feed["url"], secret.Key) {
		t.Fatalf("feed = %v", feed)
	}
	// The owner demotes Ada; she kept the key.
	expect(t, c.do("PATCH", fmt.Sprintf("/api/v1/users/%d", adaID), map[string]any{"role": "member"}, nil), http.StatusOK)

	tool := h.client()
	tool.key = secret.Key
	// What an admin may do, the key still does: integrations keep working.
	expect(t, tool.do("GET", "/api/v1/system/status", nil, nil), http.StatusOK)
	expect(t, tool.do("GET", "/api/v1/system/backups", nil, &list), http.StatusOK)
	if list.CanRestore {
		t.Fatal("the key was told it can restore")
	}
	// What only the owner may do, it doesn't.
	expect(t, tool.do("GET", "/api/v1/system/backups/"+name+"/download", nil, nil), http.StatusForbidden)
	expect(t, tool.do("POST", "/api/v1/system/backups/"+name+"/restore", map[string]string{"confirm": name}, nil), http.StatusForbidden)
	expect(t, tool.do("DELETE", "/api/v1/system/backups/"+name, nil, nil), http.StatusForbidden)
	expect(t, tool.do("PATCH", fmt.Sprintf("/api/v1/users/%d", boID), map[string]any{"role": "member"}, nil), http.StatusForbidden)
	expect(t, tool.do("DELETE", fmt.Sprintf("/api/v1/users/%d", boID), nil, nil), http.StatusForbidden)
	expect(t, tool.do("POST", "/api/v1/users", map[string]any{"displayName": "Cy", "username": "cy", "email": "cy@home.lan",
		"role": "admin", "password": "a long local password cy"}, nil), http.StatusForbidden)
	var me map[string]any
	expect(t, tool.do("GET", "/api/v1/auth/me", nil, &me), http.StatusOK)
	if me["role"] == "owner" {
		t.Fatalf("/auth/me with the key = %v", me)
	}
	// The key is no one's account: the owner's own settings and Plex link
	// aren't reachable with it.
	expect(t, tool.do("GET", "/api/v1/users/me", nil, nil), http.StatusForbidden)
	expect(t, tool.do("PATCH", "/api/v1/users/me", map[string]any{"watchlist": map[string]any{"enabled": false}}, nil), http.StatusForbidden)
	expect(t, tool.do("POST", "/api/v1/users/me/plex/pin", nil, nil), http.StatusForbidden)
	expect(t, tool.do("GET", "/api/v1/users/me/plex/pin/x", nil, nil), http.StatusForbidden)
	expect(t, tool.do("POST", "/api/v1/users/me/plex/pin/x", nil, nil), http.StatusForbidden)
	// Nor through Connect Plex, which links the approving Plex account to
	// whoever connects (item 159 A-1: with the key that was the owner, and
	// signing in with Plex then made its holder the owner).
	expect(t, tool.do("POST", "/api/v1/mediaservers/plex/pin", nil, nil), http.StatusForbidden)
	expect(t, tool.do("GET", "/api/v1/mediaservers/plex/pin/x", nil, nil), http.StatusForbidden)
	expect(t, tool.do("POST", "/api/v1/mediaservers/plex/connect", map[string]any{"flowId": "x", "machineId": "y"}, nil), http.StatusForbidden)

	// The owner's own session still does all of it.
	expect(t, c.do("PATCH", fmt.Sprintf("/api/v1/users/%d", boID), map[string]any{"role": "member"}, nil), http.StatusOK)
	expect(t, c.do("GET", "/api/v1/system/backups/"+name+"/download", nil, nil), http.StatusOK)
}

func jfUserID(hw *householdWorld, name string) string {
	for _, x := range hw.jf.Users {
		if x.Name == name {
			return x.ID
		}
	}
	return ""
}

// R6-2: an admin unlinked their own Jellyfin account, linked it to the
// owner and signed in with it as the owner. Only the owner links or
// unlinks accounts on the owner or on another admin.
func TestOnlyTheOwnerLinksAccountsToTheOwnerOrAdmins(t *testing.T) {
	hw := newHouseholdWorld(t)
	setSignIn(t, hw.c, "local+media")
	ada, adaID := hw.member(t, "Ada", "admin", "mia")
	_, boID := invite(t, hw.h, hw.c, "Bo", "admin")
	_, kitID := invite(t, hw.h, hw.c, "Kit", "member")
	var me map[string]any
	expect(t, hw.c.do("GET", "/api/v1/users/me", nil, &me), http.StatusOK)
	ownerID := int64(me["id"].(float64))
	expect(t, hw.c.do("POST", fmt.Sprintf("/api/v1/users/%d/links", ownerID), map[string]any{"serverId": hw.jfID, "externalId": jfUserID(hw, "h")}, nil), http.StatusOK)

	// Ada may manage her own link.
	expect(t, ada.do("DELETE", fmt.Sprintf("/api/v1/users/%d/links/%d", adaID, hw.jfID), nil, nil), http.StatusOK)
	// Not the owner's, nor another admin's.
	expect(t, ada.do("POST", fmt.Sprintf("/api/v1/users/%d/links", ownerID), map[string]any{"serverId": hw.jfID, "externalId": jfUserID(hw, "mia")}, nil), http.StatusForbidden)
	expect(t, ada.do("DELETE", fmt.Sprintf("/api/v1/users/%d/links/%d", ownerID, hw.jfID), nil, nil), http.StatusForbidden)
	expect(t, ada.do("POST", fmt.Sprintf("/api/v1/users/%d/links", boID), map[string]any{"serverId": hw.jfID, "externalId": jfUserID(hw, "mia")}, nil), http.StatusForbidden)
	anon := hw.h.client()
	// With household sign-in on, mia gets an account of her own, never the owner's.
	anon.do("POST", "/api/v1/auth/jellyfin", map[string]any{"username": "mia", "password": "mia-jellyfin-pass"}, nil)
	var who map[string]any
	if anon.do("GET", "/api/v1/users/me", nil, &who); who["role"] == "owner" {
		t.Fatalf("an admin's Jellyfin account signed in as the owner: %v", who)
	}
	// The owner's link is untouched, and the owner still signs in with it.
	owner := hw.h.client()
	expect(t, owner.do("POST", "/api/v1/auth/jellyfin", map[string]any{"username": "h", "password": "h-jellyfin-pass"}, nil), http.StatusOK)
	// Admins still link members, and themselves.
	expect(t, ada.do("POST", fmt.Sprintf("/api/v1/users/%d/links", kitID), map[string]any{"serverId": hw.jfID, "externalId": jfUserID(hw, "theo")}, nil), http.StatusOK)
	expect(t, ada.do("POST", fmt.Sprintf("/api/v1/users/%d/links", adaID), map[string]any{"serverId": hw.jfID, "externalId": jfUserID(hw, "sam")}, nil), http.StatusOK)
	// And the owner links another admin.
	expect(t, hw.c.do("DELETE", fmt.Sprintf("/api/v1/users/%d/links/%d", adaID, hw.jfID), nil, nil), http.StatusOK)
	expect(t, hw.c.do("POST", fmt.Sprintf("/api/v1/users/%d/links", boID), map[string]any{"serverId": hw.jfID, "externalId": jfUserID(hw, "sam")}, nil), http.StatusOK)
}

// R6-5: through System settings an admin lowered backups-to-keep, deleting
// the owner's backups, and sent full backups (the database and secret.key)
// to a folder of their choosing. Only the owner changes those.
func TestOnlyTheOwnerChangesWhereAndHowManyBackupsGo(t *testing.T) {
	h := boot(t, t.TempDir())
	c := h.client()
	createOwner(t, c)
	backupNow(t, c)
	ada, _ := invite(t, h, c, "Ada", "admin")
	var cur map[string]any
	expect(t, ada.do("GET", "/api/v1/system/settings", nil, &cur), http.StatusOK)
	with := func(k string, v any) map[string]any {
		out := map[string]any{}
		for kk, vv := range cur {
			out[kk] = vv
		}
		out[k] = v
		return out
	}
	out := t.TempDir()
	expect(t, ada.do("PUT", "/api/v1/system/settings", with("backupKeep", 1), nil), http.StatusForbidden)
	expect(t, ada.do("PUT", "/api/v1/system/settings", with("offsiteKeep", 1), nil), http.StatusForbidden)
	expect(t, ada.do("PUT", "/api/v1/system/settings", with("offsiteDir", out), nil), http.StatusForbidden)
	expect(t, ada.do("PUT", "/api/v1/system/settings", with("offsiteMode", "automatic"), nil), http.StatusForbidden)
	// Admins still change the rest, sending the backup fields as they are.
	expect(t, ada.do("PUT", "/api/v1/system/settings", with("backgroundWork", "normal"), nil), http.StatusOK)
	// The owner changes them.
	expect(t, c.do("PUT", "/api/v1/system/settings", with("backupKeep", 3), nil), http.StatusOK)
	backupNow(t, ada)
	if ents, _ := os.ReadDir(out); len(ents) > 0 {
		t.Fatalf("a backup went to the admin's folder: %v", ents)
	}
}

// R6-7: reset-owner, setup and the sign-in page promised a way to change a
// password, and an owner's reset for someone who forgot theirs; neither
// existed.
func TestPasswordsChangeAndAreSetByTheOwnerOrAnAdmin(t *testing.T) {
	h := boot(t, t.TempDir())
	c := h.client()
	createOwner(t, c)
	elsewhere := h.client()
	expect(t, elsewhere.do("POST", "/api/v1/auth/login", map[string]any{"username": "owner", "password": ownerPassword}, nil), http.StatusOK)

	// Your own, in Your account: the current one first.
	const newOwner = "a brand new owner password"
	expect(t, c.do("POST", "/api/v1/auth/password", map[string]any{"currentPassword": "not it at all", "newPassword": newOwner}, nil), http.StatusUnprocessableEntity)
	if body, _ := lastBody.Load().(string); !strings.Contains(body, "currentPassword") {
		t.Fatalf("wrong current password: %s", body)
	}
	expect(t, c.do("POST", "/api/v1/auth/password", map[string]any{"currentPassword": ownerPassword, "newPassword": "short"}, nil), http.StatusUnprocessableEntity)
	expect(t, c.do("POST", "/api/v1/auth/password", map[string]any{"currentPassword": ownerPassword, "newPassword": newOwner}, nil), http.StatusNoContent)
	expect(t, c.do("GET", "/api/v1/auth/me", nil, nil), http.StatusOK)                   // this session stays
	expect(t, elsewhere.do("GET", "/api/v1/auth/me", nil, nil), http.StatusUnauthorized) // the others end
	expect(t, h.client().do("POST", "/api/v1/auth/login", map[string]any{"username": "owner", "password": ownerPassword}, nil), http.StatusUnauthorized)
	expect(t, h.client().do("POST", "/api/v1/auth/login", map[string]any{"username": "owner", "password": newOwner}, nil), http.StatusOK)

	ada, adaID := invite(t, h, c, "Ada", "admin")
	bo, boID := invite(t, h, c, "Bo", "admin")
	kit, kitID := invite(t, h, c, "Kit", "member")
	var me map[string]any
	expect(t, c.do("GET", "/api/v1/users/me", nil, &me), http.StatusOK)
	ownerID := int64(me["id"].(float64))
	set := func(by *client, id int64, pw string) *http.Response {
		return by.do("POST", fmt.Sprintf("/api/v1/users/%d/password", id), map[string]any{"password": pw}, nil)
	}
	// Kit forgot theirs, after a few wrong tries: an admin sets a new one.
	for i := 0; i < 3; i++ {
		h.client().do("POST", "/api/v1/auth/login", map[string]any{"username": "kit", "password": "is it this one"}, nil)
	}
	expect(t, set(ada, kitID, "short"), http.StatusUnprocessableEntity)
	expect(t, set(ada, kitID, "kit's new long password"), http.StatusNoContent)
	expect(t, kit.do("GET", "/api/v1/auth/me", nil, nil), http.StatusUnauthorized)
	expect(t, h.client().do("POST", "/api/v1/auth/login", map[string]any{"username": "kit", "password": "kit's new long password"}, nil), http.StatusOK)
	// Not the owner's, not another admin's, not your own (that asks for the
	// current one), and not with the API key.
	expect(t, set(ada, ownerID, "the owner's new password"), http.StatusForbidden)
	expect(t, set(ada, boID, "bo's new long password"), http.StatusForbidden)
	expect(t, set(ada, adaID, "ada's new long password"), http.StatusForbidden)
	expect(t, set(c, ownerID, "the owner's new password"), http.StatusForbidden)
	var secret struct{ Key string }
	expect(t, c.do("POST", "/api/v1/settings/apikey/reveal", nil, &secret), http.StatusOK)
	tool := h.client()
	tool.key = secret.Key
	expect(t, set(tool, boID, "bo's new long password"), http.StatusForbidden)
	expect(t, tool.do("POST", "/api/v1/auth/password", map[string]any{"currentPassword": newOwner, "newPassword": "the key's new password"}, nil), http.StatusForbidden)
	// The owner sets an admin's.
	expect(t, set(c, boID, "bo's new long password"), http.StatusNoContent)
	expect(t, bo.do("GET", "/api/v1/auth/me", nil, nil), http.StatusUnauthorized)
	// Members change their own too.
	k2 := h.client()
	expect(t, k2.do("POST", "/api/v1/auth/login", map[string]any{"username": "kit", "password": "kit's new long password"}, nil), http.StatusOK)
	expect(t, k2.do("POST", "/api/v1/auth/password", map[string]any{"currentPassword": "kit's new long password", "newPassword": "kit chose this one"}, nil), http.StatusNoContent)
	// Nothing of any password reached the logs.
	for _, pw := range []string{newOwner, "kit's new long password", "kit chose this one", "bo's new long password"} {
		if strings.Contains(h.logs.String(), pw) {
			t.Fatalf("a password reached the logs: %q", pw)
		}
	}
}
