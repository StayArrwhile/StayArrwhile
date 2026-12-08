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
//
// What is a service's own is decided by its address as the owner set it
// up. Set up by name, that name is dialled as it is, and a local address
// the name has in DNS when a link is fetched counts as the service's own.
// So whoever answers for that name decides what is "own": set up a name
// you trust, or an address.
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
	"time"
)

// ErrLocal is a handed link that points to this machine or the local
// network, and isn't the address set up for the service.
var ErrLocal = errors.New("it points to this machine or your own network, where a link a service hands over " +
	"may only reach the address you set up for that service; if the link is the service's own, set the service up with the address the link uses")

// ErrNotWeb is a handed link that isn't http or https, so where it leads
// can't be checked.
var ErrNotWeb = errors.New("it isn't an http or https link, so where it leads can't be checked, and it wasn't fetched")

var (
	sharedSpace = netip.MustParsePrefix("100.64.0.0/10") // carrier-grade NAT, and some clouds' metadata
	thisNetwork = netip.MustParsePrefix("0.0.0.0/8")
	siteLocal   = netip.MustParsePrefix("fec0::/10") // IPv6's old private range, still routed on some networks
	nat64       = netip.MustParsePrefix("64:ff9b::/96")
	nat64Local  = netip.MustParsePrefix("64:ff9b:1::/48")
	sixToFour   = netip.MustParsePrefix("2002::/16")
	metadataV6  = netip.MustParseAddr("fd00:ec2::254")
	wireServer  = netip.MustParseAddr("168.63.129.16") // a cloud's host agent, reachable from every machine on it
)

// Local reports whether a is an address a handed link may not reach:
// loopback, a private network (10/8, 172.16/12, 192.168/16, fc00::/7,
// fec0::/10), link-local (169.254/16 with the cloud metadata address,
// fe80::/10), shared address space (100.64/10), 0.0.0.0/8, multicast, a
// cloud's host agent (168.63.129.16), or a NAT64 or 6to4 address that
// carries any of those.
func Local(a netip.Addr) bool {
	a = a.Unmap().WithZone("")
	if v4, ok := embedded(a); ok && Local(v4) {
		return true
	}
	return !a.IsValid() || a.IsLoopback() || a.IsPrivate() || a.IsLinkLocalUnicast() || a.IsLinkLocalMulticast() ||
		a.IsMulticast() || a.IsUnspecified() || sharedSpace.Contains(a) || thisNetwork.Contains(a) || siteLocal.Contains(a) ||
		a == metadataV6 || a == wireServer
}

// embedded is the IPv4 address a NAT64 or 6to4 address carries: NAT64's in
// its last 32 bits (as DNS64 writes them), 6to4's in the 32 bits after
// 2002::/16.
func embedded(a netip.Addr) (netip.Addr, bool) {
	if !a.Is6() {
		return netip.Addr{}, false
	}
	b := a.As16()
	switch {
	case nat64.Contains(a) || nat64Local.Contains(a):
		return netip.AddrFrom4([4]byte(b[12:16])), true
	case sixToFour.Contains(a):
		return netip.AddrFrom4([4]byte(b[2:6])), true
	}
	return netip.Addr{}, false
}

// How a dial tries a name's addresses: the next one starts when one fails
// or after fallbackDelay without an answer, the first to connect wins, and
// all share one dialTimeout (the standard library's dialler, and httpx's).
const (
	fallbackDelay = 300 * time.Millisecond
	dialTimeout   = 10 * time.Second
	// prefixesTTL is how long this machine's own prefixes are kept before
	// they are read again (a new lease, a VPN coming up).
	prefixesTTL = 30 * time.Second
)

// Transports hands out guarded transports, one per set of allowed
// addresses. The zero value is ready to use.
type Transports struct {
	// Resolve looks a host up (net.DefaultResolver when nil; tests set it).
	Resolve func(ctx context.Context, host string) ([]netip.Addr, error)
	// Interfaces lists this machine's own network prefixes (its network
	// interfaces' when nil; tests set it). An address inside one is this
	// machine or its own network, whatever its range: its public or global
	// IPv6 address, and its IPv6 neighbours.
	Interfaces func() ([]netip.Prefix, error)

	mu         sync.Mutex
	made       map[string]http.RoundTripper
	prefixes   []netip.Prefix
	prefixesAt time.Time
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
		c.DialContext = g.dialContext
		rt = &roundTripper{g: g, next: c}
	} else {
		rt = &roundTripper{g: g, next: base, always: true}
	}
	if ts.made == nil {
		ts.made = map[string]http.RoundTripper{}
	}
	ts.made[key] = rt
	return rt
}

func (ts *Transports) guard(allowed []string) *guard {
	g := &guard{allowed: map[string]bool{}, resolve: ts.Resolve, prefixes: ts.ownPrefixes}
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

// ownPrefixes are this machine's own network prefixes, read again after
// prefixesTTL. If they can't be read, the last ones read are kept.
func (ts *Transports) ownPrefixes() []netip.Prefix {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	if !ts.prefixesAt.IsZero() && time.Since(ts.prefixesAt) < prefixesTTL {
		return ts.prefixes
	}
	read := ts.Interfaces
	if read == nil {
		read = interfacePrefixes
	}
	if list, err := read(); err == nil {
		// A new slice: guards are reading the old one.
		fresh := make([]netip.Prefix, 0, len(list))
		for _, p := range list {
			// No network is this wide: a tunnel's catch-all would make every
			// address this machine's own.
			widest := 16
			if p.Addr().Is4() {
				widest = 8
			}
			if p.IsValid() && p.Bits() >= widest {
				fresh = append(fresh, p.Masked())
			}
		}
		ts.prefixes = fresh
	}
	ts.prefixesAt = time.Now()
	return ts.prefixes
}

// interfacePrefixes are the prefixes of this machine's network interfaces.
func interfacePrefixes() ([]netip.Prefix, error) {
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return nil, err
	}
	var out []netip.Prefix
	for _, ia := range addrs {
		ipn, ok := ia.(*net.IPNet)
		if !ok {
			continue
		}
		a, ok := netip.AddrFromSlice(ipn.IP)
		if !ok {
			continue
		}
		a = a.Unmap().WithZone("")
		ones, bits := ipn.Mask.Size()
		if a.Is4() && bits == 128 {
			ones -= 96
		}
		if p, err := a.Prefix(ones); err == nil {
			out = append(out, p)
		}
	}
	return out, nil
}

// guard is one service's check.
type guard struct {
	allowed  map[string]bool // host:port, lower case
	resolve  func(ctx context.Context, host string) ([]netip.Addr, error)
	prefixes func() []netip.Prefix
	dial     func(ctx context.Context, network, addr string) (net.Conn, error)
	proxy    func(*http.Request) (*url.URL, error)
}

// viaProxy marks a request's context with the proxy (host:port) it goes
// through: the proxy is dialled for it, and only for it.
type viaProxy struct{}

// local reports whether a is this machine or the local network: Local, or
// inside one of this machine's own prefixes.
func (g *guard) local(a netip.Addr) bool {
	a = a.Unmap().WithZone("")
	if Local(a) {
		return true
	}
	for _, p := range g.prefixes() {
		if p.Contains(a) {
			return true
		}
	}
	return false
}

// dialContext dials addr ("host:port") only at addresses the service may
// reach: its own, or any that isn't local.
func (g *guard) dialContext(ctx context.Context, network, addr string) (net.Conn, error) {
	hp := strings.ToLower(addr)
	// The service's address as set up is dialled as it is (see the package
	// comment), and so is the proxy a request goes through.
	if proxy, _ := ctx.Value(viaProxy{}).(string); g.allowed[hp] || (proxy != "" && proxy == hp) {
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
	var reach []netip.Addr
	for _, a := range addrs {
		if !g.local(a) || g.allowedAt(ctx, a, port) {
			reach = append(reach, a)
		}
	}
	if len(reach) == 0 {
		if len(addrs) == 0 {
			return nil, fmt.Errorf("%s: no address", host)
		}
		return nil, fmt.Errorf("%s: %w", host, ErrLocal)
	}
	return g.race(ctx, network, port, reach)
}

// race dials addrs in turn: the next starts when one fails, or after
// fallbackDelay without an answer, and the first to connect wins. All of
// them share one dialTimeout; the others are stopped, and one that
// connects late is closed.
func (g *guard) race(ctx context.Context, network, port string, addrs []netip.Addr) (net.Conn, error) {
	ctx, cancel := context.WithTimeout(ctx, dialTimeout)
	defer cancel()
	type result struct {
		c   net.Conn
		err error
	}
	results := make(chan result, len(addrs))
	next, running := 0, 0
	start := func() {
		a := addrs[next]
		next++
		running++
		go func() {
			c, err := g.dial(ctx, network, net.JoinHostPort(a.String(), port))
			results <- result{c, err}
		}()
	}
	start()
	fallback := time.NewTimer(fallbackDelay)
	defer fallback.Stop()
	var last error
	for running > 0 {
		select {
		case r := <-results:
			running--
			if r.err == nil {
				go func(n int) { // the rest, stopped by cancel; close any that connected
					for range n {
						if late := <-results; late.c != nil {
							_ = late.c.Close()
						}
					}
				}(running)
				return r.c, nil
			}
			last = r.err
			if next < len(addrs) {
				start()
				fallback.Reset(fallbackDelay)
			}
		case <-fallback.C:
			if next < len(addrs) {
				start()
				fallback.Reset(fallbackDelay)
			}
		}
	}
	return nil, last
}

// check refuses u by name: it must be http or https, and every address its
// host has must be one the service may reach. It is used where the dial
// can't be watched (through an environment proxy, or a base that isn't an
// *http.Transport).
func (g *guard) check(ctx context.Context, u *url.URL) error {
	if s := strings.ToLower(u.Scheme); s != "http" && s != "https" {
		return fmt.Errorf("%s: %w", u.Redacted(), ErrNotWeb)
	}
	hp := hostPort(u.String())
	if hp == "" {
		return fmt.Errorf("%s names no host, so it wasn't fetched", u.Redacted())
	}
	if g.allowed[hp] {
		return nil
	}
	host, port, _ := net.SplitHostPort(hp)
	addrs, err := g.lookup(ctx, host)
	if err != nil {
		return fmt.Errorf("%s can't be looked up here, so whether it is on your own network can't be told, and it wasn't fetched: %w", host, err)
	}
	for _, a := range addrs {
		if g.local(a) && !g.allowedAt(ctx, a, port) {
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
	always bool // check by name before every request
}

func (rt *roundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	proxy := ""
	if rt.g.proxy != nil {
		if pu, err := rt.g.proxy(req); err == nil && pu != nil {
			proxy = hostPort(pu.String())
		}
	}
	if rt.always || proxy != "" {
		if err := rt.g.check(req.Context(), req.URL); err != nil {
			if req.Body != nil {
				_ = req.Body.Close()
			}
			return nil, err
		}
	}
	if proxy != "" {
		req = req.WithContext(context.WithValue(req.Context(), viaProxy{}, proxy))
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
