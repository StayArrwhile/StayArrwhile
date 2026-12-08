package downloads

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/decision"
	"github.com/stayarrwhile/stayarrwhile/internal/downloads/client"
	"github.com/stayarrwhile/stayarrwhile/internal/httpx"
)

// addsClient is a download client that keeps what it is handed.
type addsClient struct {
	mu   sync.Mutex
	adds []client.Add
}

func (c *addsClient) Test(context.Context) (string, error) { return "fake", nil }
func (c *addsClient) Add(_ context.Context, a client.Add) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.adds = append(c.adds, a)
	return "def", nil
}
func (c *addsClient) Items(context.Context, string) ([]client.Item, error) { return nil, nil }
func (c *addsClient) SetPaused(context.Context, string, bool) error        { return nil }
func (c *addsClient) Remove(context.Context, string, bool) error           { return nil }

func (c *addsClient) handed() []client.Add {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]client.Add(nil), c.adds...)
}

// The grab's side of the class (rule 8): a release's link reaches this
// machine or the local network only at the indexer's own address, and the
// download client is never handed a link to fetch itself, only the release
// or a magnet. A link that answers with nothing is refused, not handed on.
func TestAGrabsLinkReachesNoLocalAddressButTheIndexers(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	local := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "d8:announce35:http://tracker.example/announce4:infod4:name4:Wreneee")
	}))
	defer local.Close()
	empty := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	defer empty.Close()

	// The fallback fetch, with no indexer to own the address.
	s := &Service{HTTP: httpx.NewClient(10*time.Second, true)}
	if data, _, _, err := s.fetchRelease(ctx, local.URL+"/1.torrent"); err == nil || !strings.Contains(err.Error(), "your own network") {
		t.Errorf("fetchRelease of a local link: %q %v", data, err)
	}
	// A public link that answers with nothing (public.test stands for a
	// public address; the dial reaches the test's own server).
	base := http.DefaultTransport.(*http.Transport).Clone()
	base.Proxy = nil
	base.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		if addr == "192.0.2.10:80" {
			addr = empty.Listener.Addr().String()
		}
		return (&net.Dialer{}).DialContext(ctx, network, addr)
	}
	s = &Service{HTTP: &http.Client{Transport: base, Timeout: 10 * time.Second}}
	s.guards.Resolve = func(_ context.Context, host string) ([]netip.Addr, error) {
		if host == "public.test" {
			return []netip.Addr{netip.MustParseAddr("192.0.2.10")}, nil
		}
		return nil, &net.DNSError{Err: "no such host", Name: host, IsNotFound: true}
	}
	if data, _, _, err := s.fetchRelease(ctx, "http://public.test/1.torrent"); !errors.Is(err, errNothingCameBack) {
		t.Errorf("fetchRelease of a link that answers with nothing: %q %v", data, err)
	}

	// Through Grab: what the indexer's fetch brought is handed over, the
	// release or a magnet, and never the link when it brought nothing.
	s, cfg, _ := statusWorld(t, "imported")
	fake := &addsClient{}
	s.clients[cfg.ID] = fake
	link := "http://192.0.2.10/dl/1.torrent"
	for _, c := range []struct {
		name   string
		data   []byte
		magnet string
		handed bool
	}{
		{"nothing came back", nil, "", false},
		{"blank came back", []byte(" \n"), "", false},
		{"a magnet came back", nil, "magnet:?xt=urn:btih:1111111111111111111111111111111111111111", true},
		{"the release came back", []byte("d8:announce35:http://tracker.example/announce4:infod4:name4:Wreneee"), "", true},
	} {
		s.FetchRelease = func(context.Context, int64, string) ([]byte, string, string, error) {
			return c.data, "1.torrent", c.magnet, nil
		}
		before := len(fake.handed())
		_, err := s.Grab(ctx, GrabRequest{ItemKind: "film", ItemID: 1, Manual: true, Decision: decision.Decision{
			Candidate: decision.Candidate{Title: "Northlight.2024.1080p", Indexer: "Quay", IndexerID: 3, Protocol: decision.Torrent, DownloadURL: link}}})
		got := fake.handed()[before:]
		switch {
		case !c.handed && (!errors.Is(err, errNothingCameBack) || len(got) != 0):
			t.Errorf("%s: %v, handed %+v; want it refused, nothing handed", c.name, err, got)
		case c.handed && (len(got) != 1 || (len(got[0].Data) == 0 && !strings.HasPrefix(got[0].URL, "magnet:"))):
			t.Errorf("%s: handed %+v, want the release or the magnet", c.name, got)
		}
	}
}
