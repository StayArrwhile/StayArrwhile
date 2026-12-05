package app_test

import (
	"net/http"
	"testing"
)

// TestBackgroundWorkSetting is field notes item 58: System · Resources has
// "Background work: Gentle / Normal", Gentle by default; Activity's
// subtitle syncs and Cancel all answer even with nothing to sync.
func TestBackgroundWorkSetting(t *testing.T) {
	h := boot(t, t.TempDir())
	c := h.client()
	createOwner(t, c)
	var v map[string]any
	expect(t, c.do("GET", "/api/v1/system/settings", nil, &v), http.StatusOK)
	if v["backgroundWork"] != "gentle" {
		t.Fatalf("default = %v", v["backgroundWork"])
	}
	v["backgroundWork"] = "normal"
	expect(t, c.do("PUT", "/api/v1/system/settings", v, &v), http.StatusOK)
	expect(t, c.do("GET", "/api/v1/system/settings", nil, &v), http.StatusOK)
	if v["backgroundWork"] != "normal" || h.app.Settings.Gentle(t.Context()) {
		t.Fatalf("saved = %v", v["backgroundWork"])
	}
	// Left out, it is kept.
	delete(v, "backgroundWork")
	expect(t, c.do("PUT", "/api/v1/system/settings", v, &v), http.StatusOK)
	if v["backgroundWork"] != "normal" {
		t.Fatalf("kept = %v", v["backgroundWork"])
	}
	v["backgroundWork"] = "turbo"
	expect(t, c.do("PUT", "/api/v1/system/settings", v, nil), http.StatusUnprocessableEntity)

	var act map[string]any
	expect(t, c.do("GET", "/api/v1/subtitles/activity", nil, &act), http.StatusOK)
	syncs, ok := act["syncs"].(map[string]any)
	if !ok || syncs["queuedCount"] != float64(0) || syncs["running"] != nil {
		t.Fatalf("syncs = %v", act["syncs"])
	}
	var res map[string]any
	expect(t, c.do("POST", "/api/v1/subtitles/syncs/cancel", nil, &res), http.StatusOK)
	if res["cancelled"] != float64(0) {
		t.Fatalf("cancel = %v", res)
	}
}
