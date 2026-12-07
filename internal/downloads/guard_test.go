package downloads

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/downloads/client"
	"github.com/stayarrwhile/stayarrwhile/internal/fetchguard"
	"github.com/stayarrwhile/stayarrwhile/internal/httpx"
)

// The grab's side of the class (rule 8): a release's link reaches this
// machine or the local network only at the indexer's own address, whether
// StayArrwhile fetches it without an indexer (the fallback) or the
// download client is to fetch it itself.
func TestAGrabsLinkReachesNoLocalAddressButTheIndexers(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	local := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "d8:announce35:http://tracker.example/announce4:infod4:name4:Wreneee")
	}))
	defer local.Close()
	s := &Service{HTTP: httpx.NewClient(10*time.Second, true)}

	// The fallback fetch, with no indexer to own the address.
	if data, _, _, err := s.fetchRelease(ctx, local.URL+"/1.torrent"); err == nil || !strings.Contains(err.Error(), "your own network") {
		t.Errorf("fetchRelease of a local link: %q %v", data, err)
	}

	// A link handed to the client: held to the indexer's rule when the
	// indexer is known, to no local address otherwise; nothing to check
	// once fetched, or for a magnet.
	link := client.Add{URL: local.URL + "/1.nzb"}
	if err := s.checkClientLink(ctx, 0, link); !errors.Is(err, fetchguard.ErrLocal) {
		t.Errorf("no indexer: %v", err)
	}
	var asked []string
	s.CheckLink = func(_ context.Context, id int64, l string) error {
		asked = append(asked, l)
		if id == 3 {
			return nil // the indexer's own address
		}
		return fetchguard.ErrLocal
	}
	if err := s.checkClientLink(ctx, 3, link); err != nil || len(asked) != 1 || asked[0] != link.URL {
		t.Errorf("the indexer's own: %v, asked %v", err, asked)
	}
	if err := s.checkClientLink(ctx, 4, link); !errors.Is(err, fetchguard.ErrLocal) {
		t.Errorf("another indexer's: %v", err)
	}
	for _, add := range []client.Add{
		{URL: local.URL + "/1.nzb", Data: []byte("<nzb/>")},
		{URL: "magnet:?xt=urn:btih:1111111111111111111111111111111111111111"},
	} {
		if err := s.checkClientLink(ctx, 4, add); err != nil {
			t.Errorf("%.40s: %v", add.URL, err)
		}
	}
}
