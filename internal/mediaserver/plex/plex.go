// Package plex talks to plex.tv (PIN sign-in, the account, its servers and
// the watchlist) and to a Plex Media Server (identity, libraries,
// partial refreshes and item lookup for "Play" links). The only write it
// makes to a server is a partial library scan of one folder; it never
// moves, renames or deletes media. Tokens are passed in headers, never in
// logged URLs.
package plex

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/httpx"
)

// Default endpoints.
const (
	TVURL       = "https://plex.tv"
	AuthAppURL  = "https://app.plex.tv/auth"
	DiscoverURL = "https://discover.provider.plex.tv"
	WebAppURL   = "https://app.plex.tv/desktop"
)

// ErrUnauthorized means plex.tv or the server refused the token.
var ErrUnauthorized = errors.New("plex refused the sign-in token")

// Error is a Plex answer in plain words.
type Error struct {
	Status int
	Msg    string
}

func (e *Error) Error() string { return e.Msg }

// Identity is what StayArrwhile tells Plex about itself.
type Identity struct {
	ClientID string // stable per install
	Product  string
	Version  string
}

func (id Identity) headers(h http.Header) {
	h.Set("X-Plex-Client-Identifier", id.ClientID)
	h.Set("X-Plex-Product", or(id.Product, "StayArrwhile"))
	h.Set("X-Plex-Version", or(id.Version, "1"))
	h.Set("X-Plex-Device", "StayArrwhile")
	h.Set("X-Plex-Device-Name", "StayArrwhile")
	h.Set("X-Plex-Platform", "Web")
	h.Set("Accept", "application/json")
}

func or(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func do(ctx context.Context, hc *http.Client, id Identity, method, u, token string, dst any) error {
	req, err := http.NewRequestWithContext(ctx, method, u, nil)
	if err != nil {
		return fmt.Errorf("plex request: %w", err)
	}
	id.headers(req.Header)
	if token != "" {
		req.Header.Set("X-Plex-Token", token)
	}
	if hc == nil {
		hc = httpx.NewClient(15*time.Second, true)
	}
	resp, err := httpx.Do(hc, nil, "", req)
	if err != nil {
		var se *httpx.StatusError
		if errors.As(err, &se) {
			if se.Code == http.StatusUnauthorized || se.Code == http.StatusForbidden {
				return fmt.Errorf("%w (HTTP %d)", ErrUnauthorized, se.Code)
			}
			return &Error{Status: se.Code, Msg: fmt.Sprintf("Plex answered HTTP %d", se.Code)}
		}
		host := u
		if pu, perr := url.Parse(u); perr == nil {
			host = pu.Scheme + "://" + pu.Host
		}
		return fmt.Errorf("couldn't reach %s: %w", host, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if dst == nil {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<16))
		return nil
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 32<<20)).Decode(dst); err != nil {
		return fmt.Errorf("plex answered something that isn't its JSON: %w", err)
	}
	return nil
}

// TV is the plex.tv account API.
type TV struct {
	BaseURL     string // plex.tv
	DiscoverURL string // discover.provider.plex.tv (the watchlist)
	AuthURL     string // app.plex.tv/auth
	ID          Identity
	HTTP        *http.Client
}

func (t *TV) base() string     { return strings.TrimRight(or(t.BaseURL, TVURL), "/") }
func (t *TV) discover() string { return strings.TrimRight(or(t.DiscoverURL, DiscoverURL), "/") }

// Pin is a plex.tv sign-in PIN.
type Pin struct {
	ID        int64   `json:"id"`
	Code      string  `json:"code"`
	AuthToken *string `json:"authToken"`
	ExpiresIn int     `json:"expiresIn"`
}

// CreatePin starts a PIN sign-in. The person signs in at AuthLink.
func (t *TV) CreatePin(ctx context.Context) (Pin, error) {
	var p Pin
	err := do(ctx, t.HTTP, t.ID, http.MethodPost, t.base()+"/api/v2/pins?strong=true", "", &p)
	if err == nil && (p.ID == 0 || p.Code == "") {
		err = &Error{Msg: "plex.tv didn't hand out a sign-in code."}
	}
	return p, err
}

// AuthLink is the app.plex.tv page where the person approves the PIN.
func (t *TV) AuthLink(p Pin) string {
	q := url.Values{}
	q.Set("clientID", t.ID.ClientID)
	q.Set("code", p.Code)
	q.Set("context[device][product]", or(t.ID.Product, "StayArrwhile"))
	return or(t.AuthURL, AuthAppURL) + "#?" + q.Encode()
}

// CheckPin returns the account token once the person approved the PIN
// ("" while they haven't yet).
func (t *TV) CheckPin(ctx context.Context, id int64, code string) (string, error) {
	var p Pin
	u := t.base() + "/api/v2/pins/" + strconv.FormatInt(id, 10) + "?code=" + url.QueryEscape(code)
	if err := do(ctx, t.HTTP, t.ID, http.MethodGet, u, "", &p); err != nil {
		var pe *Error
		if errors.As(err, &pe) && pe.Status == http.StatusNotFound {
			return "", &Error{Status: 404, Msg: "That plex.tv sign-in has expired."}
		}
		return "", err
	}
	if p.AuthToken == nil {
		return "", nil
	}
	return *p.AuthToken, nil
}

// Account is the signed-in plex.tv user.
type Account struct {
	ID       int64  `json:"id"`
	UUID     string `json:"uuid"`
	Username string `json:"username"`
	Title    string `json:"title"`
	Email    string `json:"email"`
	Thumb    string `json:"thumb"`
}

// Name is the account's display name.
func (a Account) Name() string { return or(a.Title, or(a.Username, a.Email)) }

// Account returns the user behind token.
func (t *TV) Account(ctx context.Context, token string) (Account, error) {
	var a Account
	err := do(ctx, t.HTTP, t.ID, http.MethodGet, t.base()+"/api/v2/user", token, &a)
	if err == nil && a.ID == 0 {
		err = &Error{Msg: "plex.tv didn't say who signed in."}
	}
	return a, err
}

// Connection is one way to reach a server.
type Connection struct {
	Protocol string `json:"protocol"`
	Address  string `json:"address"`
	Port     int    `json:"port"`
	URI      string `json:"uri"`
	Local    bool   `json:"local"`
	Relay    bool   `json:"relay"`
	IPv6     bool   `json:"IPv6"`
}

// Resource is a device on the account; servers have Provides "server".
type Resource struct {
	Name             string       `json:"name"`
	Product          string       `json:"product"`
	ProductVersion   string       `json:"productVersion"`
	ClientIdentifier string       `json:"clientIdentifier"`
	Provides         string       `json:"provides"`
	Owned            bool         `json:"owned"`
	AccessToken      string       `json:"accessToken"`
	Connections      []Connection `json:"connections"`
}

// IsServer reports a Plex Media Server.
func (r Resource) IsServer() bool {
	for _, p := range strings.Split(r.Provides, ",") {
		if strings.TrimSpace(p) == "server" {
			return true
		}
	}
	return false
}

// Servers lists the Plex Media Servers the account can use, with their
// connections ordered local first, then remote, relays last.
func (t *TV) Servers(ctx context.Context, token string) ([]Resource, error) {
	var all []Resource
	if err := do(ctx, t.HTTP, t.ID, http.MethodGet, t.base()+"/api/v2/resources?includeHttps=1&includeRelay=1", token, &all); err != nil {
		return nil, err
	}
	var out []Resource
	for _, r := range all {
		if !r.IsServer() {
			continue
		}
		SortConnections(r.Connections)
		out = append(out, r)
	}
	return out, nil
}

// SortConnections orders local connections first, then direct remote
// ones, relays last; plain http before https only for local addresses.
func SortConnections(cs []Connection) {
	rank := func(c Connection) int {
		switch {
		case c.Relay:
			return 3
		case c.Local:
			return 0
		default:
			return 2
		}
	}
	for i := 1; i < len(cs); i++ {
		for j := i; j > 0 && rank(cs[j]) < rank(cs[j-1]); j-- {
			cs[j], cs[j-1] = cs[j-1], cs[j]
		}
	}
}

// WatchItem is one title on a watchlist.
type WatchItem struct {
	RatingKey string `json:"ratingKey"`
	GUID      string `json:"guid"`
	Type      string `json:"type"` // movie | show
	Title     string `json:"title"`
	Year      int    `json:"year"`
	Guids     []struct {
		ID string `json:"id"`
	} `json:"Guid"`
}

// TMDbID returns the item's TMDB id (0 if Plex didn't give one).
func (w WatchItem) TMDbID() int {
	for _, g := range w.Guids {
		if strings.HasPrefix(g.ID, "tmdb://") {
			n, _ := strconv.Atoi(strings.TrimPrefix(g.ID, "tmdb://"))
			return n
		}
	}
	return 0
}

type container struct {
	MediaContainer struct {
		Size              int         `json:"size"`
		TotalSize         int         `json:"totalSize"`
		MachineIdentifier string      `json:"machineIdentifier"`
		Version           string      `json:"version"`
		Metadata          []WatchItem `json:"Metadata"`
		Directory         []Section   `json:"Directory"`
	} `json:"MediaContainer"`
}

// Watchlist returns every title on the account's watchlist, with their
// TMDB ids (fetched per item when the list leaves them out).
func (t *TV) Watchlist(ctx context.Context, token string) ([]WatchItem, error) {
	var out []WatchItem
	for start := 0; start < 2000; {
		var c container
		u := fmt.Sprintf("%s/library/sections/watchlist/all?includeGuids=1&X-Plex-Container-Start=%d&X-Plex-Container-Size=100",
			t.discover(), start)
		if err := do(ctx, t.HTTP, t.ID, http.MethodGet, u, token, &c); err != nil {
			return nil, err
		}
		out = append(out, c.MediaContainer.Metadata...)
		start += len(c.MediaContainer.Metadata)
		if len(c.MediaContainer.Metadata) == 0 || start >= c.MediaContainer.TotalSize {
			break
		}
	}
	for i := range out {
		if out[i].TMDbID() != 0 || out[i].RatingKey == "" {
			continue
		}
		var c container
		u := t.discover() + "/library/metadata/" + url.PathEscape(out[i].RatingKey) + "?includeGuids=1"
		if err := do(ctx, t.HTTP, t.ID, http.MethodGet, u, token, &c); err != nil {
			continue
		}
		if len(c.MediaContainer.Metadata) > 0 {
			out[i].Guids = c.MediaContainer.Metadata[0].Guids
		}
	}
	return out, nil
}

// Server is a Plex Media Server.
type Server struct {
	BaseURL string // the chosen connection's URI
	Token   string // the server's access token
	ID      Identity
	HTTP    *http.Client
}

func (s *Server) url(p string, q url.Values) string {
	u := strings.TrimRight(s.BaseURL, "/") + p
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	return u
}

// ServerIdentity is /identity.
type ServerIdentity struct {
	MachineID string
	Version   string
}

// Identity returns the server's machine id and version.
func (s *Server) Identity(ctx context.Context) (ServerIdentity, error) {
	var c container
	if err := do(ctx, s.HTTP, s.ID, http.MethodGet, s.url("/identity", nil), s.Token, &c); err != nil {
		return ServerIdentity{}, err
	}
	if c.MediaContainer.MachineIdentifier == "" {
		return ServerIdentity{}, &Error{Msg: "That address answered, but not like a Plex Media Server."}
	}
	return ServerIdentity{MachineID: c.MediaContainer.MachineIdentifier, Version: c.MediaContainer.Version}, nil
}

// Section is a Plex library.
type Section struct {
	Key      string `json:"key"`
	Type     string `json:"type"` // movie | show | artist
	Title    string `json:"title"`
	Location []struct {
		Path string `json:"path"`
	} `json:"Location"`
}

// Paths returns the section's folders.
func (s Section) Paths() []string {
	out := make([]string, 0, len(s.Location))
	for _, l := range s.Location {
		out = append(out, l.Path)
	}
	return out
}

// Sections lists the server's libraries.
func (s *Server) Sections(ctx context.Context) ([]Section, error) {
	var c container
	if err := do(ctx, s.HTTP, s.ID, http.MethodGet, s.url("/library/sections", nil), s.Token, &c); err != nil {
		return nil, err
	}
	return c.MediaContainer.Directory, nil
}

// Count returns how many titles a library holds.
func (s *Server) Count(ctx context.Context, key string) (int, error) {
	var c container
	q := url.Values{"X-Plex-Container-Start": {"0"}, "X-Plex-Container-Size": {"0"}}
	if err := do(ctx, s.HTTP, s.ID, http.MethodGet, s.url("/library/sections/"+url.PathEscape(key)+"/all", q), s.Token, &c); err != nil {
		return 0, err
	}
	return c.MediaContainer.TotalSize, nil
}

// Refresh scans only folder in library key (a partial scan).
func (s *Server) Refresh(ctx context.Context, key, folder string) error {
	q := url.Values{"path": {folder}}
	return do(ctx, s.HTTP, s.ID, http.MethodGet, s.url("/library/sections/"+url.PathEscape(key)+"/refresh", q), s.Token, nil)
}

// Find looks a film (type 1) or show (type 2) up in library key by
// title, checking the TMDB guid. It returns the ratingKey.
func (s *Server) Find(ctx context.Context, key string, plexType int, tmdbID int, title string, year int) (string, bool, error) {
	var c container
	q := url.Values{"type": {strconv.Itoa(plexType)}, "title": {title}, "includeGuids": {"1"}}
	if err := do(ctx, s.HTTP, s.ID, http.MethodGet, s.url("/library/sections/"+url.PathEscape(key)+"/all", q), s.Token, &c); err != nil {
		return "", false, err
	}
	for _, m := range c.MediaContainer.Metadata {
		if tmdbID != 0 && m.TMDbID() == tmdbID {
			return m.RatingKey, true, nil
		}
	}
	for _, m := range c.MediaContainer.Metadata {
		if strings.EqualFold(m.Title, title) && (year == 0 || m.Year == year) {
			return m.RatingKey, true, nil
		}
	}
	return "", false, nil
}

// PlayURL is the app.plex.tv page for an item on a server.
func PlayURL(webURL, machineID, ratingKey string) string {
	return strings.TrimRight(or(webURL, WebAppURL), "/") + "/#!/server/" + url.PathEscape(machineID) +
		"/details?key=" + url.QueryEscape("/library/metadata/"+ratingKey)
}
