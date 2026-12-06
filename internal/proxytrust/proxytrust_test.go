package proxytrust

import (
	"net/netip"
	"strconv"
	"strings"
	"testing"
)

func TestParse(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name    string
		in      []string
		want    string // the ranges, space-separated
		problem string // part of the refusal, empty when accepted
	}{
		{"nothing listed", nil, "", ""},
		{"empty entries skipped", []string{"", "  "}, "", ""},
		{"an address", []string{"192.0.2.10"}, "192.0.2.10/32", ""},
		{"a Docker network", []string{" 172.18.0.0/16 "}, "172.18.0.0/16", ""},
		{"a range written from a host in it", []string{"172.18.0.5/16"}, "172.18.0.0/16", ""},
		{"IPv6", []string{"fd00::5", "2001:db8::/32"}, "fd00::5/128 2001:db8::/32", ""},
		{"IPv4 written as IPv6", []string{"::ffff:192.0.2.10", "::ffff:198.51.100.0/120"}, "192.0.2.10/32 198.51.100.0/24", ""},
		{"every IPv4 address", []string{"0.0.0.0/0"}, "", "trusts every address"},
		{"every IPv6 address", []string{"::/0"}, "", "trusts every address"},
		{"every IPv4 address written as IPv6", []string{"::ffff:0.0.0.0/96"}, "", "trusts every address"},
		{"wider than all of IPv4, written as IPv6", []string{"::ffff:0.0.0.0/80"}, "", "trusts every address"},
		{"a name", []string{"traefik"}, "", `"traefik" isn't an address or a range`},
		{"a range too wide to be one", []string{"192.0.2.0/33"}, "", "isn't an address or a range"},
		{"an address with a zone", []string{"fe80::1%eth0"}, "", "isn't an address or a range"},
		{"an address with a port", []string{"192.0.2.10:443"}, "", "isn't an address or a range"},
	} {
		got, err := Parse(tc.in)
		if tc.problem != "" {
			if err == nil || !strings.Contains(err.Error(), tc.problem) {
				t.Errorf("%s: Parse(%q) = %v, %v; want a refusal saying %q", tc.name, tc.in, got, err, tc.problem)
			}
			continue
		}
		if err != nil {
			t.Errorf("%s: Parse(%q): %v", tc.name, tc.in, err)
			continue
		}
		var s []string
		for _, p := range got {
			s = append(s, p.String())
		}
		if strings.Join(s, " ") != tc.want {
			t.Errorf("%s: Parse(%q) = %v, want %s", tc.name, tc.in, s, tc.want)
		}
	}
}

func TestParseRefusesALongList(t *testing.T) {
	t.Parallel()
	var in []string
	for i := range MaxEntries + 1 {
		in = append(in, "192.0.2."+strconv.Itoa(i))
	}
	if _, err := Parse(in[:MaxEntries]); err != nil {
		t.Fatalf("%d entries: %v", MaxEntries, err)
	}
	if _, err := Parse(in); err == nil || !strings.Contains(err.Error(), "at most 32") {
		t.Fatalf("%d entries: %v, want refused", len(in), err)
	}
}

func TestSplitAndTidy(t *testing.T) {
	t.Parallel()
	got := Tidy(Split(" 172.18.0.5/16, 192.0.2.10\n192.0.2.10,,traefik ::ffff:192.0.2.11 "))
	want := "172.18.0.0/16 192.0.2.10 traefik 192.0.2.11"
	if strings.Join(got, " ") != want {
		t.Fatalf("Tidy = %q, want %q", got, want)
	}
	if got := Tidy(nil); got == nil || len(got) != 0 {
		t.Fatalf("Tidy(nil) = %#v, want an empty list", got)
	}
}

func TestTrusts(t *testing.T) {
	t.Parallel()
	l, err := Parse([]string{"172.18.0.0/16", "192.0.2.10", "fd00::/64"})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		addr string
		want bool
	}{
		{"127.0.0.1", true},
		{"127.0.0.53", true},
		{"::1", true},
		{"::ffff:127.0.0.1", true},
		{"172.18.0.5", true},
		{"::ffff:172.18.3.4", true},
		{"192.0.2.10", true},
		{"fd00::7", true},
		{"172.19.0.5", false},
		{"192.0.2.11", false},
		{"198.51.100.7", false},
		{"fd00:0:0:1::7", false},
	} {
		if got := l.Trusts(netip.MustParseAddr(tc.addr)); got != tc.want {
			t.Errorf("Trusts(%s) = %v, want %v", tc.addr, got, tc.want)
		}
	}
	if (List(nil)).Trusts(netip.MustParseAddr("172.18.0.5")) {
		t.Error("an empty list trusts more than loopback")
	}
	if l.Trusts(netip.Addr{}) {
		t.Error("no address is trusted")
	}
}

func TestClientIP(t *testing.T) {
	t.Parallel()
	docker, err := Parse([]string{"172.18.0.0/16"})
	if err != nil {
		t.Fatal(err)
	}
	cdn, err := Parse([]string{"172.18.0.0/16", "198.51.100.0/24"})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		list List
		peer string
		xff  []string
		want string
	}{
		{"no header: the peer", docker, "172.18.0.5", nil, "172.18.0.5"},
		{"a listed proxy names the client", docker, "172.18.0.5", []string{"203.0.113.9"}, "203.0.113.9"},
		{"loopback is trusted with an empty list", nil, "127.0.0.1", []string{"203.0.113.9"}, "203.0.113.9"},
		{"a proxy not listed: the header is ignored", nil, "172.18.0.5", []string{"203.0.113.9"}, "172.18.0.5"},
		{"a stranger's spoofed header is ignored", docker, "203.0.113.66", []string{"192.0.2.1"}, "203.0.113.66"},
		{"a spoofed entry left of the real client is skipped", docker, "172.18.0.5", []string{"192.0.2.1, 203.0.113.9"}, "203.0.113.9"},
		{"a chain of trusted proxies", cdn, "172.18.0.5", []string{"203.0.113.9, 198.51.100.20"}, "203.0.113.9"},
		{"headers on several lines", cdn, "172.18.0.5", []string{"192.0.2.1, 203.0.113.9", "198.51.100.20"}, "203.0.113.9"},
		{"an untrusted hop stops the walk", docker, "172.18.0.5", []string{"203.0.113.9, 198.51.100.20"}, "198.51.100.20"},
		{"every hop trusted: the leftmost", cdn, "172.18.0.5", []string{"198.51.100.20, 172.18.0.9"}, "198.51.100.20"},
		{"an entry with a port", docker, "172.18.0.5", []string{"203.0.113.9:51000"}, "203.0.113.9"},
		{"an IPv6 entry with a port", docker, "172.18.0.5", []string{"[2001:db8::9]:51000"}, "2001:db8::9"},
		{"IPv4 written as IPv6", docker, "::ffff:172.18.0.5", []string{"::ffff:203.0.113.9"}, "203.0.113.9"},
		{"garbage stops at the last address read", docker, "172.18.0.5", []string{"203.0.113.9, unknown"}, "172.18.0.5"},
		{"an empty header", docker, "172.18.0.5", []string{""}, "172.18.0.5"},
	} {
		got := tc.list.ClientIP(netip.MustParseAddr(tc.peer), tc.xff)
		if got.String() != tc.want {
			t.Errorf("%s: ClientIP(%s, %q) = %s, want %s", tc.name, tc.peer, tc.xff, got, tc.want)
		}
	}
}
