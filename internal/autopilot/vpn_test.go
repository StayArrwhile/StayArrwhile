package autopilot

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/stayarrwhile/stayarrwhile/internal/downloads/client"
)

// TestVPNInterfaceCheck: an interface on this box that must be up is down
// when it is gone, down, or has no address.
func TestVPNInterfaceCheck(t *testing.T) {
	w := newWorld(t)
	ifs := []NetInterface{{Name: "lo", Up: true, HasAddr: true}}
	w.ap.Interfaces = func() ([]NetInterface, error) { return ifs, nil }
	for _, c := range []struct {
		with  []NetInterface
		state string
		says  string
	}{
		{nil, vpnDown, "Interface wg0 is gone"},
		{[]NetInterface{{Name: "wg0"}}, vpnDown, "Interface wg0 is down"},
		{[]NetInterface{{Name: "wg0", Up: true}}, vpnDown, "Interface wg0 has no address"},
		{[]NetInterface{{Name: "wg0", Up: true, HasAddr: true}}, vpnUp, "Interface wg0 is up"},
	} {
		ifs = append([]NetInterface{{Name: "lo", Up: true, HasAddr: true}}, c.with...)
		got := w.ap.checkInterface("wg0")
		if got.State != c.state || got.Detail != c.says {
			t.Errorf("%v: %+v", c.with, got)
		}
	}
}

// TestVPNAddressCheck: the owner's own address check (the only outside
// call, and only when set) says down when it sees the home address, in
// plain text or JSON; something that isn't an IP can't tell.
func TestVPNAddressCheck(t *testing.T) {
	answer := atomic.Value{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(answer.Load().(string)))
	}))
	t.Cleanup(srv.Close)
	w := newWorld(t)
	for _, c := range []struct{ body, state string }{
		{"203.0.113.7\n", vpnDown},
		{`{"ip":"203.0.113.7"}`, vpnDown},
		{"198.51.100.20", vpnUp},
		{"<html>nope</html>", vpnUnknown},
	} {
		answer.Store(c.body)
		got := w.ap.checkPublicIP(context.Background(), srv.URL, "203.0.113.7")
		if got.State != c.state {
			t.Errorf("%q: %+v", c.body, got)
		}
	}
}

// TestVPNWarnOnly: Warn only says the VPN is down and pauses nothing; Off
// with torrents still paused by the guard leaves them paused and asks.
func TestVPNWarnOnly(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t)
	w.ap.Interfaces = func() ([]NetInterface, error) { return nil, nil } // wg0 gone
	w.settings(t, func(s *Settings) { s.VPN.Mode, s.VPN.Interface, s.VPN.ClientInterface = Warn, "wg0", false })
	w.grab(t, "aaa", "Northlight.2024.2160p-FLUX", client0())
	v := w.ap.CheckVPN(ctx)
	if !v.Down || v.Paused != 0 || !strings.Contains(v.Reason, "still running") || len(w.fc.paused) != 0 {
		t.Fatalf("warn only: %+v, paused %v", v, w.fc.paused)
	}
	// Pause automatically: paused; then switched off while down.
	w.settings(t, func(s *Settings) { s.VPN.Mode, s.VPN.Interface, s.VPN.ClientInterface = Auto, "wg0", false })
	if v := w.ap.CheckVPN(ctx); v.Paused != 1 || !w.fc.paused["aaa"] {
		t.Fatalf("auto: %+v, paused %v", v, w.fc.paused)
	}
	w.settings(t, func(s *Settings) { s.VPN.Mode = Off })
	w.ap.vpnTick(ctx)
	cs := w.cards(t)
	if len(cs) != 1 || cs[0].Key != "vpn:paused" || !w.fc.paused["aaa"] {
		t.Fatalf("off with torrents paused: cards %+v, paused %v", cs, w.fc.paused)
	}
	if err := w.ap.Resolve(ctx, cs[0].ID, "resume"); err != nil || w.fc.paused["aaa"] || len(w.cards(t)) != 0 {
		t.Fatalf("resume: %v, paused %v", err, w.fc.paused)
	}
}

// The world's fake client can't say what it is bound to, which the guard
// reports as "can't tell" rather than down.
func TestVPNClientThatCantSay(t *testing.T) {
	w := newWorld(t)
	w.settings(t, func(s *Settings) { s.VPN.Mode = Auto })
	var _ client.Client = w.fc
	if v := w.ap.CheckVPN(context.Background()); v.State != vpnUnknown || v.Down {
		t.Fatalf("%+v", v)
	}
}
