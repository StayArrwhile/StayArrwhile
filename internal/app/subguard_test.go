package app_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stayarrwhile/stayarrwhile/internal/fetchguard"
)

// The subtitles' side of the class (rule 8): OpenSubtitles hands out its
// account's API host and its download links, and they reach this machine
// or the local network only at the address set up for it. Here "the local
// network" is another server on 127.0.0.1, beside the provider's own.
func TestASubtitleProvidersLinksReachNoLocalAddressButItsOwn(t *testing.T) {
	t.Parallel()
	w := newSubWorld(t, nil, nil)
	other := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(rw, "1\n00:00:01,000 --> 00:00:02,000\nHi\n")
	}))
	defer other.Close()

	hc := w.h.app.Subtitles.HTTP
	get := func(link string) error {
		req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, link, nil)
		if err != nil {
			t.Fatal(err)
		}
		resp, err := hc.Do(req)
		if err == nil {
			_ = resp.Body.Close()
		}
		return err
	}
	// Its own address, and its own by name (the account's API host can be
	// another name for it).
	for _, own := range []string{w.os.BaseURL() + "/infos/formats", strings.Replace(w.os.BaseURL(), "127.0.0.1", "localhost", 1) + "/infos/formats"} {
		if err := get(own); err != nil {
			t.Errorf("%s: %v", own, err)
		}
	}
	if err := get(other.URL + "/download/1/sub.srt"); !errors.Is(err, fetchguard.ErrLocal) {
		t.Errorf("a download link to another local address: %v, want it refused", err)
	}

	// The account's API host, handed back at sign-in, on another local
	// address: the provider's check fails and says why; nothing reached it.
	w.os.SetLoginBaseURL(strings.TrimPrefix(other.URL, "http://"))
	var prov map[string]any
	w.c.do("POST", "/api/v1/subtitles/providers/opensubtitles/test", nil, &prov)
	if prov["status"] == "ok" || !strings.Contains(fmt.Sprint(prov), "your own network") {
		t.Errorf("Test with the API host on another local address: %v", prov)
	}
}
