package app_test

import (
	"fmt"
	"net/http"
	"reflect"
	"slices"
	"sort"
	"strings"
	"testing"
)

// The class (rule 8): every setting that changes who is trusted or how
// people sign in is a signed-in person's to change. The API key acts as an
// admin and is no one's account, so each of those saves answers it with a
// plain-words 403 and changes nothing, while saving them as they are, and
// every other setting, stays open to it. Every field of General's
// Security group is changed in turn, so a field added there later is
// checked without a change here.
func TestTheAPIKeyCantChangeWhoIsTrustedOrHowPeopleSignIn(t *testing.T) {
	hw := newHouseholdWorld(t)
	owner := hw.c
	var secret struct{ Key string }
	expect(t, owner.do("POST", "/api/v1/settings/apikey/reveal", nil, &secret), http.StatusOK)
	tool := hw.h.client()
	tool.key = secret.Key

	refused := func(what string, resp *http.Response, prob map[string]any, where string) {
		t.Helper()
		fix, _ := prob["fix"].(string)
		if resp.StatusCode != http.StatusForbidden || prob["title"] != "Not with an API key" || !strings.Contains(fix, where) {
			t.Fatalf("%s with the API key: %d %v, want the plain-words 403 pointing to %s", what, resp.StatusCode, prob, where)
		}
	}
	type generalForm struct {
		Settings map[string]map[string]any `json:"settings"`
	}
	loadGeneral := func() map[string]map[string]any {
		t.Helper()
		var gs generalForm
		expect(t, owner.do("GET", "/api/v1/settings/general", nil, &gs), http.StatusOK)
		return gs.Settings
	}
	with := func(form map[string]map[string]any, group, key string, v any) map[string]map[string]any {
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
	// A change the owner could save, so the refusal is the key's alone;
	// a field without one here gets a change that may not be valid.
	valid := map[string]any{"server.publicUrl": "https://media.example.org", "server.bind": "127.0.0.1",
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

	// Settings · General: every Security field, the public address and the
	// listening address.
	before := loadGeneral()
	security := make([]string, 0, len(before["security"]))
	for k := range before["security"] {
		security = append(security, k)
	}
	sort.Strings(security)
	if len(security) < 4 {
		t.Fatalf("the Security group has %d fields: %v", len(security), security)
	}
	doors := [][2]string{{"server", "publicUrl"}, {"server", "bind"}}
	for _, k := range security {
		doors = append(doors, [2]string{"security", k})
	}
	for _, d := range doors {
		var prob map[string]any
		resp := tool.do("PUT", "/api/v1/settings/general", with(before, d[0], d[1], changed(d[0], d[1], before[d[0]][d[1]])), &prob)
		refused("changing "+d[0]+"."+d[1], resp, prob, "Settings · General")
	}
	if after := loadGeneral(); !reflect.DeepEqual(after, before) {
		t.Fatalf("a refused save changed General:\nbefore %v\nafter  %v", before, after)
	}
	// The form sent back as it is, and the other groups, are the key's.
	expect(t, tool.do("PUT", "/api/v1/settings/general", before, nil), http.StatusOK)
	renamed := with(before, "server", "instanceName", "Harbour House")
	renamed = with(renamed, "interface", "clock24", !before["interface"]["clock24"].(bool))
	expect(t, tool.do("PUT", "/api/v1/settings/general", renamed, nil), http.StatusOK)
	// A signed-in person still changes them.
	expect(t, owner.do("PUT", "/api/v1/settings/general", with(renamed, "security", "trustProxyHeaders", true), nil), http.StatusOK)
	expect(t, owner.do("PUT", "/api/v1/settings/general", with(renamed, "server", "publicUrl", "https://media.example.org"), nil), http.StatusOK)

	// Household sign-in, on the media servers page.
	var ms struct {
		Settings map[string]any `json:"settings"`
	}
	expect(t, owner.do("GET", "/api/v1/mediaservers", nil, &ms), http.StatusOK)
	household := ms.Settings["householdSignIn"].(bool)
	var prob map[string]any
	resp := tool.do("PUT", "/api/v1/mediaservers/settings", map[string]any{"playOpens": "ask", "householdSignIn": !household}, &prob)
	refused("switching household sign-in", resp, prob, "Settings · Connections · Media servers")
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
