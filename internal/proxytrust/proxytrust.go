// Package proxytrust decides whose forwarded headers StayArrwhile
// believes. When the owner turns on "Trust reverse-proxy headers", a
// request straight from loopback, or from an address or range they list
// (Settings · General · Security, or STAYARR_TRUSTED_PROXIES), may say who
// the client is (X-Forwarded-For), whether it came over HTTPS
// (X-Forwarded-Proto) and the address it used (X-Forwarded-Host). Anyone
// else's are ignored, so a stranger can't claim to be someone else.
package proxytrust

import (
	"fmt"
	"net/netip"
	"strings"
	"unicode"
)

// MaxEntries caps the list: a few proxies, not a firewall.
const MaxEntries = 32

// A range trusts every address in it, so it must hold only proxies. The
// widest allowed are a /8 for IPv4 and a /16 for IPv6, and fc00::/7 (the
// private IPv6 addresses). With at most MaxEntries of them, no list can
// cover every address either.
const (
	widestIPv4 = 8
	widestIPv6 = 16
)

var uniqueLocal = netip.MustParsePrefix("fc00::/7")

// maxHops caps how many X-Forwarded-For entries are read: a chain of
// proxies is a few long, and a client can send a header of up to the
// server's 1 MB.
const maxHops = MaxEntries + 1

// List is the trusted proxies beyond loopback, as ranges (an address is
// a range of one).
type List []netip.Prefix

// Split reads a list written on one line, as STAYARR_TRUSTED_PROXIES is:
// entries separated by commas or spaces.
func Split(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool { return r == ',' || unicode.IsSpace(r) })
}

// Parse reads the entries: each an address (172.30.0.2, fd00::5) or a
// range of proxies (172.30.0.0/28). Empty entries are skipped. It refuses,
// in plain words, anything else, a range wider than a /8 (IPv4) or a /16
// (IPv6, fc00::/7 allowed), and a list longer than MaxEntries.
func Parse(entries []string) (List, error) {
	var out List
	for _, e := range entries {
		e = strings.TrimSpace(e)
		if e == "" {
			continue
		}
		p, err := parseEntry(e)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	if len(out) > MaxEntries {
		return nil, fmt.Errorf("list at most %d proxies or ranges", MaxEntries)
	}
	return out, nil
}

func parseEntry(e string) (netip.Prefix, error) {
	var p netip.Prefix
	if strings.Contains(e, "/") {
		pp, err := netip.ParsePrefix(e)
		if err != nil {
			return p, notAnAddress(e)
		}
		p = pp
	} else {
		a, err := netip.ParseAddr(e)
		if err != nil || a.Zone() != "" {
			return p, notAnAddress(e)
		}
		p = netip.PrefixFrom(a, a.BitLen())
	}
	// ::ffff:192.0.2.0/120 is 192.0.2.0/24 written as IPv6.
	if p.Addr().Is4In6() {
		if p.Bits() < 96 {
			return p, everyAddress(e) // wider than all of IPv4
		}
		p = netip.PrefixFrom(p.Addr().Unmap(), p.Bits()-96)
	}
	p = p.Masked()
	switch {
	case p.Bits() == 0:
		return p, everyAddress(e)
	case p.Addr().Is4() && p.Bits() < widestIPv4, p.Addr().Is6() && p.Bits() < widestIPv6 && p != uniqueLocal:
		return p, fmt.Errorf("%s is too wide to hold only proxies: a range can be at most a /8 for IPv4, or a /16 for IPv6; list your proxy's own address, such as 172.30.0.2", e)
	}
	return p, nil
}

func everyAddress(e string) error {
	return fmt.Errorf("%s trusts every address, so anyone could claim to be anyone; list your proxy's own address, such as 172.30.0.2", e)
}

func notAnAddress(e string) error {
	return fmt.Errorf("%q isn't an address or a range; write your proxy's address, such as 172.30.0.2, or a range that holds only proxies, such as 172.30.0.0/28", e)
}

// Tidy trims the entries, drops empty ones and repeats, and writes those
// it can read the way Parse reads them (172.18.0.5/16 as 172.18.0.0/16).
// Ones it can't read are kept as written, for Parse to refuse.
func Tidy(entries []string) []string {
	out := []string{}
	seen := map[string]bool{}
	for _, e := range entries {
		e = strings.TrimSpace(e)
		if e == "" {
			continue
		}
		if p, err := parseEntry(e); err == nil {
			e = p.String()
			if p.IsSingleIP() {
				e = p.Addr().String()
			}
		}
		if !seen[e] {
			seen[e] = true
			out = append(out, e)
		}
	}
	return out
}

// Trusts reports whether a request from addr may forward headers:
// loopback always, then the listed ranges.
func (l List) Trusts(addr netip.Addr) bool {
	addr = addr.Unmap().WithZone("")
	if !addr.IsValid() {
		return false
	}
	if addr.IsLoopback() {
		return true
	}
	for _, p := range l {
		if p.Contains(addr) {
			return true
		}
	}
	return false
}

// ClientIP finds the client behind peer, the address the request came
// from. Only a trusted peer's X-Forwarded-For is read, from the right:
// each trusted proxy added the address it got the request from, so the
// first address that isn't a trusted proxy is the client. Anything to
// its left came from the client and could say anything. An entry that
// isn't an address stops the walk at the last one that was, and so does
// the maxHops-th: the header is read from its end, never split whole.
func (l List) ClientIP(peer netip.Addr, forwardedFor []string) netip.Addr {
	client := peer.Unmap().WithZone("")
	if !l.Trusts(client) {
		return client
	}
	hops := 0
	for i := len(forwardedFor) - 1; i >= 0; i-- {
		h := forwardedFor[i]
		for {
			if hops == maxHops {
				return client
			}
			hops++
			cut := strings.LastIndexByte(h, ',')
			a, ok := hopAddr(h[cut+1:])
			if !ok {
				return client
			}
			client = a
			if !l.Trusts(a) {
				return client
			}
			if cut < 0 {
				break
			}
			h = h[:cut]
		}
	}
	return client
}

// hopAddr reads one X-Forwarded-For entry: an address, or one with a port
// (192.0.2.7:51000, [2001:db8::7]:51000), as some proxies write. Nothing
// longer than that is read.
func hopAddr(s string) (netip.Addr, bool) {
	if len(s) > 256 {
		return netip.Addr{}, false
	}
	s = strings.TrimSpace(s)
	if a, err := netip.ParseAddr(s); err == nil {
		return a.Unmap().WithZone(""), true
	}
	if ap, err := netip.ParseAddrPort(s); err == nil {
		return ap.Addr().Unmap().WithZone(""), true
	}
	return netip.Addr{}, false
}
