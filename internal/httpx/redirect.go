package httpx

import (
	"errors"
	"net/http"
	"strings"
)

// RedirectFunc is an http.Client's CheckRedirect.
type RedirectFunc func(req *http.Request, via []*http.Request) error

// ErrBodyElsewhere is a redirect that would send a request's body (a
// webhook's message, a sign-in form) on to another host.
var ErrBodyElsewhere = errors.New("the server sent this on to another host, and what was sent isn't passed on")

// keptAcrossHosts are the only headers a redirect to another host keeps.
// Everything else can carry a secret (an API key, a token, a cookie, a
// webhook's own header) or the last address with its query (Referer).
var keptAcrossHosts = map[string]bool{"User-Agent": true, "Accept": true, "Accept-Language": true, "Accept-Encoding": true, "Range": true}

// KeepSecretsHome is the redirect rule every client keeps: a redirect to
// another host than the first request's drops every header but a few
// harmless ones, and one that would send the request's body on (a 307 or
// 308 after a POST) is refused. Go itself drops only Authorization and
// Cookie, and only for another domain. Within one host nothing changes.
// next, when set, is the caller's own rule (a magnet link caught, a lower
// limit); without it, at most 10 redirects are followed, as by default.
func KeepSecretsHome(next RedirectFunc) RedirectFunc {
	return func(req *http.Request, via []*http.Request) error {
		if len(via) > 0 && !strings.EqualFold(req.URL.Hostname(), via[0].URL.Hostname()) {
			if req.Method != http.MethodGet && req.Method != http.MethodHead {
				return ErrBodyElsewhere
			}
			for k := range req.Header {
				if !keptAcrossHosts[http.CanonicalHeaderKey(k)] {
					delete(req.Header, k)
				}
			}
		}
		if next != nil {
			return next(req, via)
		}
		if len(via) >= 10 {
			return errors.New("stopped after 10 redirects")
		}
		return nil
	}
}
