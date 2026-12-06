package app_test

import (
	"math"
	"net/http"
	"strconv"
	"testing"
)

// TestCompatIDsInRange: an id in the address that an int can't hold, or
// that isn't a number at all, is refused in plain words. It never becomes
// another record's id, and a PUT with one never creates a new record.
func TestCompatIDsInRange(t *testing.T) {
	t.Parallel()
	h := boot(t, t.TempDir())
	owner := h.client()
	createOwner(t, owner)
	tool := h.client()
	tool.key = apiKey(t, owner)

	tooBig := strconv.FormatUint(uint64(math.MaxInt)+1, 10)
	tooSmall := "-" + strconv.FormatUint(uint64(math.MaxInt)+2, 10)

	count := func(path string) int {
		t.Helper()
		var list []map[string]any
		expect(t, tool.do("GET", path, nil, &list), http.StatusOK)
		return len(list)
	}
	profiles, formats := count("/api/v3/qualityprofile"), count("/api/v3/customformat")
	var defs []map[string]any
	expect(t, tool.do("GET", "/api/v3/qualitydefinition", nil, &defs), http.StatusOK)
	known := jsonNum(defs[0]["id"].(float64))

	profile := map[string]any{"name": "Out of range", "items": []any{}, "formatItems": []any{}}
	format := map[string]any{"name": "Out of range", "specifications": []any{}}
	definition := map[string]any{"title": "Out of range", "minSize": 1}
	for _, tc := range []struct {
		name, method, path string
		body               any
		status             int
	}{
		{"profile one past the largest id", "PUT", "/api/v3/qualityprofile/" + tooBig, profile, http.StatusBadRequest},
		{"profile one below the smallest id", "PUT", "/api/v3/qualityprofile/" + tooSmall, profile, http.StatusBadRequest},
		{"profile id not a number", "PUT", "/api/v3/qualityprofile/abc", profile, http.StatusBadRequest},
		{"format one past the largest id", "PUT", "/api/v3/customformat/" + tooBig, format, http.StatusBadRequest},
		{"format id not a number", "PUT", "/api/v3/customformat/abc", format, http.StatusBadRequest},
		{"definition update one past the largest id", "PUT", "/api/v3/qualitydefinition/" + tooBig, definition, http.StatusBadRequest},
		{"definition one past the largest id", "GET", "/api/v3/qualitydefinition/" + tooBig, nil, http.StatusNotFound},
		{"definition with the largest id", "GET", "/api/v3/qualitydefinition/" + strconv.Itoa(math.MaxInt), nil, http.StatusNotFound},
		{"definition that exists", "GET", "/api/v3/qualitydefinition/" + known, nil, http.StatusOK},
		{"Sonarr definition one past the largest id", "GET", "/sonarr/api/v3/qualitydefinition/" + tooBig, nil, http.StatusNotFound},
		{"Sonarr definition update one past the largest id", "PUT", "/sonarr/api/v3/qualitydefinition/" + tooBig, definition, http.StatusBadRequest},
		{"Sonarr profile one past the largest id", "PUT", "/sonarr/api/v3/qualityprofile/" + tooBig, profile, http.StatusBadRequest},
	} {
		var out any
		resp := tool.do(tc.method, tc.path, tc.body, &out)
		if resp.StatusCode != tc.status {
			t.Errorf("%s: %s %s = %d, want %d: %v", tc.name, tc.method, tc.path, resp.StatusCode, tc.status, out)
			continue
		}
		if tc.status == http.StatusBadRequest {
			if m, _ := out.(map[string]any); m["message"] != "The id in the address must be a whole number, such as 3. Use an id from the list." {
				t.Errorf("%s: answer = %v", tc.name, out)
			}
		}
	}
	if n := count("/api/v3/qualityprofile"); n != profiles {
		t.Errorf("profiles = %d after the refused saves, want %d", n, profiles)
	}
	if n := count("/api/v3/customformat"); n != formats {
		t.Errorf("custom formats = %d after the refused saves, want %d", n, formats)
	}
}
