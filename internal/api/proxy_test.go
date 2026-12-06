package api

import (
	"context"
	"crypto/tls"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stayarrwhile/stayarrwhile/internal/clock"
	"github.com/stayarrwhile/stayarrwhile/internal/config"
	"github.com/stayarrwhile/stayarrwhile/internal/db/dbtest"
	"github.com/stayarrwhile/stayarrwhile/internal/settings"
)

// proxyServer is a Server with only what the forwarded-header checks
// read: the General settings (the switch and the list) and the process
// configuration (STAYARR_TRUSTED_PROXIES).
func proxyServer(t *testing.T, trust bool, list []string, env []string) *Server {
	t.Helper()
	st := settings.New(dbtest.Open(t), clock.Real{})
	g := settings.DefaultGeneral()
	g.Security.TrustProxyHeaders = trust
	g.Security.TrustedProxies = list
	if err := st.SaveGeneral(context.Background(), g); err != nil {
		t.Fatal(err)
	}
	cfg := config.Defaults()
	if env != nil {
		cfg.TrustedProxies = env
		cfg.FromEnv["trusted_proxies"] = "STAYARR_TRUSTED_PROXIES"
	}
	return &Server{Deps: Deps{Settings: st}, cfg: cfg}
}

// TestForwardedHeaders: whose X-Forwarded-For, -Proto and -Host are
// believed. A proxy in another container (a Docker network address) is
// believed only once it's listed; a stranger's are never believed, so
// they can't pass as another client (and share or dodge its sign-in
// limit), mark the session cookie Secure or pass the same-origin check.
func TestForwardedHeaders(t *testing.T) {
	t.Parallel()
	const docker = "172.18.0.0/16"
	for _, tc := range []struct {
		name   string
		trust  bool
		list   []string
		env    []string
		peer   string
		xff    string
		proto  string
		host   string // X-Forwarded-Host
		client string // clientIP
		https  bool   // isHTTPS, so the cookie's Secure
		origin bool   // sameOrigin for https://stayarr.example.test
	}{
		{name: "trust off: loopback's headers ignored", peer: "127.0.0.1:5000",
			xff: "203.0.113.9", proto: "https", host: "stayarr.example.test", client: "127.0.0.1"},
		{name: "trust on, nothing listed: loopback believed", trust: true, peer: "127.0.0.1:5000",
			xff: "203.0.113.9", proto: "https", host: "stayarr.example.test", client: "203.0.113.9", https: true, origin: true},
		{name: "trust on, nothing listed: a container proxy isn't (today's behaviour)", trust: true, peer: "172.18.0.5:5000",
			xff: "203.0.113.9", proto: "https", host: "stayarr.example.test", client: "172.18.0.5"},
		{name: "a listed container proxy is believed", trust: true, list: []string{docker}, peer: "172.18.0.5:5000",
			xff: "203.0.113.9", proto: "https", host: "stayarr.example.test", client: "203.0.113.9", https: true, origin: true},
		{name: "a listed proxy over plain HTTP: no Secure", trust: true, list: []string{docker}, peer: "172.18.0.5:5000",
			xff: "203.0.113.9", proto: "http", client: "203.0.113.9"},
		{name: "listed, but trust off", list: []string{docker}, peer: "172.18.0.5:5000",
			xff: "203.0.113.9", proto: "https", host: "stayarr.example.test", client: "172.18.0.5"},
		{name: "a stranger's spoofed headers are ignored", trust: true, list: []string{docker}, peer: "198.51.100.66:5000",
			xff: "203.0.113.9", proto: "https", host: "stayarr.example.test", client: "198.51.100.66"},
		{name: "a stranger on the LAN, outside the listed network", trust: true, list: []string{docker}, peer: "172.19.0.7:5000",
			xff: "127.0.0.1", proto: "https", host: "stayarr.example.test", client: "172.19.0.7"},
		{name: "a client's own X-Forwarded-For left of the proxy's entry", trust: true, list: []string{docker}, peer: "172.18.0.5:5000",
			xff: "192.0.2.1, 203.0.113.9", client: "203.0.113.9"},
		{name: "the address it gave can't be a trusted one to dodge its limit", trust: true, list: []string{docker}, peer: "172.18.0.5:5000",
			xff: "172.18.0.9, 203.0.113.9", client: "203.0.113.9"},
		{name: "STAYARR_TRUSTED_PROXIES replaces the list", trust: true, list: []string{"192.0.2.10"}, env: []string{docker},
			peer: "172.18.0.5:5000", xff: "203.0.113.9", proto: "https", client: "203.0.113.9", https: true},
		{name: "the saved list doesn't count while the variable is set", trust: true, list: []string{"192.0.2.10"}, env: []string{docker},
			peer: "192.0.2.10:5000", xff: "203.0.113.9", proto: "https", client: "192.0.2.10"},
		// What the docs warn of: a listed Docker network holds its gateway,
		// which Docker forwards some clients from, after what they sent.
		{name: "a listed network trusts its gateway: a forwarded client names itself", trust: true, list: []string{docker},
			peer: "172.18.0.2:40000", xff: "192.0.2.10, 172.18.0.1", client: "192.0.2.10"},
		{name: "the proxy's own address listed: that client is the gateway", trust: true, list: []string{"172.18.0.2"},
			peer: "172.18.0.2:40000", xff: "192.0.2.10, 172.18.0.1", client: "172.18.0.1"},
		{name: "IPv4 written as IPv6 by a dual-stack listener", trust: true, list: []string{docker}, peer: "[::ffff:172.18.0.5]:5000",
			xff: "203.0.113.9", proto: "https", client: "203.0.113.9", https: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			s := proxyServer(t, tc.trust, tc.list, tc.env)
			r := httptest.NewRequest(http.MethodPost, "http://backend:6262/api/v1/auth/login", nil)
			r.RemoteAddr = tc.peer
			if tc.xff != "" {
				r.Header.Set("X-Forwarded-For", tc.xff)
			}
			if tc.proto != "" {
				r.Header.Set("X-Forwarded-Proto", tc.proto)
			}
			if tc.host != "" {
				r.Header.Set("X-Forwarded-Host", tc.host)
			}
			if got := s.clientIP(r); got != tc.client {
				t.Errorf("clientIP = %s, want %s", got, tc.client)
			}
			if got := s.isHTTPS(r); got != tc.https {
				t.Errorf("isHTTPS = %v, want %v", got, tc.https)
			}
			if got := s.sameOrigin(r, "https://stayarr.example.test"); got != tc.origin {
				t.Errorf("sameOrigin = %v, want %v", got, tc.origin)
			}
			w := httptest.NewRecorder()
			s.setSessionCookie(w, r, "token")
			if c := w.Result().Cookies(); len(c) != 1 || c[0].Secure != tc.https {
				t.Errorf("session cookie = %+v, want Secure %v", c, tc.https)
			}
		})
	}
}

// TestHTTPSWithoutAProxy: a TLS connection is HTTPS whatever the headers.
func TestHTTPSWithoutAProxy(t *testing.T) {
	t.Parallel()
	s := proxyServer(t, false, nil, nil)
	r := httptest.NewRequest(http.MethodGet, "https://stayarr.example.test/", nil)
	r.RemoteAddr = "198.51.100.66:5000"
	r.TLS = &tls.ConnectionState{}
	r.Header.Set("X-Forwarded-Proto", "http")
	if !s.isHTTPS(r) {
		t.Fatal("a TLS connection isn't HTTPS")
	}
}

// TestTrustedProxiesCached: the list is parsed once, and again only when
// the saved entries change.
func TestTrustedProxiesCached(t *testing.T) {
	t.Parallel()
	s := proxyServer(t, true, []string{"172.18.0.0/16"}, nil)
	r := httptest.NewRequest(http.MethodGet, "/api/v1/system/status", nil)
	r.RemoteAddr = "172.18.0.5:5000"
	if _, ok := s.fromTrustedProxy(r); !ok {
		t.Fatal("a listed proxy isn't trusted")
	}
	first := s.proxyList.Load()
	if _, ok := s.fromTrustedProxy(r); !ok || s.proxyList.Load() != first {
		t.Fatal("the list was parsed again though nothing changed")
	}
	g, err := s.Settings.General(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	g.Security.TrustedProxies = []string{"172.18.0.2"}
	if err := s.Settings.SaveGeneral(context.Background(), g); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.fromTrustedProxy(r); ok || s.proxyList.Load() == first {
		t.Fatal("the old list was still used after it changed")
	}
}

// TestCalendarLinkBehindAProxy: the calendar feed's link says https when
// the request came through a trusted proxy over HTTPS, as baseURL does.
func TestCalendarLinkBehindAProxy(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		trust bool
		want  string
	}{
		{true, "https://stayarr.example.test"},
		{false, "http://stayarr.example.test"},
	} {
		s := proxyServer(t, tc.trust, nil, nil)
		r := httptest.NewRequest(http.MethodGet, "http://stayarr.example.test/api/v1/forecast/calendar-link", nil)
		r.RemoteAddr = "127.0.0.1:5000"
		r.Header.Set("X-Forwarded-Proto", "https")
		if got := s.publicBase(r); got != tc.want {
			t.Errorf("trust %v: publicBase = %s, want %s", tc.trust, got, tc.want)
		}
	}
}
