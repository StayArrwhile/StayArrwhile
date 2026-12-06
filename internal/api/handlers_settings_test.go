package api

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	apigen "github.com/stayarrwhile/stayarrwhile/internal/api/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/auth"
	"github.com/stayarrwhile/stayarrwhile/internal/clock"
	"github.com/stayarrwhile/stayarrwhile/internal/config"
	"github.com/stayarrwhile/stayarrwhile/internal/db/dbtest"
	"github.com/stayarrwhile/stayarrwhile/internal/events"
	"github.com/stayarrwhile/stayarrwhile/internal/settings"
)

func generalServer(t *testing.T, env []string) *Server {
	t.Helper()
	d := dbtest.Open(t)
	cfg := config.Defaults()
	if env != nil {
		cfg.TrustedProxies = env
		cfg.FromEnv["trusted_proxies"] = "STAYARR_TRUSTED_PROXIES"
	}
	return &Server{
		Deps: Deps{DB: d, Settings: settings.New(d, clock.Real{}), Bus: events.New(time.Now)},
		cfg:  cfg, log: slog.New(slog.DiscardHandler),
	}
}

// general calls GET or PUT /settings/general as the owner.
func general(t *testing.T, s *Server, method string, body any) (*httptest.ResponseRecorder, apigen.GeneralSettingsResponse) {
	t.Helper()
	var rd bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&rd).Encode(body); err != nil {
			t.Fatal(err)
		}
	}
	r := httptest.NewRequest(method, "/api/v1/settings/general", &rd)
	r = r.WithContext(withPrincipal(r.Context(), auth.Principal{UserID: 1, Role: auth.RoleOwner, Via: "session"}))
	w := httptest.NewRecorder()
	if method == http.MethodGet {
		s.GetGeneralSettings(w, r)
	} else {
		s.PutGeneralSettings(w, r)
	}
	var out apigen.GeneralSettingsResponse
	if w.Code == http.StatusOK {
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
	}
	return w, out
}

func proxiesOf(g apigen.GeneralSettings) []string {
	if g.Security.TrustedProxies == nil {
		return nil
	}
	return *g.Security.TrustedProxies
}

func TestTrustedProxiesSetting(t *testing.T) {
	t.Parallel()
	s := generalServer(t, nil)
	_, cur := general(t, s, http.MethodGet, nil)
	if got := proxiesOf(cur.Settings); got == nil || len(got) != 0 {
		t.Fatalf("a new install's list = %#v, want an empty list", got)
	}

	// Saved tidied: trimmed, ranges written from their start, repeats once.
	in := cur.Settings
	in.Security.TrustProxyHeaders = true
	in.Security.TrustedProxies = &[]string{" 172.18.0.5/16 ", "192.0.2.10", "192.0.2.10", ""}
	w, saved := general(t, s, http.MethodPut, in)
	if w.Code != http.StatusOK || !slices.Equal(proxiesOf(saved.Settings), []string{"172.18.0.0/16", "192.0.2.10"}) {
		t.Fatalf("saved %d: %s", w.Code, w.Body)
	}

	// Left out (an older page, a script), the saved list stays.
	in = saved.Settings
	in.Security.TrustedProxies = nil
	in.Server.InstanceName = "Harbour House"
	if w, after := general(t, s, http.MethodPut, in); w.Code != http.StatusOK || !slices.Equal(proxiesOf(after.Settings), []string{"172.18.0.0/16", "192.0.2.10"}) {
		t.Fatalf("a save without the list: %d: %s", w.Code, w.Body)
	}

	// Every address is refused, in plain words, on the field.
	for _, bad := range []string{"0.0.0.0/0", "::/0", "traefik"} {
		in.Security.TrustedProxies = &[]string{"172.18.0.0/16", bad}
		w, _ := general(t, s, http.MethodPut, in)
		var p apigen.Problem
		_ = json.Unmarshal(w.Body.Bytes(), &p)
		if w.Code != http.StatusUnprocessableEntity || p.Fields == nil || (*p.Fields)[0].Field != "security.trustedProxies" {
			t.Fatalf("%s: %d: %s", bad, w.Code, w.Body)
		}
	}
	if g, _ := s.Settings.General(context.Background()); !slices.Equal(g.Security.TrustedProxies, []string{"172.18.0.0/16", "192.0.2.10"}) {
		t.Fatalf("a refused save changed the list: %v", g.Security.TrustedProxies)
	}
}

// TestTrustedProxiesFromTheEnvironment: STAYARR_TRUSTED_PROXIES is shown,
// said to be set there, and a save from the page doesn't change the list.
func TestTrustedProxiesFromTheEnvironment(t *testing.T) {
	t.Parallel()
	s := generalServer(t, []string{"172.18.0.0/16"})
	_, cur := general(t, s, http.MethodGet, nil)
	if cur.Overrides["security.trustedProxies"] != "STAYARR_TRUSTED_PROXIES" || !slices.Equal(proxiesOf(cur.Settings), []string{"172.18.0.0/16"}) {
		t.Fatalf("overrides %v, list %v", cur.Overrides, proxiesOf(cur.Settings))
	}
	in := cur.Settings
	in.Security.TrustedProxies = &[]string{"192.0.2.10"}
	if w, after := general(t, s, http.MethodPut, in); w.Code != http.StatusOK || !slices.Equal(proxiesOf(after.Settings), []string{"172.18.0.0/16"}) {
		t.Fatalf("saved %d: %s", w.Code, w.Body)
	}
	if g, _ := s.Settings.General(context.Background()); len(g.Security.TrustedProxies) != 0 {
		t.Fatalf("the page's list was saved under the variable: %v", g.Security.TrustedProxies)
	}
}
