// Package fetchguard keeps the fetch of a URL StayArrwhile was handed (a
// release's download link in an indexer's results, a subtitle provider's
// download link or API address, a redirect from either) off this machine
// and the local network. Such a link may reach a local address only when
// it is the address the owner set up for that service: an indexer on the
// LAN still hands out links to itself.
//
// The check is made as each connection is dialled, on the address dialled,
// so a redirect is checked at every hop and a name that answers one
// address when looked up and another when dialled can't slip past. Each
// set of allowed addresses gets its own connection pool, so a connection
// opened to one service's own address is never reused for another's.
package fetchguard

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"sync"
)

// ErrLocal is a handed link that points to this machine or the local
// network, and isn't the address set up for the service.
var ErrLocal = errors.New("it points to this machine or your own network, where a link a service hands over " +
	"may only reach the address you set up for that service; if the link is the service's own, set the service up with the address the link uses")

var (
	sharedSpace = netip.MustParsePrefix("100.64.0.0/10") // carrier-grade NAT, and some clouds' metadata
	thisNetwork = netip.MustParsePrefix("0.0.0.0/8")
	metadataV6  = netip.MustParseAddr("fd00:ec2::254")
)

// Local reports whether a is an address a handed link may not reach:
// loopback, a private network (10/8, 172.16/12, 192.168/16, fc00::/7),
// link-local (169.254/16 with the cloud metadata address, fe80::/10),
// shared address space (100.64/10), 0.0.0.0/8, or multicast.
func Local(a netip.Addr) bool {
	a = a.Unmap().WithZone("")
	return !a.IsValid() || a.IsLoopback() || a.IsPrivate() || a.IsLinkLocalUnicast() || a.IsLinkLocalMulticast() ||
		a.IsMulticast() || a.IsUnspecified() || sharedSpace.Contains(a) || thisNetwork.Contains(a) || a == metadataV6
}

// Transports hands out guarded transports, one per set of allowed
// addresses. The zero value is ready to use.
type Transports struct {
	// Resolve looks a host up (net.DefaultResolver when nil; tests set it).
	Resolve func(ctx context.Context, host string) ([]netip.Addr, error)

	mu   sync.Mutex
	made map[string]http.RoundTripper
}

// For returns base guarded for a service whose own addresses are allowed
// (URLs, or host:port): a handed link may reach a local address only at
// one of those, by name or by an address its name has. A base that isn't
// an *http.Transport (a test's) gets the same check by name before each
// request instead.
func (ts *Transports) For(base http.RoundTripper, allowed ...string) http.RoundTripper {
	if base == nil {
		base = http.DefaultTransport
	}
	g := ts.guard(allowed)
	keys := make([]string, 0, len(g.allowed))
	for k := range g.allowed {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	key := fmt.Sprintf("%p|%s", base, strings.Join(keys, ","))
	ts.mu.Lock()
	defer ts.mu.Unlock()
	if rt, ok := ts.made[key]; ok {
		return rt
	}
	var rt http.RoundTripper
	if t, ok := base.(*http.Transport); ok {
		c := t.Clone()
		g.dial = t.DialContext
		if g.dial == nil {
			g.dial = (&net.Dialer{}).DialContext
		}
		g.proxy = c.Proxy
		g.proxies = proxyAddrs(c.Proxy)
		c.DialContext = g.dialContext
		rt = &roundTripper{g: g, next: c, byName: c.Proxy != nil}
	} else {
		rt = &roundTripper{g: g, next: base, byName: true, always: true}
	}
	if ts.made == nil {
		ts.made = map[string]http.RoundTripper{}
	}
	ts.made[key] = rt
	return rt
}

// Check refuses a link that something other than StayArrwhile will fetch
// (a download client given a release's link) by the same rule, by name.
func (ts *Transports) Check(ctx context.Context, link string, allowed ...string) error {
	u, err := url.Parse(link)
	if err != nil {
		return fmt.Errorf("that link can't be read: %w", err)
	}
	return ts.guard(allowed).check(ctx, u)
}

func (ts *Transports) guard(allowed []string) *guard {
	g := &guard{allowed: map[string]bool{}, resolve: ts.Resolve}
	if g.resolve == nil {
		g.resolve = func(ctx context.Context, host string) ([]netip.Addr, error) {
			return net.DefaultResolver.LookupNetIP(ctx, "ip", host)
		}
	}
	for _, a := range allowed {
		if hp := hostPort(a); hp != "" {
			g.allowed[hp] = true
		}
	}
	return g
}

// guard is one service's check.
type guard struct {
	allowed map[string]bool // host:port, lower case
	resolve func(ctx context.Context, host string) ([]netip.Addr, error)
	dial    func(ctx context.Context, network, addr string) (net.Conn, error)
	proxy   func(*http.Request) (*url.URL, error)
	proxies map[string]bool // the environment's proxies, dialled in place of the target
}

// dialContext dials addr ("host:port") only at addresses the service may
// reach: its own, or any that isn't local.
func (g *guard) dialContext(ctx context.Context, network, addr string) (net.Conn, error) {
	hp := strings.ToLower(addr)
	if g.allowed[hp] || g.proxies[hp] {
		return g.dial(ctx, network, addr)
	}
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, err
	}
	addrs, err := g.lookup(ctx, host)
	if err != nil {
		return nil, err
	}
	var last error
	for _, a := range addrs {
		if Local(a) && !g.allowedAt(ctx, a, port) {
			last = fmt.Errorf("%s: %w", host, ErrLocal)
			continue
		}
		c, err := g.dial(ctx, network, net.JoinHostPort(a.String(), port))
		if err == nil {
			return c, nil
		}
		last = err
	}
	if last == nil {
		last = fmt.Errorf("%s: no address", host)
	}
	return nil, last
}

// check refuses u by name: every address its host has must be one the
// service may reach. It is used where the dial can't be watched (through
// an environment proxy, or a base that isn't an *http.Transport).
func (g *guard) check(ctx context.Context, u *url.URL) error {
	hp := hostPort(u.String())
	if hp == "" || g.allowed[hp] {
		return nil
	}
	host, port, _ := net.SplitHostPort(hp)
	addrs, err := g.lookup(ctx, host)
	if err != nil {
		return err
	}
	for _, a := range addrs {
		if Local(a) && !g.allowedAt(ctx, a, port) {
			return fmt.Errorf("%s: %w", host, ErrLocal)
		}
	}
	return nil
}

// allowedAt reports whether a:port is one of the service's own addresses,
// written by name: the owner may set up "jackett.lan" and be handed links
// to the address it has.
func (g *guard) allowedAt(ctx context.Context, a netip.Addr, port string) bool {
	a = a.Unmap().WithZone("")
	for hp := range g.allowed {
		host, p, err := net.SplitHostPort(hp)
		if err != nil || p != port {
			continue
		}
		own, err := g.lookup(ctx, host)
		if err == nil && slices.Contains(own, a) {
			return true
		}
	}
	return false
}

func (g *guard) lookup(ctx context.Context, host string) ([]netip.Addr, error) {
	if a, err := netip.ParseAddr(strings.Trim(host, "[]")); err == nil {
		return []netip.Addr{a.Unmap().WithZone("")}, nil
	}
	addrs, err := g.resolve(ctx, host)
	for i := range addrs {
		addrs[i] = addrs[i].Unmap().WithZone("")
	}
	return addrs, err
}

type roundTripper struct {
	g      *guard
	next   http.RoundTripper
	byName bool // check by name when the request goes through a proxy
	always bool // check by name before every request
}

func (rt *roundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	viaProxy := false
	if rt.byName && !rt.always && rt.g.proxy != nil {
		if pu, err := rt.g.proxy(req); err == nil && pu != nil {
			viaProxy = true
		}
	}
	if rt.always || viaProxy {
		if err := rt.g.check(req.Context(), req.URL); err != nil {
			if req.Body != nil {
				_ = req.Body.Close()
			}
			return nil, err
		}
	}
	return rt.next.RoundTrip(req)
}

// CloseIdleConnections passes through, so a client can drop kept-alive
// connections that went dead.
func (rt *roundTripper) CloseIdleConnections() {
	if c, ok := rt.next.(interface{ CloseIdleConnections() }); ok {
		c.CloseIdleConnections()
	}
}

// proxyAddrs are the proxies the environment names, as host:port.
func proxyAddrs(proxy func(*http.Request) (*url.URL, error)) map[string]bool {
	out := map[string]bool{}
	if proxy == nil {
		return out
	}
	for _, scheme := range []string{"http", "https"} {
		pu, err := proxy(&http.Request{URL: &url.URL{Scheme: scheme, Host: "example.com"}})
		if err == nil && pu != nil {
			if hp := hostPort(pu.String()); hp != "" {
				out[hp] = true
			}
		}
	}
	return out
}

// hostPort is a URL's (or a host:port's) host and port, lower case, with
// the scheme's port when none is written; "" when it has no host.
func hostPort(s string) string {
	s = strings.TrimSpace(s)
	if !strings.Contains(s, "://") {
		s = "http://" + s
	}
	u, err := url.Parse(s)
	if err != nil || u.Hostname() == "" {
		return ""
	}
	port := u.Port()
	if port == "" {
		switch strings.ToLower(u.Scheme) {
		case "https":
			port = "443"
		case "http":
			port = "80"
		case "socks5", "socks5h":
			port = "1080"
		default:
			return ""
		}
	}
	return strings.ToLower(net.JoinHostPort(u.Hostname(), port))
}
