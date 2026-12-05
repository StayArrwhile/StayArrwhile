package indexers

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/httpx"
	"github.com/stayarrwhile/stayarrwhile/internal/indexers/cardigann"
	"github.com/stayarrwhile/stayarrwhile/internal/indexers/flaresolverr"
	"github.com/stayarrwhile/stayarrwhile/internal/indexers/newznab"
	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
)

// A failed test before saving names the step it stopped at and the fix
// (field notes item 62), read with classify's knowledge of the errors.
func TestTestSteps(t *testing.T) {
	get := func(err error) error { return &url.Error{Op: "Get", URL: "https://pier.example/", Err: err} }
	refused := get(&net.OpError{Op: "dial", Net: "tcp", Err: &netErr{syscall.ECONNREFUSED}})
	pier := Input{Name: "Pier", Kind: "cardigann", Auth: "cookie", URL: "http://127.0.0.1:1"}
	marina := Input{Name: "Marina", Kind: "cardigann", Auth: "login", URL: "https://marina.example"}
	jetty := Input{Name: "Jetty", Kind: "newznab", Auth: "apikey", URL: "http://127.0.0.1:7718"}
	mirrors := &cardigann.Definition{Links: []string{"https://pier.example/", "https://pier.mirror.example/"}}
	for _, c := range []struct {
		name   string
		err    error
		in     Input
		def    *cardigann.Definition
		step   string
		title  string
		detail string // a part of it
		fix    string // a part of it
	}{
		{"refused, with mirrors", refused, pier, mirrors, StepUnreachable, "Couldn't reach the site",
			"Pier didn't answer at 127.0.0.1:1 (connection refused).", "Try another of its addresses, or check your VPN"},
		{"no such host, no mirrors", get(&net.DNSError{Err: "no such host", Name: "pier.example", IsNotFound: true}), pier, nil,
			StepUnreachable, "Couldn't reach the site", "(no such host)", "Check the address, and your VPN"},
		{"no answer in time", fmt.Errorf("search: %w", &httpx.NoAnswerError{After: 20 * time.Second}), jetty, nil,
			StepUnreachable, "Couldn't reach the site", "(no answer in time)", "Check the address"},
		{"a gateway error", &httpx.StatusError{Code: 502, Status: "502 Bad Gateway"}, jetty, nil,
			StepUnreachable, "Couldn't reach the site", "(a gateway error, 502 Bad Gateway)", "VPN"},
		{"a cookie that no longer works", &cardigann.LoginError{Reason: "expired", Msg: "Pier's login cookie no longer works: sign in in your browser and paste a fresh one"},
			pier, nil, StepSignIn, "Sign-in refused", "Pier's login cookie no longer works", "Sign in to Pier in your browser and paste a fresh cookie"},
		{"a wrong password", &cardigann.LoginError{Reason: "failed", Msg: "Marina refused the username or password"}, marina, nil,
			StepSignIn, "Sign-in refused", "Marina refused the username or password.", "Check the username and password"},
		{"a wrong API key", &newznab.APIError{Code: 100, Description: "Incorrect user credentials"}, jetty, nil,
			StepSignIn, "Sign-in refused", "Jetty rejected the API key (Incorrect user credentials).", "Check the API key on the indexer's account page"},
		{"a 401", &httpx.StatusError{Code: 401, Status: "401 " + http.StatusText(http.StatusUnauthorized)}, jetty, nil, StepSignIn, "Sign-in refused", "Jetty refused the request", "API key"},
		{"a captcha", fmt.Errorf("sign in: %w", &cardigann.LoginError{Reason: "captcha", Msg: "Lockkeeper asks for a captcha"}), Input{Name: "Lockkeeper", Kind: "cardigann", Auth: "login"}, nil,
			StepCaptcha, "The site asks for a captcha", "Lockkeeper shows a captcha at sign-in", "paste its cookie under Cookie"},
		{"a challenge, FlareSolverr off", get(&flaresolverr.ChallengeError{Host: "127.0.0.1:7708"}), Input{Name: "Lighthouse", Kind: "torznab"}, nil,
			StepChallenge, "Stopped at the site's browser check", "this indexer doesn't go through FlareSolverr", "Tick Route through FlareSolverr"},
		{"a challenge, FlareSolverr not set up", get(flaresolverr.ErrNotConfigured), Input{Name: "EXT", Kind: "cardigann"}, nil,
			StepChallenge, "Stopped at the site's browser check", "FlareSolverr isn't set up", "under Search and FlareSolverr"},
		{"a challenge, FlareSolverr down", get(&flaresolverr.UnreachableError{URL: "http://192.0.2.50:8191", Cause: "connection refused"}), Input{Name: "EXT", Kind: "cardigann"}, nil,
			StepChallenge, "Stopped at the site's browser check", "FlareSolverr at http://192.0.2.50:8191 isn't answering (connection refused)", "Start FlareSolverr"},
		{"a challenge, FlareSolverr too slow", get(&flaresolverr.TimeoutError{After: 60 * time.Second}), Input{Name: "EXT", Kind: "cardigann"}, nil,
			StepChallenge, "Stopped at the site's browser check", "didn't get past it within 60 s", "give it longer"},
		// Anything else reads as it did before.
		{"a server error", &httpx.StatusError{Code: 500, Status: "500 Internal Server Error"}, jetty, nil, "",
			"The indexer didn't pass its test", "The indexer didn't pass its test: had a server error (500 Internal Server Error).", ""},
		{"a rate limit", &httpx.StatusError{Code: 429, Status: "429 Too Many Requests", Retry: time.Minute}, jetty, nil, "", "", "is rate-limiting us", ""},
		{"a blocked address", get(fmt.Errorf("dial: %w", httpx.ErrBlockedAddress)), jetty, nil, "", "", "that address is not allowed", ""},
		{"FlareSolverr's answer unreadable", get(errors.New("FlareSolverr's answer couldn't be read")), jetty, nil, "", "", "couldn't be read", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			te := newTestError(c.err, c.in, c.def)
			if te.Step != c.step {
				t.Fatalf("step %q, want %q (err %v)", te.Step, c.step, c.err)
			}
			if c.title != "" && te.Title() != c.title {
				t.Errorf("title %q, want %q", te.Title(), c.title)
			}
			if !strings.Contains(te.Detail(), c.detail) {
				t.Errorf("detail %q, want it to say %q", te.Detail(), c.detail)
			}
			if !strings.Contains(te.Fix(), c.fix) {
				t.Errorf("fix %q, want it to say %q", te.Fix(), c.fix)
			}
			if !errors.Is(te, c.err) && !errors.Is(te.Err, c.err) {
				t.Errorf("the cause is lost: %v", te)
			}
		})
	}
}

// netErr wraps a syscall error the way the net package does.
type netErr struct{ errno syscall.Errno }

func (e *netErr) Error() string { return "connect: " + e.errno.Error() }
func (e *netErr) Unwrap() error { return e.errno }

// A real refused connection (a held port nothing listens on) reads as
// "couldn't reach the site", whatever the operating system calls it.
func TestTestStepRealRefusal(t *testing.T) {
	addr := testfakes.RefusedAddr(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+addr+"/api", nil)
	_, err := httpx.NewClient(5*time.Second, true).Do(req) //nolint:bodyclose // it fails
	if err == nil {
		t.Fatal("a refused address answered")
	}
	te := newTestError(err, Input{Name: "Gull", Kind: "newznab", URL: "http://" + addr}, nil)
	if te.Step != StepUnreachable || !strings.Contains(te.Detail(), "Gull didn't answer at "+addr) {
		t.Errorf("step %q, detail %q (err %v)", te.Step, te.Detail(), err)
	}
}

// An indexer named otherwise than its site (v0.3.3): what happens at the
// site, and where to sign in, name the site.
func TestTestStepsNameTheSite(t *testing.T) {
	def := &cardigann.Definition{Name: "Pier", Links: []string{"https://pier.example/"}}
	in := Input{Name: "My cookie site", Kind: "cardigann", Auth: "cookie", URL: "http://127.0.0.1:1"}
	refused := &url.Error{Op: "Get", URL: "http://127.0.0.1:1/", Err: &net.OpError{Op: "dial", Net: "tcp", Err: &netErr{syscall.ECONNREFUSED}}}
	if d := newTestError(refused, in, def).Detail(); !strings.HasPrefix(d, "Pier didn't answer at 127.0.0.1:1") {
		t.Fatalf("unreachable detail = %q", d)
	}
	expired := &cardigann.LoginError{Reason: "expired", Msg: "My cookie site's login cookie no longer works: sign in in your browser and paste a fresh one"}
	if f := newTestError(expired, in, def).Fix(); !strings.HasPrefix(f, "Sign in to Pier in your browser") {
		t.Fatalf("sign-in fix = %q", f)
	}
	// With no definition (a Newznab or Torznab address), the indexer's own name.
	if d := newTestError(refused, Input{Name: "Gull", Kind: "newznab", URL: "http://127.0.0.1:1"}, nil).Detail(); !strings.HasPrefix(d, "Gull didn't answer") {
		t.Fatalf("no definition: %q", d)
	}
}
