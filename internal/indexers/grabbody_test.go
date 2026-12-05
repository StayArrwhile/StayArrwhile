package indexers

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/clock"
	"github.com/stayarrwhile/stayarrwhile/internal/db/dbtest"
	"github.com/stayarrwhile/stayarrwhile/internal/events"
	"github.com/stayarrwhile/stayarrwhile/internal/logging"
	"github.com/stayarrwhile/stayarrwhile/internal/secrets"
	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
)

// Field notes item 132, R8-4: a grab took any answer as the release: a
// Newznab <error> (download limit, refused key) or a sign-in page went to
// the download client, which called it damaged, and the grab counted as a
// success. They're now the indexer's error, in plain words.
func TestNotARelease(t *testing.T) {
	for _, c := range []struct {
		body, want string
	}{
		{`<?xml version="1.0" encoding="UTF-8"?><error code="501" description="Download limit reached"/>`, "Download limit reached (code 501)"},
		{`<error code="100" description="Incorrect user credentials"/>`, "Incorrect user credentials (code 100)"},
		{"\n<!DOCTYPE html><html><body>Sign in</body></html>", "web page"},
		{"<html><head><title>Login</title></head></html>", "web page"},
		{"   ", "nothing"},
		{"d8:announce35:http://tracker.example/announce4:infod4:name4:Wreneee", ""},
		{`<?xml version="1.0" encoding="UTF-8"?><nzb xmlns="http://www.newzbin.com/DTD/2003/nzb"><file/></nzb>`, ""},
	} {
		err := notARelease([]byte(c.body))
		switch {
		case c.want == "" && err != nil:
			t.Errorf("%.30q refused: %v", c.body, err)
		case c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)):
			t.Errorf("%.30q: %v, want %q", c.body, err, c.want)
		}
	}
}

func TestARefusedGrabIsAFailedGrab(t *testing.T) {
	ctx := context.Background()
	d := dbtest.Open(t)
	clk := clock.NewFake(time.Date(2026, 11, 20, 11, 0, 0, 0, time.UTC))
	sec, err := secrets.New(d, bytes.Repeat([]byte{7}, 32), logging.NewRedactor(), clk)
	if err != nil {
		t.Fatal(err)
	}
	svc := New(d, sec, clk, events.New(clk.Now), slog.New(slog.NewTextHandler(io.Discard, nil)))
	fake := testfakes.NewIndexer(false, "k", nil)
	defer fake.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("t") == "get" {
			w.Header().Set("Content-Type", "text/xml")
			_, _ = io.WriteString(w, `<?xml version="1.0" encoding="UTF-8"?>`+"\n"+`<error code="501" description="Download limit reached"/>`+"\n")
			return
		}
		fake.Handler().ServeHTTP(w, r)
	}))
	defer srv.Close()
	ix, err := svc.Create(ctx, Input{Name: "Harbour NZB", Kind: "newznab", URL: srv.URL, APIKey: "k", Enabled: true, EnableRSS: true, EnableSearch: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := svc.Fetch(ctx, ix.ID, srv.URL+"/api?t=get&id=abc&apikey=k"); err == nil || !strings.Contains(err.Error(), "Download limit reached") {
		t.Fatalf("Fetch: %v", err)
	}
	if st, err := d.Q.GetIndexerStatus(ctx, ix.ID); err != nil || st.FailureCount == 0 || !strings.Contains(st.LastError, "Download limit") {
		t.Fatalf("the indexer's status after the refused grab: %+v, %v", st, err)
	}
}

// Field notes item 132, R8-5: magnet grabs skipped the indexer, so they
// never counted towards its "grabs an hour" limit or its grab stats.
func TestAMagnetGrabCountsAsAGrab(t *testing.T) {
	ctx := context.Background()
	d := dbtest.Open(t)
	clk := clock.NewFake(time.Date(2026, 11, 20, 11, 0, 0, 0, time.UTC))
	sec, err := secrets.New(d, bytes.Repeat([]byte{7}, 32), logging.NewRedactor(), clk)
	if err != nil {
		t.Fatal(err)
	}
	svc := New(d, sec, clk, events.New(clk.Now), slog.New(slog.NewTextHandler(io.Discard, nil)))
	fake := testfakes.NewIndexer(true, "k", nil)
	defer fake.Close()
	ix, err := svc.Create(ctx, Input{Name: "Magnets", Kind: "torznab", URL: fake.URL, APIKey: "k", Enabled: true, EnableRSS: true,
		EnableSearch: true, GrabLimit: 1})
	if err != nil {
		t.Fatal(err)
	}
	const magnet = "magnet:?xt=urn:btih:0123456789abcdef0123456789abcdef01234567&dn=Wren"
	if _, _, m, err := svc.Fetch(ctx, ix.ID, magnet); err != nil || m != magnet {
		t.Fatalf("the first magnet: %q %v", m, err)
	}
	if _, _, _, err := svc.Fetch(ctx, ix.ID, magnet); err == nil {
		t.Fatal("a second magnet within the hour passed a limit of 1 grab an hour")
	}
}
