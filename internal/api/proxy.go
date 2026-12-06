package api

import (
	"context"
	"net"
	"net/http"
	"net/netip"
	"strings"

	"github.com/stayarrwhile/stayarrwhile/internal/proxytrust"
)

// trustedProxies says whether forwarded headers are believed at all
// (Settings · General · Trust reverse-proxy headers) and, when they are,
// from which proxies beyond loopback: STAYARR_TRUSTED_PROXIES when it is
// set, else the saved list.
func (s *Server) trustedProxies(ctx context.Context) (proxytrust.List, bool) {
	g, err := s.Settings.General(ctx)
	if err != nil || !g.Security.TrustProxyHeaders {
		return nil, false
	}
	entries := g.Security.TrustedProxies
	if _, ok := s.cfg.FromEnv["trusted_proxies"]; ok {
		entries = s.cfg.TrustedProxies
	}
	key := strings.Join(entries, "\n")
	if c := s.proxyList.Load(); c != nil && c.from == key {
		return c.list, true
	}
	l, err := proxytrust.Parse(entries)
	if err != nil {
		// Both are checked before they are kept; were one to stop
		// reading, loopback alone is still trusted.
		l = nil
	}
	s.proxyList.Store(&parsedProxies{from: key, list: l})
	return l, true
}

// parsedProxies is the trusted proxies list as parsed, kept until the
// entries it was read from change.
type parsedProxies struct {
	from string
	list proxytrust.List
}

// fromTrustedProxy reports whether r came straight from a proxy whose
// forwarded headers are believed: trust is on and the connection is from
// loopback or a listed proxy. It returns the list, for reading
// X-Forwarded-For.
func (s *Server) fromTrustedProxy(r *http.Request) (proxytrust.List, bool) {
	l, on := s.trustedProxies(r.Context())
	if !on {
		return nil, false
	}
	peer, ok := peerAddr(r)
	if !ok || !l.Trusts(peer) {
		return nil, false
	}
	return l, true
}

// peerAddr is the address the connection came from.
func peerAddr(r *http.Request) (netip.Addr, bool) {
	ap, err := netip.ParseAddrPort(r.RemoteAddr)
	if err == nil {
		return ap.Addr().Unmap(), true
	}
	a, err := netip.ParseAddr(r.RemoteAddr)
	return a.Unmap(), err == nil
}

// clientIP returns the caller's address: the connection's, or, from a
// trusted proxy, the first address in X-Forwarded-For, read from the
// right, that isn't a trusted proxy. Sign-in limits count per this address.
func (s *Server) clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	fwd := r.Header.Values("X-Forwarded-For")
	if len(fwd) == 0 {
		return host
	}
	if l, ok := s.fromTrustedProxy(r); ok {
		peer, _ := peerAddr(r)
		return l.ClientIP(peer, fwd).String()
	}
	return host
}

// isHTTPS reports whether the request reached StayArrwhile over HTTPS:
// directly, or through a trusted proxy that says so.
func (s *Server) isHTTPS(r *http.Request) bool {
	if r.TLS != nil {
		return true
	}
	if _, ok := s.fromTrustedProxy(r); !ok {
		return false
	}
	return strings.EqualFold(strings.TrimSpace(r.Header.Get("X-Forwarded-Proto")), "https")
}
