package fetchguard

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"testing"
)

func TestLocal(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		addr  string
		local bool
	}{
		{"127.0.0.1", true}, {"127.8.9.10", true}, {"::1", true},
		{"10.1.2.3", true}, {"172.16.0.1", true}, {"172.17.0.1", true}, {"172.31.255.254", true}, {"192.168.1.20", true},
		{"169.254.169.254", true}, {"fe80::1", true}, {"fd00:ec2::254", true}, {"fd12:3456::1", true},
		{"100.64.0.1", true}, {"100.100.100.200", true}, {"0.0.0.0", true}, {"0.1.2.3", true}, {"::", true},
		{"224.0.0.1", true}, {"ff02::1", true}, {"::ffff:192.168.1.20", true}, {"::ffff:127.0.0.1", true},
		// IPv6's old private range, and a cloud's host agent.
		{"fec0::1", true}, {"168.63.129.16", true},
		// NAT64 and 6to4 addresses, by the IPv4 address they carry.
		{"64:ff9b::7f00:1", true}, {"64:ff9b::a01:203", true}, {"64:ff9b:1::c0a8:114", true}, {"2002:7f00:1::1", true},
		{"2002:a9fe:a9fe::1", true}, {"64:ff9b::c000:20a", false}, {"64:ff9b:1::cb00:7109", false}, {"2002:c000:20a::1", false},
		{"192.0.2.10", false}, {"203.0.113.9", false}, {"172.32.0.1", false}, {"8.8.8.8", false}, {"2001:db8::1", false},
		{"::ffff:203.0.113.9", false}, {"168.63.129.17", false},
	} {
		if got := Local(netip.MustParseAddr(c.addr)); got != c.local {
			t.Errorf("Local(%s) = %v, want %v", c.addr, got, c.local)
		}
	}
}

// server answers "own" or "other", or redirects where asked.
func server(t *testing.T, name string) *httptest.Server {
	t.Helper()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if to := r.URL.Query().Get("to"); to != "" {
			http.Redirect(w, r, to, http.StatusFound)
			return
		}
		_, _ = io.WriteString(w, name)
	}))
	t.Cleanup(s.Close)
	return s
}

func get(t *testing.T, rt http.RoundTripper, link string) (string, error) {
	t.Helper()
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, link, nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := (&http.Client{Transport: rt}).Do(req)
	if err != nil {
		return "", err
	}
	defer func() { _ = resp.Body.Close() }()
	b, _ := io.ReadAll(resp.Body)
	return string(b), nil
}

// names answers the test's host names, so nothing asks a real resolver.
func names(m map[string]string) func(context.Context, string) ([]netip.Addr, error) {
	return func(_ context.Context, host string) ([]netip.Addr, error) {
		if a, ok := m[host]; ok {
			return []netip.Addr{netip.MustParseAddr(a)}, nil
		}
		return nil, &net.DNSError{Err: "no such host", Name: host, IsNotFound: true}
	}
}

// The service's own local address is reached, by its address or by its
// name; another local address isn't, straight or after a redirect from
// the service's own; and a public one is.
func TestAHandedLinkReachesOnlyTheServicesOwnLocalAddress(t *testing.T) {
	t.Parallel()
	own, other := server(t, "own"), server(t, "other")
	ownPort, otherPort := port(t, own), port(t, other)
	ts := &Transports{Resolve: names(map[string]string{"jackett.lan": "127.0.0.1", "public.test": "192.0.2.10", "rebound.test": "127.0.0.1"})}

	// What a dial would reach is recorded, not made, for a public address.
	var dialled []string
	base := http.DefaultTransport.(*http.Transport).Clone()
	inner := base.DialContext
	base.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		dialled = append(dialled, addr)
		if strings.HasPrefix(addr, "192.0.2.") {
			return nil, errors.New("recorded")
		}
		return inner(ctx, network, addr)
	}
	for _, ownAs := range []string{own.URL, "http://jackett.lan:" + ownPort} {
		rt := ts.For(base, ownAs+"/api/v2.0/indexers/x/results/torznab")
		if body, err := get(t, rt, own.URL+"/dl/1.torrent"); err != nil || body != "own" {
			t.Errorf("own set up as %s: the own address: %q, %v", ownAs, body, err)
		}
		for _, link := range []string{
			other.URL + "/dl/1.torrent",
			own.URL + "/?to=" + url.QueryEscape(other.URL+"/dl/1.torrent"),
			"http://rebound.test:" + otherPort + "/dl/1.torrent",
		} {
			if _, err := get(t, rt, link); !errors.Is(err, ErrLocal) {
				t.Errorf("own set up as %s: %s: %v, want ErrLocal", ownAs, link, err)
			}
		}
		dialled = nil
		if _, err := get(t, rt, "http://public.test/dl/1.torrent"); err == nil || !strings.Contains(err.Error(), "recorded") || len(dialled) != 1 || dialled[0] != "192.0.2.10:80" {
			t.Errorf("own set up as %s: a public link: %v, dialled %v", ownAs, err, dialled)
		}
	}
	// No own address: every local one is refused.
	if _, err := get(t, ts.For(base), own.URL); !errors.Is(err, ErrLocal) {
		t.Errorf("nothing set up: %v, want ErrLocal", err)
	}
	// One transport per set of own addresses: a connection to one service's
	// own address is never reused for another.
	if ts.For(base, own.URL) != ts.For(base, own.URL+"/other/path") || ts.For(base, own.URL) == ts.For(base, other.URL) {
		t.Error("transports aren't kept per set of own addresses")
	}
}

// A base that isn't an *http.Transport is checked by name: only http and
// https, and no local address but the service's own.
func TestCheckedByName(t *testing.T) {
	t.Parallel()
	own, other := server(t, "own"), server(t, "other")
	ts := &Transports{Resolve: names(map[string]string{"public.test": "192.0.2.10"})}
	called := 0
	base := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		called++
		return http.DefaultTransport.RoundTrip(r)
	})
	rt := ts.For(base, own.URL)
	if body, err := get(t, rt, own.URL); err != nil || body != "own" {
		t.Fatalf("own: %q %v", body, err)
	}
	if _, err := get(t, rt, other.URL); !errors.Is(err, ErrLocal) || called != 1 {
		t.Fatalf("other: %v, base called %d times", err, called)
	}
	for _, link := range []string{"ftp://127.0.0.1/x.nzb", "gopher://192.0.2.10/x", "//127.0.0.1/x.nzb", "file:///etc/passwd", "ws://127.0.0.1/x"} {
		req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, link, nil)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := rt.RoundTrip(req); !errors.Is(err, ErrNotWeb) {
			t.Errorf("%s: %v, want ErrNotWeb", link, err)
		}
	}
	if called != 1 {
		t.Errorf("the base was called %d times, want once", called)
	}
}

// Through an environment proxy the proxy is dialled, wherever it is, and
// the target is checked by name.
func TestThroughAProxy(t *testing.T) {
	t.Parallel()
	var mu sync.Mutex
	var asked []string
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		asked = append(asked, r.URL.String())
		mu.Unlock()
		_, _ = io.WriteString(w, "via proxy")
	}))
	t.Cleanup(proxy.Close)
	pu, _ := url.Parse(proxy.URL)
	base := http.DefaultTransport.(*http.Transport).Clone()
	base.Proxy = http.ProxyURL(pu)
	ts := &Transports{Resolve: names(map[string]string{"public.test": "192.0.2.10", "nas.lan": "192.168.1.20"})}
	rt := ts.For(base)
	if body, err := get(t, rt, "http://public.test/x.torrent"); err != nil || body != "via proxy" {
		t.Fatalf("a public link through the proxy: %q %v", body, err)
	}
	if _, err := get(t, rt, "http://nas.lan/x.torrent"); !errors.Is(err, ErrLocal) {
		t.Fatalf("a local link through the proxy: %v", err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(asked) != 1 || asked[0] != "http://public.test/x.torrent" {
		t.Fatalf("the proxy was asked for %v", asked)
	}
}

func port(t *testing.T, s *httptest.Server) string {
	t.Helper()
	u, _ := url.Parse(s.URL)
	return u.Port()
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
