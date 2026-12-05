package app_test

import (
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
)

// TestVPNGuardPausesAndResumes is F15 end to end with the fake
// qBittorrent, bound to the VPN's interface wg0. When wg0 goes, every
// running torrent is paused (another app's too, but not one the owner had
// paused), Health and Home say "VPN down: torrents paused", and a grab
// while it is down is paused at once. When wg0 is back, exactly those are
// resumed. Nothing outside the box is asked.
func TestVPNGuardPausesAndResumes(t *testing.T) {
	rels := []testfakes.Release{
		{Title: "Northlight.2024.2160p.WEB-DL.DDP5.1.H.265-FLUX", Size: 18 << 30, Age: 48 * time.Hour, Seeders: 60, TMDbID: 812001},
		{Title: "Northlight.2024.1080p.BluRay.x264-SPARKS", Size: 12 << 30, Age: 72 * time.Hour, Seeders: 90, TMDbID: 812001},
	}
	w := newFilmWorld(t, rels, nil)
	t.Parallel()
	for _, r := range rels {
		w.qbit.Stick(r.Title, testfakes.Stuck{State: "downloading", Seeds: 9, Speed: 4 << 20})
	}
	w.qbit.SetInterfaces("wg0", map[string][]string{"wg0": {"10.64.0.2"}, "eth0": {"192.0.2.10"}})

	var ap map[string]any
	expect(t, w.c.do("GET", "/api/v1/autopilot/settings", nil, &ap), http.StatusOK)
	vpn := ap["vpn"].(map[string]any)
	if vpn["mode"] != "off" || vpn["ipCheckUrl"] != "" {
		t.Fatalf("the guard should start off with no address check: %v", vpn)
	}
	vpn["mode"], vpn["clientInterface"] = "auto", true
	expect(t, w.c.do("PUT", "/api/v1/autopilot/settings", ap, nil), http.StatusOK)

	var film map[string]any
	expect(t, w.c.do("POST", "/api/v1/films", map[string]any{"tmdbId": 812001, "profileId": w.profiles["Any"], "monitored": true, "search": false}, &film), http.StatusCreated)
	id := jsonNum(film["id"].(float64))
	grab(t, w, id, 0)

	type status struct {
		State, Reason string
		Down          bool
		Paused        int
		Checks        []struct{ Name, State, Detail string }
	}
	var v status
	expect(t, w.c.do("POST", "/api/v1/autopilot/vpn", nil, &v), http.StatusOK)
	if v.State != "up" || len(v.Checks) != 1 || v.Checks[0].Detail != "qBittorrent is on wg0 (10.64.0.2)" {
		t.Fatalf("up: %+v", v)
	}

	// The VPN drops: wg0 is gone from what qBittorrent sees.
	w.qbit.SetInterfaces("wg0", map[string][]string{"eth0": {"192.0.2.10"}})
	expect(t, w.c.do("POST", "/api/v1/autopilot/vpn", nil, &v), http.StatusOK)
	if !v.Down || v.Paused != 1 || !strings.Contains(v.Reason, "qBittorrent's interface wg0 is gone") {
		t.Fatalf("down: %+v", v)
	}
	if got := w.qbit.Paused(); !slices.Equal(got, []string{rels[0].Title}) {
		t.Fatalf("paused in qBittorrent = %v", got)
	}
	var o struct {
		Needs struct {
			Items []struct{ Kind, Title string }
		}
	}
	expect(t, w.c.do("GET", "/api/v1/overview", nil, &o), http.StatusOK)
	found := false
	for _, n := range o.Needs.Items {
		found = found || (n.Kind == "vpn" && n.Title == "VPN down: torrents paused")
	}
	if !found {
		t.Fatalf("Home's Needs you = %+v", o.Needs.Items)
	}
	var hs []map[string]any
	expect(t, w.c.do("POST", "/api/v1/system/health/run", nil, &hs), http.StatusOK)
	inHealth := false
	for _, h := range hs {
		inHealth = inHealth || (h["id"] == "vpn" && h["state"] == "▲ VPN down: torrents paused" && h["tone"] == "warn")
	}
	if !inHealth {
		t.Fatalf("Health = %v", hs)
	}

	// A grab while it is down is paused as it arrives.
	grab(t, w, id, 1)
	waitFor(t, "the new grab paused", 5*time.Second, func() bool { return len(w.qbit.Paused()) == 2 })

	// The VPN is back: both resume.
	w.qbit.SetInterfaces("wg0", map[string][]string{"wg0": {"10.64.0.2"}, "eth0": {"192.0.2.10"}})
	expect(t, w.c.do("POST", "/api/v1/autopilot/vpn", nil, &v), http.StatusOK)
	if v.State != "up" || v.Paused != 0 {
		t.Fatalf("back up: %+v", v)
	}
	if got := w.qbit.Paused(); len(got) != 0 {
		t.Fatalf("still paused after the VPN came back: %v", got)
	}
	var log struct {
		Entries []struct{ Action, Reason string }
	}
	expect(t, w.c.do("GET", "/api/v1/autopilot/log?area=vpn", nil, &log), http.StatusOK)
	acts := []string{}
	for _, e := range log.Entries {
		acts = append(acts, e.Action)
	}
	if strings.Join(acts, ",") != "resumed,paused,paused" || !strings.Contains(log.Entries[0].Reason, "2 torrents resumed") {
		t.Fatalf("log = %+v", log.Entries)
	}
}

// TestVPNGuardLeavesTheOwnersPausesAlone: a torrent the owner paused before
// the VPN dropped is still paused after it comes back.
func TestVPNGuardLeavesTheOwnersPausesAlone(t *testing.T) {
	rels := []testfakes.Release{{Title: "Northlight.2024.2160p.WEB-DL.DDP5.1.H.265-FLUX", Size: 18 << 30, Age: 48 * time.Hour, Seeders: 60, TMDbID: 812001}}
	w := newFilmWorld(t, rels, nil)
	t.Parallel()
	w.qbit.Stick(rels[0].Title, testfakes.Stuck{State: "downloading", Seeds: 9, Speed: 4 << 20})
	w.qbit.SetInterfaces("wg0", map[string][]string{"wg0": {"10.64.0.2"}})
	var ap map[string]any
	expect(t, w.c.do("GET", "/api/v1/autopilot/settings", nil, &ap), http.StatusOK)
	ap["vpn"].(map[string]any)["mode"] = "auto"
	expect(t, w.c.do("PUT", "/api/v1/autopilot/settings", ap, nil), http.StatusOK)
	var film map[string]any
	expect(t, w.c.do("POST", "/api/v1/films", map[string]any{"tmdbId": 812001, "profileId": w.profiles["Any"], "monitored": true, "search": false}, &film), http.StatusCreated)
	grab(t, w, jsonNum(film["id"].(float64)), 0)
	var q struct{ Items []struct{ ID int64 } }
	waitFor(t, "the queue", 5*time.Second, func() bool { w.c.do("GET", "/api/v1/queue", nil, &q); return len(q.Items) == 1 })
	expect(t, w.c.do("POST", "/api/v1/queue/"+jsonNum(float64(q.Items[0].ID))+"/pause", map[string]any{"paused": true}, nil), http.StatusAccepted)

	w.qbit.SetInterfaces("wg0", map[string][]string{})
	var v struct{ Down bool }
	expect(t, w.c.do("POST", "/api/v1/autopilot/vpn", nil, &v), http.StatusOK)
	w.qbit.SetInterfaces("wg0", map[string][]string{"wg0": {"10.64.0.2"}})
	expect(t, w.c.do("POST", "/api/v1/autopilot/vpn", nil, &v), http.StatusOK)
	if v.Down || len(w.qbit.Paused()) != 1 {
		t.Fatalf("the owner's pause was undone: paused = %v", w.qbit.Paused())
	}
}
