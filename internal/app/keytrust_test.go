package app_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/config"
	"github.com/stayarrwhile/stayarrwhile/internal/migrate"
	"github.com/stayarrwhile/stayarrwhile/internal/migrate/migratetest"
	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
)

// The class (rule 8): the API key acts as an admin but is no one's account,
// and other apps and scripts keep copies of it. So it never becomes, makes
// or brings back a signed-in person, and never changes who is trusted or
// how people sign in. Each of those answers it with a plain-words 403 and
// changes nothing; everything else, and saving those settings as they are,
// stays open to it. These tests hold it, one door at a time.

// generalForm is Settings · General as GET shows it.
type generalForm struct {
	Settings        map[string]map[string]any `json:"settings"`
	RestartRequired bool                      `json:"restartRequired"`
	SavedAt         int64                     `json:"savedAt"`
}

// generalFormWith is a copy of form with one field changed.
func generalFormWith(form map[string]map[string]any, group, key string, v any) map[string]map[string]any {
	out := map[string]map[string]any{}
	for g, fields := range form {
		out[g] = map[string]any{}
		for k, x := range fields {
			out[g][k] = x
		}
	}
	out[group][key] = v
	return out
}

// keyClient reveals the API key as the owner and returns a client that
// calls with it.
func keyClient(t *testing.T, h *harness, owner *client) *client {
	t.Helper()
	var secret struct{ Key string }
	expect(t, owner.do("POST", "/api/v1/settings/apikey/reveal", nil, &secret), http.StatusOK)
	tool := h.client()
	tool.key = secret.Key
	return tool
}

// Who is trusted and how people sign in. Every field of General's Security
// group is changed in turn, so a field added there later is checked
// without a change here.
func TestTheAPIKeyCantChangeWhoIsTrustedOrHowPeopleSignIn(t *testing.T) {
	hw := newHouseholdWorld(t)
	owner := hw.c
	tool := keyClient(t, hw.h, owner)

	refused := func(what string, resp *http.Response, prob map[string]any, where string) {
		t.Helper()
		fix, _ := prob["fix"].(string)
		if resp.StatusCode != http.StatusForbidden || prob["title"] != "Not with an API key" || !strings.Contains(fix, where) {
			t.Fatalf("%s with the API key: %d %v, want the plain-words 403 pointing to %s", what, resp.StatusCode, prob, where)
		}
	}
	loadGeneral := func() map[string]map[string]any {
		t.Helper()
		var gs generalForm
		expect(t, owner.do("GET", "/api/v1/settings/general", nil, &gs), http.StatusOK)
		return gs.Settings
	}
	// A change the owner could save, so the refusal is the key's alone;
	// a field without one here gets a change that may not be valid.
	valid := map[string]any{"server.publicUrl": "https://media.example.org", "server.bind": "127.0.0.1", "server.port": float64(7979),
		"security.signInMethods": "local+media", "security.trustedProxies": []any{"192.0.2.10"}}
	changed := func(group, key string, v any) any {
		t.Helper()
		if c, ok := valid[group+"."+key]; ok {
			if reflect.DeepEqual(c, v) {
				t.Fatalf("%s.%s is already %v", group, key, v)
			}
			return c
		}
		switch x := v.(type) {
		case bool:
			return !x
		case string:
			return x + "-changed"
		case []any:
			return append(slices.Clone(x), "192.0.2.10")
		}
		t.Fatalf("%s.%s is a %T: give it a change here", group, key, v)
		return nil
	}

	// Settings · General: every Security field, the public address, and the
	// address and port StayArrwhile listens on.
	before := loadGeneral()
	security := make([]string, 0, len(before["security"]))
	for k := range before["security"] {
		security = append(security, k)
	}
	sort.Strings(security)
	if len(security) < 4 {
		t.Fatalf("the Security group has %d fields: %v", len(security), security)
	}
	doors := [][2]string{{"server", "publicUrl"}, {"server", "bind"}, {"server", "port"}}
	for _, k := range security {
		doors = append(doors, [2]string{"security", k})
	}
	for _, d := range doors {
		var prob map[string]any
		resp := tool.do("PUT", "/api/v1/settings/general", generalFormWith(before, d[0], d[1], changed(d[0], d[1], before[d[0]][d[1]])), &prob)
		refused("changing "+d[0]+"."+d[1], resp, prob, "Settings · General")
	}
	if after := loadGeneral(); !reflect.DeepEqual(after, before) {
		t.Fatalf("a refused save changed General:\nbefore %v\nafter  %v", before, after)
	}
	// The form sent back as it is, and the other groups, are the key's.
	expect(t, tool.do("PUT", "/api/v1/settings/general", before, nil), http.StatusOK)
	renamed := generalFormWith(before, "server", "instanceName", "Harbour House")
	renamed = generalFormWith(renamed, "interface", "clock24", !before["interface"]["clock24"].(bool))
	expect(t, tool.do("PUT", "/api/v1/settings/general", renamed, nil), http.StatusOK)
	// A signed-in person still changes them.
	expect(t, owner.do("PUT", "/api/v1/settings/general", generalFormWith(renamed, "security", "trustProxyHeaders", true), nil), http.StatusOK)
	expect(t, owner.do("PUT", "/api/v1/settings/general", generalFormWith(renamed, "server", "publicUrl", "https://media.example.org"), nil), http.StatusOK)

	// Household sign-in, on the media servers page. The refused save asks
	// for another Play setting too, which stays as it was.
	type mediaSettings struct {
		Settings map[string]any `json:"settings"`
	}
	var ms mediaSettings
	expect(t, owner.do("GET", "/api/v1/mediaservers", nil, &ms), http.StatusOK)
	household := ms.Settings["householdSignIn"].(bool)
	otherPlay := "plex"
	if ms.Settings["playOpens"] == otherPlay {
		otherPlay = "jellyfin"
	}
	var prob map[string]any
	resp := tool.do("PUT", "/api/v1/mediaservers/settings", map[string]any{"playOpens": otherPlay, "householdSignIn": !household}, &prob)
	refused("switching household sign-in", resp, prob, "Settings · Connections · Media servers")
	var msAfter mediaSettings
	expect(t, owner.do("GET", "/api/v1/mediaservers", nil, &msAfter), http.StatusOK)
	if !reflect.DeepEqual(msAfter.Settings, ms.Settings) {
		t.Fatalf("a refused save changed the media servers' settings: %v, then %v", ms.Settings, msAfter.Settings)
	}
	expect(t, tool.do("PUT", "/api/v1/mediaservers/settings", map[string]any{"playOpens": "ask", "householdSignIn": household}, nil), http.StatusOK)
	expect(t, owner.do("PUT", "/api/v1/mediaservers/settings", map[string]any{"playOpens": "ask", "householdSignIn": !household}, nil), http.StatusOK)

	// A connected media server, somewhere people sign in (Jellyfin takes
	// sign-ins once it's connected; the owner signs in through a Plex server
	// they connected even with its sign-in off).
	server := fmt.Sprintf("/api/v1/mediaservers/%d", hw.jfID)
	for _, patch := range []map[string]any{
		{"signIn": false},
		{"enabled": false},
		{"url": "http://192.0.2.10:8096"},
	} {
		prob = nil
		resp := tool.do("PATCH", server, patch, &prob)
		refused(fmt.Sprintf("patching the server with %v", patch), resp, prob, "Settings · Connections · Media servers")
	}
	for _, patch := range []map[string]any{
		{"refreshOnImport": false},
		{"name": "Den"},
		{"signIn": true, "enabled": true, "url": hw.jf.URL},
	} {
		expect(t, tool.do("PATCH", server, patch, nil), http.StatusOK)
	}
	// With its sign-in off, the key still can't switch it back on, nor
	// switch the connection.
	expect(t, owner.do("PATCH", server, map[string]any{"signIn": false}, nil), http.StatusOK)
	for _, patch := range []map[string]any{{"signIn": true}, {"enabled": false}} {
		prob = nil
		resp := tool.do("PATCH", server, patch, &prob)
		refused(fmt.Sprintf("patching the server with %v", patch), resp, prob, "Settings · Connections · Media servers")
	}

	// Connecting or disconnecting one.
	for _, call := range [][2]string{{"POST", "/api/v1/mediaservers/jellyfin"}, {"POST", "/api/v1/mediaservers/emby"}, {"DELETE", server}} {
		prob = nil
		resp := tool.do(call[0], call[1], map[string]any{"url": hw.jf.URL, "apiKey": hw.jf.APIKey}, &prob)
		if resp.StatusCode != http.StatusForbidden || prob["title"] != "Not with an API key" {
			t.Fatalf("%s %s with the API key: %d %v", call[0], call[1], resp.StatusCode, prob)
		}
	}
	var servers struct {
		Servers []struct {
			Name            string
			Enabled, SignIn bool
			RefreshOnImport bool
		} `json:"servers"`
	}
	expect(t, owner.do("GET", "/api/v1/mediaservers", nil, &servers), http.StatusOK)
	if len(servers.Servers) != 1 || servers.Servers[0].Name != "Den" || !servers.Servers[0].Enabled || servers.Servers[0].SignIn || servers.Servers[0].RefreshOnImport {
		t.Fatalf("after the key's refused changes: %+v", servers.Servers)
	}
}

// The key's saves are compared with General as it is in effect, as
// Settings shows it. Until General is first saved, the address and port
// are the ones StayArrwhile listens on (here from config.yaml), not the
// factory defaults: so the form sent back as shown is the key's to save,
// and the factory defaults, wider than what it listens on, are refused.
// A save is compared as it would be stored, spaces trimmed.
func TestTheAPIKeySeesGeneralAsItIsInEffect(t *testing.T) {
	h := bootWithConfig(t, t.TempDir(), func(c *config.Config) { c.Bind, c.Port = "127.0.0.1", 7070 }, nil)
	owner := h.client()
	createOwner(t, owner)
	tool := keyClient(t, h, owner)

	var shown generalForm
	expect(t, owner.do("GET", "/api/v1/settings/general", nil, &shown), http.StatusOK)
	if shown.SavedAt != 0 || shown.Settings["server"]["bind"] != "127.0.0.1" || shown.Settings["server"]["port"] != float64(7070) {
		t.Fatalf("General before its first save: saved at %d, server %v", shown.SavedAt, shown.Settings["server"])
	}
	// The last change is the factory defaults whole, which General holds
	// until it is first saved.
	for _, change := range []map[string]any{{"bind": "0.0.0.0"}, {"bind": " 0.0.0.0 "}, {"port": 6262}, {"bind": "0.0.0.0", "port": 6262}} {
		form := shown.Settings
		for k, v := range change {
			form = generalFormWith(form, "server", k, v)
		}
		var prob map[string]any
		resp := tool.do("PUT", "/api/v1/settings/general", form, &prob)
		if resp.StatusCode != http.StatusForbidden || prob["title"] != "Not with an API key" {
			t.Fatalf("the key saving the server's %v: %d %v, want the plain-words 403", change, resp.StatusCode, prob)
		}
	}
	var after generalForm
	expect(t, owner.do("GET", "/api/v1/settings/general", nil, &after), http.StatusOK)
	if after.SavedAt != 0 {
		t.Fatalf("a refused save saved General: %+v", after)
	}
	// Sent back as shown, spaces and all, it's the key's to save.
	expect(t, tool.do("PUT", "/api/v1/settings/general", generalFormWith(shown.Settings, "server", "bind", " 127.0.0.1 "), nil), http.StatusOK)
	expect(t, owner.do("GET", "/api/v1/settings/general", nil, &after), http.StatusOK)
	if after.SavedAt == 0 || after.RestartRequired || !reflect.DeepEqual(after.Settings["server"], shown.Settings["server"]) {
		t.Fatalf("after the key sent the form back: saved at %d, restart %v, server %v (shown %v)",
			after.SavedAt, after.RestartRequired, after.Settings["server"], shown.Settings["server"])
	}
}

// People. The key doesn't add anyone, set anyone's password, link anyone's
// media server account or run an import (which brings people in), and
// suspending an admin or lifting an admin's suspension is the owner's
// alone. An import brings Seerr's admins in as members, whoever runs it:
// only the owner makes admins.
func TestTheAPIKeyNeverMakesOrRestoresAPerson(t *testing.T) {
	hw := newHouseholdWorld(t)
	owner := hw.c
	tool := keyClient(t, hw.h, owner)
	ruth, ruthID := hw.member(t, "Ruth", "member", "")
	_, adaID := hw.member(t, "Ada", "admin", "")
	bo, _ := hw.member(t, "Bo", "admin", "")
	const noKey, ownerOnly = "Not with an API key", "Only the owner can do that"
	refuse := func(c *client, method, path string, body any, title string) {
		t.Helper()
		var prob map[string]any
		resp := c.do(method, path, body, &prob)
		if detail, _ := prob["detail"].(string); resp.StatusCode != http.StatusForbidden || prob["title"] != title || detail == "" {
			t.Fatalf("%s %s: %d %v, want the plain-words 403 %q", method, path, resp.StatusCode, prob, title)
		}
	}
	var theo string
	for _, x := range hw.jf.Users {
		if x.Name == "theo" {
			theo = x.ID
		}
	}

	// Adding someone, setting their password, linking their account: each
	// would sign someone in.
	for _, role := range []string{"member", "admin"} {
		refuse(tool, "POST", "/api/v1/users", map[string]any{"displayName": "Guest", "username": "guest", "role": role,
			"password": "a long local password guest"}, noKey)
	}
	for _, id := range []int64{ruthID, adaID} {
		refuse(tool, "POST", fmt.Sprintf("/api/v1/users/%d/password", id), map[string]any{"password": "a new long password from the key"}, noKey)
		refuse(tool, "POST", fmt.Sprintf("/api/v1/users/%d/links", id), map[string]any{"serverId": hw.jfID, "externalId": theo}, noKey)
	}

	// Suspending an admin or lifting an admin's suspension: the owner's
	// alone, neither the key's nor another admin's. Sent as it is, it's no
	// change.
	ada := fmt.Sprintf("/api/v1/users/%d", adaID)
	refuse(tool, "PATCH", ada, map[string]any{"suspended": true}, ownerOnly)
	refuse(bo, "PATCH", ada, map[string]any{"suspended": true}, ownerOnly)
	expect(t, owner.do("PATCH", ada, map[string]any{"suspended": true}, nil), http.StatusOK)
	refuse(tool, "PATCH", ada, map[string]any{"suspended": false}, ownerOnly)
	refuse(bo, "PATCH", ada, map[string]any{"suspended": false}, ownerOnly)
	expect(t, tool.do("PATCH", ada, map[string]any{"suspended": true}, nil), http.StatusOK)
	adaLogin := map[string]any{"username": "ada", "password": "a long local password ada"}
	if resp := hw.h.client().do("POST", "/api/v1/auth/login", adaLogin, nil); resp.StatusCode == http.StatusOK {
		t.Fatal("Ada signed in while suspended")
	}
	expect(t, owner.do("PATCH", ada, map[string]any{"suspended": false}, nil), http.StatusOK)
	expect(t, hw.h.client().do("POST", "/api/v1/auth/login", adaLogin, nil), http.StatusOK)

	// The refused calls changed nothing: no new account, Ruth's password
	// and session as they were, and no links.
	var us []map[string]any
	expect(t, owner.do("GET", "/api/v1/users", nil, &us), http.StatusOK)
	for _, u := range us {
		id := int64(u["id"].(float64))
		if links, _ := u["links"].([]any); u["username"] == "guest" || ((id == ruthID || id == adaID) && len(links) > 0) {
			t.Fatalf("after the key's refused calls: %v", u)
		}
	}
	expect(t, ruth.do("GET", "/api/v1/auth/me", nil, nil), http.StatusOK)
	expect(t, hw.h.client().do("POST", "/api/v1/auth/login", map[string]any{"username": "ruth", "password": "a long local password ruth"}, nil), http.StatusOK)

	// The importer brings people in: saving its apps, scanning, deciding
	// and starting are a signed-in person's.
	for _, call := range []struct {
		method, path string
		body         any
	}{
		{"PUT", "/api/v1/migrate/sources", map[string]any{"host": "127.0.0.1", "apps": []any{}}},
		{"POST", "/api/v1/migrate/scan", nil},
		{"PUT", "/api/v1/migrate/runs/1/decisions", map[string]any{"conflicts": map[string]string{}, "roots": map[string]string{}}},
		{"POST", "/api/v1/migrate/runs/1/start", map[string]any{"conflicts": map[string]string{}, "roots": map[string]string{}}},
	} {
		refuse(tool, call.method, call.path, call.body, noKey)
	}

	// An admin imports from a Seerr where Mia is an admin and signs in with
	// Jellyfin: she comes in as a member, and signs in as one.
	expect(t, owner.do("PUT", "/api/v1/mediaservers/settings", map[string]any{"playOpens": "ask", "householdSignIn": true}, nil), http.StatusOK)
	dir := t.TempDir()
	for name, body := range map[string]string{
		"status.json": `{"version":"2.7.3","commitTag":"v2.7.3"}`, "settings_main.json": `{"applicationTitle":"Seerr","mediaServerType":2}`,
		"request.json": `[]`, "user_1_quota.json": `{}`, "user_2_quota.json": `{}`,
		"user.json": `[{"id":1,"displayName":"H","email":"h@home.lan","permissions":2,"userType":3,"jellyfinUserId":"a1000000000000000000000000000001","jellyfinUsername":"h"},
			{"id":2,"displayName":"Mia","email":"mia@home.lan","permissions":2,"userType":3,"jellyfinUserId":"a1000000000000000000000000000003","jellyfinUsername":"mia"}]`,
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	seerr := httptest.NewServer(migratetest.Handler("seerr", dir, migratetest.Key("seerr"), nil))
	t.Cleanup(seerr.Close)
	var apps []map[string]any
	for _, k := range migrate.Kinds {
		a := map[string]any{"kind": k, "url": testfakes.RefusedURL(t), "enabled": false}
		if k == migrate.Seerr {
			a = map[string]any{"kind": k, "url": seerr.URL, "enabled": true, "apiKey": migratetest.Key("seerr")}
		}
		apps = append(apps, a)
	}
	expect(t, bo.do("PUT", "/api/v1/migrate/sources", map[string]any{"host": "127.0.0.1", "apps": apps}, nil), http.StatusOK)
	var run runView
	expect(t, bo.do("POST", "/api/v1/migrate/scan", nil, &run), http.StatusAccepted)
	path := fmt.Sprintf("/api/v1/migrate/runs/%d", run.ID)
	waitFor(t, "the scan", 30*time.Second, func() bool {
		run = runView{}
		bo.do("GET", path, nil, &run)
		return run.Status == "planned" || run.Status == "failed"
	})
	if run.Status != "planned" {
		t.Fatalf("scan: %+v", run)
	}
	expect(t, bo.do("POST", path+"/start", map[string]any{"conflicts": map[string]string{}, "roots": map[string]string{}}, nil), http.StatusAccepted)
	waitFor(t, "the import", 30*time.Second, func() bool {
		run = runView{}
		bo.do("GET", path, nil, &run)
		return run.Status == "done" || run.Status == "failed"
	})
	if run.Status != "done" {
		t.Fatalf("import: %+v", run)
	}
	var mia map[string]any
	waitFor(t, "Mia, carried from Seerr", 30*time.Second, func() bool {
		var us []map[string]any
		owner.do("GET", "/api/v1/users", nil, &us)
		for _, u := range us {
			if u["displayName"] == "Mia" {
				mia = u
				return true
			}
		}
		return false
	})
	var me map[string]any
	expect(t, hw.h.client().do("POST", "/api/v1/auth/jellyfin", map[string]any{"username": "mia", "password": "mia-jellyfin-pass"}, &me), http.StatusOK)
	if mia["role"] != "member" || me["role"] != "member" || me["id"] != mia["id"] {
		t.Fatalf("a Seerr admin came in as %v and signs in as %v", mia, me)
	}
	// The owner promotes her.
	expect(t, owner.do("PATCH", fmt.Sprintf("/api/v1/users/%d", int64(mia["id"].(float64))), map[string]any{"role": "admin"}, nil), http.StatusOK)
}
