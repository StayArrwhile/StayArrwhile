package testfakes

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"
)

func loadShapes(t *testing.T, name string) map[string][]string {
	t.Helper()
	b, err := os.ReadFile("../../testdata/mediaserver/" + name)
	if err != nil {
		t.Fatal(err)
	}
	raw := map[string]json.RawMessage{}
	if err := json.Unmarshal(b, &raw); err != nil {
		t.Fatal(err)
	}
	out := map[string][]string{}
	for k, v := range raw {
		if strings.HasPrefix(k, "_") {
			continue
		}
		var fields []string
		if err := json.Unmarshal(v, &fields); err != nil {
			t.Fatalf("%s: %v", k, err)
		}
		out[k] = fields
	}
	return out
}

func getJSON(t *testing.T, method, u string, h map[string]string, body []byte) any {
	t.Helper()
	req, _ := http.NewRequestWithContext(context.Background(), method, u, bytes.NewReader(body))
	for k, v := range h {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var out any
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatalf("%s %s: %v", method, u, err)
	}
	return out
}

func has(t *testing.T, what string, v any, fields []string) {
	t.Helper()
	m, ok := v.(map[string]any)
	if !ok {
		t.Fatalf("%s: not an object: %T", what, v)
	}
	for _, f := range fields {
		if _, ok := m[f]; !ok {
			t.Errorf("%s: missing %q", what, f)
		}
	}
}

func first(v any) any {
	if a, ok := v.([]any); ok && len(a) > 0 {
		return a[0]
	}
	return nil
}

func field(v any, k string) any {
	if m, ok := v.(map[string]any); ok {
		return m[k]
	}
	return nil
}

// TestFakesMatchRecordedShapes keeps the fakes honest: every field the
// recorded shapes name is in the fake's answer.
func TestFakesMatchRecordedShapes(t *testing.T) {
	p := NewPlex()
	defer p.Close()
	shapes := loadShapes(t, "plex-shapes.json")
	hdr := map[string]string{"X-Plex-Client-Identifier": "shape-test", "X-Plex-Product": "StayArrwhile", "Accept": "application/json"}
	pin := getJSON(t, http.MethodPost, p.TV.URL+"/api/v2/pins?strong=true", hdr, nil)
	has(t, "pin", pin, shapes["POST /api/v2/pins"])
	id := int(field(pin, "id").(float64))
	code := field(pin, "code").(string)
	p.Approve(code, p.Account("harbour-h").Token)
	checked := getJSON(t, http.MethodGet, p.TV.URL+"/api/v2/pins/"+itoa(id)+"?code="+url.QueryEscape(code), hdr, nil)
	has(t, "pin check", checked, shapes["GET /api/v2/pins/{id}"])
	tok := map[string]string{"X-Plex-Client-Identifier": "shape-test", "X-Plex-Token": p.Account("harbour-h").Token, "Accept": "application/json"}
	has(t, "user", getJSON(t, http.MethodGet, p.TV.URL+"/api/v2/user", tok, nil), shapes["GET /api/v2/user"])
	res := getJSON(t, http.MethodGet, p.TV.URL+"/api/v2/resources?includeHttps=1", tok, nil).([]any)
	server := res[len(res)-1]
	has(t, "resource", server, shapes["GET /api/v2/resources[]"])
	has(t, "connection", first(field(server, "connections")), shapes["GET /api/v2/resources[].connections[]"])
	p.AddToWatchlist(p.Account("harbour-h").Token, PlexItem{RatingKey: "w1", Type: "movie", Title: "Saltmarsh", Year: 2026, TMDbID: 812010})
	wl := field(getJSON(t, http.MethodGet, p.TV.URL+"/library/sections/watchlist/all", tok, nil), "MediaContainer")
	has(t, "watchlist", wl, shapes["GET discover /library/sections/watchlist/all MediaContainer"])
	has(t, "watchlist item", first(field(wl, "Metadata")), shapes["GET discover /library/sections/watchlist/all Metadata[]"])
	md := field(getJSON(t, http.MethodGet, p.TV.URL+"/library/metadata/w1", tok, nil), "MediaContainer")
	has(t, "metadata", first(field(md, "Metadata")), shapes["GET discover /library/metadata/{ratingKey} Metadata[]"])
	pms := map[string]string{"X-Plex-Token": p.ServerToken, "Accept": "application/json"}
	has(t, "identity", field(getJSON(t, http.MethodGet, p.PMS.URL+"/identity", pms, nil), "MediaContainer"), shapes["GET pms /identity MediaContainer"])
	secs := field(getJSON(t, http.MethodGet, p.PMS.URL+"/library/sections", pms, nil), "MediaContainer")
	has(t, "sections", secs, shapes["GET pms /library/sections MediaContainer"])
	dir := first(field(secs, "Directory"))
	has(t, "section", dir, shapes["GET pms /library/sections Directory[]"])
	has(t, "location", first(field(dir, "Location")), shapes["GET pms /library/sections Directory[].Location[]"])
	has(t, "section all", field(getJSON(t, http.MethodGet, p.PMS.URL+"/library/sections/1/all", pms, nil), "MediaContainer"), shapes["GET pms /library/sections/{key}/all MediaContainer"])

	j := NewJellyfin("shape-key")
	defer j.Close()
	jshapes := loadShapes(t, "jellyfin-shapes.json")
	auth := map[string]string{"Authorization": `MediaBrowser Client="t", Device="t", DeviceId="t", Version="1", Token="shape-key"`}
	has(t, "info", getJSON(t, http.MethodGet, j.URL+"/System/Info", auth, nil), jshapes["GET /System/Info"])
	has(t, "virtual folder", first(getJSON(t, http.MethodGet, j.URL+"/Library/VirtualFolders", auth, nil)), jshapes["GET /Library/VirtualFolders[]"])
	items := getJSON(t, http.MethodGet, j.URL+"/Items?Recursive=true&searchTerm=Glass", auth, nil)
	has(t, "items", items, jshapes["GET /Items"])
	has(t, "item", first(field(items, "Items")), jshapes["GET /Items Items[]"])
	a := getJSON(t, http.MethodPost, j.URL+"/Users/AuthenticateByName", nil, []byte(`{"Username":"sam","Pw":"sam-jellyfin-pass"}`))
	has(t, "auth", a, jshapes["POST /Users/AuthenticateByName"])
	has(t, "auth user", field(a, "User"), jshapes["POST /Users/AuthenticateByName User"])
	has(t, "auth policy", field(field(a, "User"), "Policy"), jshapes["POST /Users/AuthenticateByName User.Policy"])
	has(t, "session", first(getJSON(t, http.MethodGet, j.URL+"/Sessions", auth, nil)), jshapes["GET /Sessions[]"])
}

func itoa(n int) string {
	b, _ := json.Marshal(n)
	return string(b)
}
