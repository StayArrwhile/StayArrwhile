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

// MaxEntries caps the list: a few proxies or networks, not a firewall.
const MaxEntries = 32

// List is the trusted proxies beyond loopback, as ranges (an address is
// a range of one).
type List []netip.Prefix

// Split reads a list written on one line, as STAYARR_TRUSTED_PROXIES is:
// entries separated by commas or spaces.
func Split(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool { return r == ',' || unicode.IsSpace(r) })
}

// Parse reads the entries: each an address (192.0.2.10, fd00::5) or a
// range (172.18.0.0/16). Empty entries are skipped. It refuses, in plain
// words, anything else, a range that holds every address, and a list
// longer than MaxEntries.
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
		return nil, fmt.Errorf("list at most %d proxies or ranges; a Docker network's range covers every container in it", MaxEntries)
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
	if p.Addr().Is4In6() && p.Bits() >= 96 {
		p = netip.PrefixFrom(p.Addr().Unmap(), p.Bits()-96)
	} else if p.Addr().Is4In6() {
		p = netip.PrefixFrom(netip.IPv6Unspecified(), 0) // wider than all of IPv4: refused below
	}
	p = p.Masked()
	if p.Bits() == 0 {
		return p, fmt.Errorf("%s trusts every address, so anyone could claim to be anyone; list your proxy's address or its Docker network, such as 172.18.0.0/16", e)
	}
	return p, nil
}

func notAnAddress(e string) error {
	return fmt.Errorf("%q isn't an address or a range; write an address, such as 192.0.2.10, or a range, such as 172.18.0.0/16", e)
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
// isn't an address stops the walk at the last one that was.
func (l List) ClientIP(peer netip.Addr, forwardedFor []string) netip.Addr {
	client := peer.Unmap().WithZone("")
	if !l.Trusts(client) {
		return client
	}
	var hops []string
	for _, h := range forwardedFor {
		hops = append(hops, strings.Split(h, ",")...)
	}
	for i := len(hops) - 1; i >= 0; i-- {
		a, ok := hopAddr(hops[i])
		if !ok {
			break
		}
		client = a
		if !l.Trusts(a) {
			break
		}
	}
	return client
}

// hopAddr reads one X-Forwarded-For entry: an address, or one with a port
// (192.0.2.7:51000, [2001:db8::7]:51000), as some proxies write.
func hopAddr(s string) (netip.Addr, bool) {
	s = strings.TrimSpace(s)
	if a, err := netip.ParseAddr(s); err == nil {
		return a.Unmap().WithZone(""), true
	}
	if ap, err := netip.ParseAddrPort(s); err == nil {
		return ap.Addr().Unmap().WithZone(""), true
	}
	return netip.Addr{}, false
}
