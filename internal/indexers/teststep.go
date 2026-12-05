package indexers

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"strings"
	"syscall"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/httpx"
	"github.com/stayarrwhile/stayarrwhile/internal/indexers/cardigann"
	"github.com/stayarrwhile/stayarrwhile/internal/indexers/flaresolverr"
)

// The steps an indexer's test before saving can stop at (field notes
// item 62), so the add screen names the step and its fix.
const (
	// StepUnreachable: the site didn't answer (down, blocked by the
	// internet provider, or the address is wrong).
	StepUnreachable = "unreachable"
	// StepSignIn: the site refused the username and password, the cookie
	// or the API key.
	StepSignIn = "signin"
	// StepCaptcha: the sign-in shows a captcha StayArrwhile can't answer.
	StepCaptcha = "captcha"
	// StepChallenge: a browser challenge stood in the way (FlareSolverr
	// off for the indexer, not set up, not answering or too slow).
	StepChallenge = "challenge"
)

// TestError is an indexer that didn't pass its test before it was saved.
// Step is where it stopped ("" when it is none of the known steps: the
// plain error then says it all).
type TestError struct {
	Step string
	Name string // the indexer's name
	// Site is the site's own name (the definition's), which the words use
	// for what happens at the site: the indexer may have been named otherwise.
	Site string
	Host string // the address it was tested at, host only
	// Mirrors: the definition lists other addresses to try.
	Mirrors bool
	// Kind and Auth say what the fix is: a cookie, a password or a key.
	Kind, Auth string
	Err        error
}

func (e *TestError) Error() string { return "the indexer didn't pass its test: " + plain(e.Err) }
func (e *TestError) Unwrap() error { return e.Err }

// newTestError names the step a test failed at. It builds on classify, so
// the add screen and the health table never read an error differently.
func newTestError(err error, in Input, def *cardigann.Definition) *TestError {
	te := &TestError{Step: testStep(err), Name: in.Name, Kind: in.Kind, Auth: in.Auth, Err: err}
	if u, perr := url.Parse(in.URL); perr == nil {
		te.Host = u.Host
	}
	if def != nil {
		te.Site = def.Name
		for _, l := range def.Links {
			if u, perr := url.Parse(l); perr == nil && u.Host != te.Host {
				te.Mirrors = true
			}
		}
	}
	return te
}

func testStep(err error) string {
	switch reason, _ := classify(err, 1); reason {
	case ReasonCaptcha:
		return StepCaptcha
	case ReasonLogin, ReasonAuth:
		return StepSignIn
	case ReasonChallenge:
		return StepChallenge
	case ReasonError:
		if unreachable(err) {
			return StepUnreachable
		}
	}
	return ""
}

// unreachable reports a site that couldn't be reached: no answer, refused,
// no such host, a broken connection, a certificate that doesn't match (an
// internet provider's block page often shows one) or a gateway error.
func unreachable(err error) bool {
	if errors.Is(err, httpx.ErrBlockedAddress) {
		return false
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	var oe *net.OpError
	var de *net.DNSError
	var cv *tls.CertificateVerificationError
	var he x509.HostnameError
	var ua x509.UnknownAuthorityError
	var rh tls.RecordHeaderError
	switch {
	case errors.As(err, &oe), errors.As(err, &de), errors.As(err, &cv), errors.As(err, &he), errors.As(err, &ua), errors.As(err, &rh):
		return true
	case errors.Is(err, syscall.ECONNREFUSED), errors.Is(err, syscall.ECONNRESET):
		return true
	}
	var ue *url.Error
	if errors.As(err, &ue) && (ue.Timeout() || errors.Is(ue.Err, io.EOF) || errors.Is(ue.Err, io.ErrUnexpectedEOF)) {
		return true
	}
	var se *httpx.StatusError
	return errors.As(err, &se) && (se.Code == 502 || se.Code == 504 || se.Code >= 520 && se.Code <= 530)
}

// why says in a few words why a site couldn't be reached.
func why(err error) string {
	var de *net.DNSError
	var cv *tls.CertificateVerificationError
	var he x509.HostnameError
	var ua x509.UnknownAuthorityError
	var se *httpx.StatusError
	msg := strings.ToLower(err.Error())
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return "no answer in time"
	case errors.As(err, &de):
		return "no such host"
	case errors.As(err, &cv), errors.As(err, &he), errors.As(err, &ua):
		return "its certificate isn't the site's, which is often an internet provider's block page"
	case errors.As(err, &se):
		return "a gateway error, " + se.Status
	case errors.Is(err, syscall.ECONNREFUSED) || strings.Contains(msg, "actively refused") || strings.Contains(msg, "connection refused"):
		return "connection refused"
	case errors.Is(err, syscall.ECONNRESET) || strings.Contains(msg, "forcibly closed") || strings.Contains(msg, "connection reset"):
		return "the connection was cut"
	}
	return "no answer"
}

// Title names the step, in plain words.
func (e *TestError) Title() string {
	switch e.Step {
	case StepUnreachable:
		return "Couldn't reach the site"
	case StepSignIn:
		return "Sign-in refused"
	case StepCaptcha:
		return "The site asks for a captcha"
	case StepChallenge:
		return "Stopped at the site's browser check"
	}
	return "The indexer didn't pass its test"
}

// Detail says what happened at the step.
func (e *TestError) Detail() string {
	name := e.site()
	switch e.Step {
	case StepUnreachable:
		return fmt.Sprintf("%s didn't answer at %s (%s).", name, e.Host, why(e.Err))
	case StepSignIn:
		return describe(name, e.Err) + "."
	case StepCaptcha:
		return name + " shows a captcha at sign-in, which StayArrwhile can't answer."
	case StepChallenge:
		var ce *flaresolverr.ChallengeError
		var ue *flaresolverr.UnreachableError
		var te *flaresolverr.TimeoutError
		switch {
		case errors.As(e.Err, &ce):
			return name + " shows a browser check, and this indexer doesn't go through FlareSolverr."
		case errors.Is(e.Err, flaresolverr.ErrNotConfigured):
			return name + " shows a browser check, and FlareSolverr isn't set up."
		case errors.As(e.Err, &ue):
			return fmt.Sprintf("%s shows a browser check, and FlareSolverr at %s isn't answering (%s).", name, ue.URL, ue.Cause)
		case errors.As(e.Err, &te):
			return fmt.Sprintf("%s shows a browser check, and FlareSolverr didn't get past it within %s.", name, secs(te.After))
		}
	}
	return "The indexer didn't pass its test: " + plain(e.Err) + "."
}

// site names the site: its definition's name, else the indexer's.
func (e *TestError) site() string {
	if e.Site != "" {
		return e.Site
	}
	return e.Name
}

// Fix is the next step.
func (e *TestError) Fix() string {
	switch e.Step {
	case StepUnreachable:
		if e.Mirrors {
			return "Try another of its addresses, or check your VPN: some internet providers block these sites."
		}
		return "Check the address, and your VPN: some internet providers block these sites."
	case StepSignIn:
		switch {
		case e.Kind != "cardigann" && e.Auth == "cookie":
			return "Sign in on the site in your browser and paste a fresh cookie, then test again."
		case e.Kind != "cardigann":
			return "Check the API key on the indexer's account page, then test again."
		case e.Auth == "cookie":
			return "Sign in to " + e.site() + " in your browser and paste a fresh cookie, then test again."
		}
		return "Check the username and password, then test again."
	case StepCaptcha:
		return "Sign in to " + e.site() + " in your browser, paste its cookie under Cookie, then test again."
	case StepChallenge:
		var ce *flaresolverr.ChallengeError
		var ue *flaresolverr.UnreachableError
		switch {
		case errors.As(e.Err, &ce):
			return "Tick Route through FlareSolverr, then test again."
		case errors.Is(e.Err, flaresolverr.ErrNotConfigured):
			return "Set FlareSolverr's address on the Indexers page, under Search and FlareSolverr, then test again."
		case errors.As(e.Err, &ue):
			return "Start FlareSolverr, or check its address on the Indexers page, then test again. Or save it switched off and come back."
		}
		return "Check FlareSolverr is running, or give it longer on the Indexers page, then test again."
	}
	return "Check the address and the sign-in, then test again."
}

func secs(d time.Duration) string {
	return fmt.Sprintf("%d s", int(d.Seconds()+0.5))
}
