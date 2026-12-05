// Package migrate imports an existing *arr stack (Radarr, Sonarr, Lidarr,
// Prowlarr, Bazarr and Seerr) into StayArrwhile.
//
// The import is strictly read-only against the old apps: every request goes
// through a transport that refuses anything but GET, and nothing on disk is
// opened for writing. Files are adopted where they sit.
//
// The flow:
//
//  1. Sources: the owner gives a host (or a URL per app) and API keys. Keys
//     are stored encrypted in the secrets store.
//  2. Scan: probe each app's status endpoint, then read everything the plan
//     needs into a Snapshot (the raw API responses, with secret values moved
//     into the secrets store). The snapshot is stored with the run.
//  3. Plan: BuildPlan turns snapshot + local state + the owner's decisions
//     into counts, mappings, conflicts and a list of actions. It is a pure
//     function of its inputs (snapshot-tested), and the dry run is just the
//     plan shown on screen.
//  4. Run: a job executes the plan's actions. Every item is written in the
//     same transaction as its ledger row in migrate_items, so a run killed
//     at any point resumes without duplicates.
//  5. Report: the ledger, grouped, plus a downloadable JSON report.
//
// Data with no StayArrwhile table yet (series, artists, Bazarr profiles,
// Seerr users and requests, indexer proxies) is carried: stored whole in the
// ledger with outcome "carried", for the phase that builds its home.
package migrate

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/httpx"
)

// ErrNotReadOnly is returned for any request that isn't a GET. The importer
// never changes anything in the old apps.
var ErrNotReadOnly = errors.New("the importer only reads from the old apps; a non-GET request was refused")

// readOnly is a RoundTripper that refuses every method but GET.
type readOnly struct {
	base http.RoundTripper
	// counts requests by method, for the report's safety readout.
	gets, refused atomic.Int64
}

func (t *readOnly) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.Method != http.MethodGet {
		t.refused.Add(1)
		return nil, fmt.Errorf("%s %s: %w", req.Method, req.URL.Path, ErrNotReadOnly)
	}
	t.gets.Add(1)
	return t.base.RoundTrip(req)
}

// Client reads from the old apps.
type Client struct {
	http    *http.Client
	ro      *readOnly
	limiter *httpx.Limiter
}

// NewClient returns a GET-only client with the given per-request timeout.
// guard enables the SSRF guard (LAN allowed; link-local and metadata
// addresses refused).
func NewClient(timeout time.Duration, guard bool) *Client {
	hc := httpx.NewClient(timeout, guard)
	ro := &readOnly{base: hc.Transport}
	hc.Transport = ro
	// Twenty requests a second per app is quick on a LAN and still gentle
	// on the old apps' databases.
	return &Client{http: hc, ro: ro, limiter: httpx.NewLimiter(20, 20)}
}

// SetRate changes the per-app request rate (tests lift it).
func (c *Client) SetRate(rps float64, burst int) { c.limiter = httpx.NewLimiter(rps, burst) }

// Requests reports how many GETs were sent and how many other requests were
// refused (always 0 unless there is a bug).
func (c *Client) Requests() (gets, refused int64) { return c.ro.gets.Load(), c.ro.refused.Load() }

// Do sends req through the read-only transport. It exists so tests can
// prove a non-GET is refused before it leaves the process.
func (c *Client) Do(req *http.Request) (*http.Response, error) {
	return c.http.Do(req) //nolint:gosec // tests only; the read-only transport refuses anything but GET
}

// get fetches app.URL+path?query and returns the body. The API key goes in
// a header, never in the URL, so it can't end up in a log line.
func (c *Client) get(ctx context.Context, app Endpoint, path string, query url.Values) ([]byte, error) {
	u := strings.TrimRight(app.URL, "/") + path
	if len(query) > 0 {
		u += "?" + query.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, fmt.Errorf("build request: %w", err)
	}
	req.Header.Set("Accept", "application/json")
	if app.APIKey != "" {
		switch app.Kind {
		case Bazarr:
			req.Header.Set("X-API-KEY", app.APIKey)
		default:
			req.Header.Set("X-Api-Key", app.APIKey)
		}
	}
	resp, err := httpx.Do(c.http, c.limiter, hostKey(app.URL), req)
	if err != nil {
		return nil, explain(app, err)
	}
	defer func() { _ = resp.Body.Close() }()
	// 256 MB is far above any real library's response and stops a
	// misbehaving server from exhausting memory.
	b, err := io.ReadAll(io.LimitReader(resp.Body, 256<<20))
	if err != nil {
		return nil, fmt.Errorf("%s: reading %s: %w", app.Kind.Name(), path, err)
	}
	return b, nil
}

// getJSON fetches and decodes into out, returning the raw body too.
func (c *Client) getJSON(ctx context.Context, app Endpoint, path string, query url.Values, out any) (json.RawMessage, error) {
	b, err := c.get(ctx, app, path, query)
	if err != nil {
		return nil, err
	}
	if !json.Valid(b) {
		return nil, &AppError{Status: StatusError, Msg: fmt.Sprintf("%s answered %s with something that isn't JSON; is the URL base right?", app.Kind.Name(), path)}
	}
	if out != nil {
		if err := json.Unmarshal(b, out); err != nil {
			return nil, &AppError{Status: StatusError, Msg: fmt.Sprintf("%s answered %s in a shape StayArrwhile doesn't recognise: %v", app.Kind.Name(), path, err)}
		}
	}
	return b, nil
}

func hostKey(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	return u.Host
}

// AppError is a plain-words problem with one app.
type AppError struct {
	Status string // StatusNotFound, StatusNeedsKey, StatusError, StatusWrongApp
	Msg    string
}

func (e *AppError) Error() string { return e.Msg }

// explain turns transport and HTTP errors into plain words.
func explain(app Endpoint, err error) error {
	name := app.Kind.Name()
	var se *httpx.StatusError
	if errors.As(err, &se) {
		switch se.Code {
		case http.StatusUnauthorized, http.StatusForbidden:
			if app.APIKey == "" {
				return &AppError{Status: StatusNeedsKey, Msg: fmt.Sprintf("%s answered but needs its API key (%s → Settings → General).", name, name)}
			}
			return &AppError{Status: StatusNeedsKey, Msg: fmt.Sprintf("%s refused the API key. Copy it again from %s → Settings → General.", name, name)}
		case http.StatusNotFound:
			return &AppError{Status: StatusWrongApp, Msg: fmt.Sprintf("Something answered at %s, but not with %s's API. Check the port and any URL base.", app.URL, name)}
		}
		return &AppError{Status: StatusError, Msg: fmt.Sprintf("%s %s.", name, se.Error())}
	}
	if errors.Is(err, ErrNotReadOnly) {
		return err
	}
	if errors.Is(err, context.Canceled) {
		return err
	}
	var ne net.Error
	if errors.Is(err, syscall.ECONNREFUSED) || errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &ne) && ne.Timeout()) || isNoHost(err) {
		return &AppError{Status: StatusNotFound, Msg: fmt.Sprintf("Nothing answered at %s.", app.URL)}
	}
	if errors.Is(err, httpx.ErrBlockedAddress) {
		return &AppError{Status: StatusError, Msg: fmt.Sprintf("%s isn't an address StayArrwhile will call (link-local or cloud metadata).", app.URL)}
	}
	return &AppError{Status: StatusNotFound, Msg: fmt.Sprintf("Couldn't reach %s at %s: %v.", name, app.URL, unwrapURLError(err))}
}

func isNoHost(err error) bool {
	var dns *net.DNSError
	if errors.As(err, &dns) {
		return true
	}
	var op *net.OpError
	return errors.As(err, &op) && op.Op == "dial"
}

func unwrapURLError(err error) error {
	var ue *url.Error
	if errors.As(err, &ue) {
		return ue.Err
	}
	return err
}
