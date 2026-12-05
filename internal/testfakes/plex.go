package testfakes

import (
	"encoding/json"
	"fmt"
	"html"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
)

// PlexAccount is a plex.tv account the fake knows.
type PlexAccount struct {
	ID       int64
	UUID     string
	Username string
	Title    string
	Email    string
	Token    string
	// Access lists the machine ids of servers this account may use.
	Access []string
}

// PlexItem is a title in a fake library or on a watchlist.
type PlexItem struct {
	RatingKey string
	Type      string // movie | show
	Title     string
	Year      int
	TMDbID    int
	Section   string // library key on the server ("" for watchlist-only)
	// HideGuids leaves the TMDB guid out of the watchlist list, so the
	// client must fetch /library/metadata/{ratingKey} (as real plex.tv does
	// for some items).
	HideGuids bool
}

// PlexRefresh is one partial scan the fake server received.
type PlexRefresh struct {
	Section string
	Path    string
}

// PlexSection is a fake library.
type PlexSection struct {
	Key, Type, Title string
	Paths            []string
}

// Plex fakes plex.tv (PIN sign-in, account, resources), the watchlist
// provider (discover.provider.plex.tv), app.plex.tv's approval page and a
// Plex Media Server. Response shapes follow the real services
// (recorded field names in testdata/mediaserver/plex-shapes.json).
type Plex struct {
	TV  *httptest.Server // plex.tv + discover + the app.plex.tv auth page
	PMS *httptest.Server // the media server

	MachineID   string
	ServerName  string
	ServerToken string
	// ConnectionHost is the host the resources list for the local
	// connection (default: the PMS listener's address).
	ConnectionHost string

	mu         sync.Mutex
	accounts   []PlexAccount
	pins       map[int64]*fakePin
	nextPin    atomic.Int64
	watchlists map[string][]PlexItem // token → items
	Sections   []PlexSection
	Items      []PlexItem
	refreshes  []PlexRefresh
	// AutoApprove approves every PIN with this account's token on its
	// second check (tests that don't drive the approval page).
	AutoApprove string
	requests    []string
	// OnPMS, when set, runs as each media-server request arrives, before
	// it is answered, so a test can hold one there (a slow Plex). Set it
	// before the first request.
	OnPMS func(path string)
}

type fakePin struct {
	ID    int64
	Code  string
	Token string
	Check int
}

// NewPlex starts a fake plex.tv and Plex server. Addresses are optional
// (tv, pms); empty means a random loopback port.
func NewPlex(addr ...string) *Plex {
	p := &Plex{MachineID: "a1b2c3d4e5f60718293a4b5c6d7e8f9012345678", ServerName: "Harbour House (Plex)", ServerToken: "plex-server-token-0000",
		pins: map[int64]*fakePin{}, watchlists: map[string][]PlexItem{}}
	p.nextPin.Store(73000)
	p.accounts = []PlexAccount{
		{ID: 1001, UUID: "h0000001", Username: "harbour-h", Title: "H", Email: "owner@home.lan", Token: "plex-owner-token-0001", Access: []string{p.MachineID}},
		{ID: 1002, UUID: "s0000002", Username: "sam-plex", Title: "Sam", Email: "sam@home.lan", Token: "plex-sam-token-0002", Access: []string{p.MachineID}},
		{ID: 1009, UUID: "x0000009", Username: "stranger", Title: "Stranger", Email: "stranger@example.com", Token: "plex-stranger-token-0009"},
	}
	p.Sections = []PlexSection{
		{Key: "1", Type: "movie", Title: "Films", Paths: []string{"/data/films"}},
		{Key: "2", Type: "show", Title: "TV", Paths: []string{"/data/tv"}},
		{Key: "3", Type: "artist", Title: "Music", Paths: []string{"/data/music"}},
	}
	p.Items = []PlexItem{
		{RatingKey: "5101", Type: "movie", Title: "Glass Harbour", Year: 2025, TMDbID: 812002, Section: "1"},
		{RatingKey: "5201", Type: "show", Title: "Undertow", Year: 2025, TMDbID: 1001001, Section: "2"},
	}
	var tvAddr, pmsAddr []string
	if len(addr) > 0 && addr[0] != "" {
		tvAddr = []string{addr[0]}
	}
	if len(addr) > 1 && addr[1] != "" {
		pmsAddr = []string{addr[1]}
	}
	p.TV = newServer(http.HandlerFunc(p.serveTV), tvAddr)
	p.PMS = newServer(http.HandlerFunc(p.servePMS), pmsAddr)
	return p
}

// SetSections replaces the server's libraries, as adding or removing a
// library in Plex does, under the fake's lock.
func (p *Plex) SetSections(s []PlexSection) {
	p.mu.Lock()
	p.Sections = s
	p.mu.Unlock()
}

// SectionsNow returns the server's libraries.
func (p *Plex) SectionsNow() []PlexSection {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]PlexSection(nil), p.Sections...)
}

// Close stops both servers.
func (p *Plex) Close() {
	p.TV.Close()
	p.PMS.Close()
}

// Account returns a known account by username.
func (p *Plex) Account(username string) PlexAccount {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, a := range p.accounts {
		if a.Username == username {
			return a
		}
	}
	return PlexAccount{}
}

// AddToWatchlist puts an item on an account's watchlist.
func (p *Plex) AddToWatchlist(token string, it PlexItem) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.watchlists[token] = append([]PlexItem{it}, p.watchlists[token]...)
}

// Approve signs PIN code in as the account with token (what the person
// does on app.plex.tv).
func (p *Plex) Approve(code, token string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, pin := range p.pins {
		if pin.Code == code {
			pin.Token = token
			return true
		}
	}
	return false
}

// Refreshes returns the partial scans received so far.
func (p *Plex) Refreshes() []PlexRefresh {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]PlexRefresh(nil), p.refreshes...)
}

// Requests returns "METHOD path" for every call (for asserting nothing
// unexpected was sent, e.g. no full-library refresh).
func (p *Plex) Requests() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]string(nil), p.requests...)
}

func (p *Plex) accountByToken(tok string) (PlexAccount, bool) {
	for _, a := range p.accounts {
		if a.Token == tok && tok != "" {
			return a, true
		}
	}
	return PlexAccount{}, false
}

func writeJSONStatus(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func plexToken(r *http.Request) string {
	if t := r.Header.Get("X-Plex-Token"); t != "" {
		return t
	}
	return r.URL.Query().Get("X-Plex-Token")
}

func (p *Plex) serveTV(w http.ResponseWriter, r *http.Request) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.requests = append(p.requests, "tv "+r.Method+" "+r.URL.Path)
	path := r.URL.Path
	switch {
	case path == "/auth" || path == "/auth/":
		p.serveAuthPage(w, r)
		return
	case path == "/fake/approve" && r.Method == http.MethodPost:
		_ = r.ParseForm()
		code, user := r.Form.Get("code"), r.Form.Get("user")
		var tok string
		for _, a := range p.accounts {
			if a.Username == user {
				tok = a.Token
			}
		}
		ok := false
		for _, pin := range p.pins {
			if pin.Code == code && tok != "" {
				pin.Token, ok = tok, true
			}
		}
		if !ok {
			http.Error(w, "unknown code", http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = fmt.Fprint(w, `<!doctype html><title>Plex</title><main><h1>You're signed in</h1><p>Return to StayArrwhile. You can close this window.</p></main>`)
		return
	}
	if r.Header.Get("X-Plex-Client-Identifier") == "" && !strings.HasPrefix(path, "/library/") {
		writeJSONStatus(w, http.StatusBadRequest, map[string]any{"errors": []map[string]any{{"code": 1000, "message": "X-Plex-Client-Identifier is missing"}}})
		return
	}
	switch {
	case path == "/api/v2/pins" && r.Method == http.MethodPost:
		id := p.nextPin.Add(1)
		code := fmt.Sprintf("fk%06dpin%06d", id, id*7%1000000)
		p.pins[id] = &fakePin{ID: id, Code: code}
		writeJSONStatus(w, http.StatusCreated, p.pinJSON(p.pins[id], r))
	case strings.HasPrefix(path, "/api/v2/pins/") && r.Method == http.MethodGet:
		id, _ := strconv.ParseInt(strings.TrimPrefix(path, "/api/v2/pins/"), 10, 64)
		pin, ok := p.pins[id]
		if !ok || r.URL.Query().Get("code") != pin.Code {
			writeJSONStatus(w, http.StatusNotFound, map[string]any{"errors": []map[string]any{{"code": 1020, "message": "Code not found or expired"}}})
			return
		}
		pin.Check++
		if pin.Token == "" && p.AutoApprove != "" && pin.Check >= 2 {
			pin.Token = p.AutoApprove
		}
		writeJSONStatus(w, http.StatusOK, p.pinJSON(pin, r))
	case path == "/api/v2/user":
		a, ok := p.accountByToken(plexToken(r))
		if !ok {
			writeJSONStatus(w, http.StatusUnauthorized, map[string]any{"errors": []map[string]any{{"code": 1001, "message": "User could not be authenticated"}}})
			return
		}
		writeJSONStatus(w, http.StatusOK, map[string]any{
			"id": a.ID, "uuid": a.UUID, "username": a.Username, "title": a.Title, "email": a.Email, "friendlyName": "",
			"locale": nil, "confirmed": true, "joinedAt": 1700000000, "emailOnlyAuth": false, "hasPassword": true, "protected": false,
			"thumb": "https://plex.tv/users/" + a.UUID + "/avatar", "authToken": a.Token, "mailingListStatus": "inactive",
			"scrobbleTypes": "", "country": "GB", "subscription": map[string]any{"active": false, "status": "Inactive"},
			"restricted": false, "home": false, "guest": false, "homeSize": 1, "homeAdmin": false, "maxHomeSize": 15,
			"rememberExpiresAt": 1800000000, "profile": map[string]any{"autoSelectAudio": true}, "entitlements": []string{},
			"roles": []string{}, "services": []any{}, "adsConsent": nil, "twoFactorEnabled": false, "backupCodesCreated": false,
		})
	case path == "/api/v2/resources":
		a, ok := p.accountByToken(plexToken(r))
		if !ok {
			writeJSONStatus(w, http.StatusUnauthorized, map[string]any{"errors": []map[string]any{{"code": 1001, "message": "User could not be authenticated"}}})
			return
		}
		out := []map[string]any{{
			"name": "H's iPhone", "product": "Plex for iOS", "productVersion": "8.40", "platform": "iOS", "platformVersion": "18.1",
			"device": "iPhone", "clientIdentifier": "phone-0001", "createdAt": "2024-01-01T00:00:00Z", "lastSeenAt": "2026-11-20T10:00:00Z",
			"provides": "client,player,pubsub-player", "ownerId": nil, "sourceTitle": nil, "publicAddress": "203.0.113.7",
			"accessToken": "", "owned": true, "home": false, "synced": false, "relay": false, "presence": true,
			"httpsRequired": false, "publicAddressMatches": true, "dnsRebindingProtection": false, "natLoopbackSupported": false,
			"connections": []any{},
		}}
		for _, m := range a.Access {
			if m != p.MachineID {
				continue
			}
			pmsURL, _ := url.Parse(p.PMS.URL)
			host, port := pmsURL.Hostname(), pmsURL.Port()
			if p.ConnectionHost != "" {
				host = p.ConnectionHost
			}
			portN, _ := strconv.Atoi(port)
			out = append(out, map[string]any{
				"name": p.ServerName, "product": "Plex Media Server", "productVersion": "1.41.2.9200-c6bbc1b53", "platform": "Linux",
				"platformVersion": "6.8", "device": "Docker Container", "clientIdentifier": p.MachineID,
				"createdAt": "2023-05-01T00:00:00Z", "lastSeenAt": "2026-11-20T10:58:00Z", "provides": "server",
				"ownerId": nil, "sourceTitle": nil, "publicAddress": "203.0.113.7", "accessToken": p.ServerToken,
				"owned": a.Username == "harbour-h", "home": false, "synced": false, "relay": true, "presence": true,
				"httpsRequired": false, "publicAddressMatches": true, "dnsRebindingProtection": false, "natLoopbackSupported": true,
				"connections": []map[string]any{
					// A remote address listed first (as plex.tv often does), so the client must sort local first.
					{"protocol": "https", "address": "203.0.113.7", "port": 32400, "uri": "https://203-0-113-7.fake.plex.direct:32400", "local": false, "relay": false, "IPv6": false},
					{"protocol": "http", "address": host, "port": portN, "uri": "http://" + host + ":" + port, "local": true, "relay": false, "IPv6": false},
					{"protocol": "https", "address": "198.51.100.1", "port": 8443, "uri": "https://198-51-100-1.fake.plex.direct:8443", "local": false, "relay": true, "IPv6": false},
				},
			})
		}
		writeJSONStatus(w, http.StatusOK, out)
	case path == "/library/sections/watchlist/all":
		tok := plexToken(r)
		if _, ok := p.accountByToken(tok); !ok {
			writeJSONStatus(w, http.StatusUnauthorized, map[string]any{"error": "unauthorized"}) //nolint:misspell // plex.tv's own words
			return
		}
		items := p.watchlists[tok]
		start, _ := strconv.Atoi(r.URL.Query().Get("X-Plex-Container-Start"))
		size, _ := strconv.Atoi(r.URL.Query().Get("X-Plex-Container-Size"))
		if size <= 0 {
			size = 50
		}
		end := start + size
		if end > len(items) {
			end = len(items)
		}
		if start > len(items) {
			start = len(items)
		}
		meta := []map[string]any{}
		for _, it := range items[start:end] {
			m := plexMeta(it)
			if it.HideGuids {
				delete(m, "Guid")
			}
			meta = append(meta, m)
		}
		writeJSONStatus(w, http.StatusOK, map[string]any{"MediaContainer": map[string]any{
			"librarySectionID": "watchlist", "librarySectionTitle": "Watchlist", "offset": start, "totalSize": len(items),
			"identifier": "tv.plex.provider.discover", "size": len(meta), "Metadata": meta}})
	case strings.HasPrefix(path, "/library/metadata/"):
		key := strings.TrimPrefix(path, "/library/metadata/")
		for _, list := range p.watchlists {
			for _, it := range list {
				if it.RatingKey == key {
					writeJSONStatus(w, http.StatusOK, map[string]any{"MediaContainer": map[string]any{"size": 1,
						"identifier": "tv.plex.provider.discover", "Metadata": []any{plexMeta(it)}}})
					return
				}
			}
		}
		writeJSONStatus(w, http.StatusNotFound, map[string]any{"error": "not found"})
	default:
		http.NotFound(w, r)
	}
}

func (p *Plex) pinJSON(pin *fakePin, r *http.Request) map[string]any {
	var tok any
	if pin.Token != "" {
		tok = pin.Token
	}
	return map[string]any{
		"id": pin.ID, "code": pin.Code, "product": r.Header.Get("X-Plex-Product"), "trusted": false, "qr": "https://plex.tv/api/v2/pins/qr/" + pin.Code,
		"clientIdentifier": r.Header.Get("X-Plex-Client-Identifier"),
		"location": map[string]any{"code": "GB", "european_union_member": false, "continent_code": "EU", "country": "United Kingdom",
			"city": "London", "time_zone": "Europe/London", "postal_code": "SW1", "in_privacy_restricted_country": false,
			"in_privacy_restricted_region": false, "subdivisions": "England", "coordinates": "51.5, -0.1"},
		"expiresIn": 1800, "createdAt": "2026-11-20T10:58:00Z", "expiresAt": "2026-11-20T11:28:00Z",
		"authToken": tok, "newRegistration": nil,
	}
}

func plexMeta(it PlexItem) map[string]any {
	typ := it.Type
	m := map[string]any{
		"ratingKey": it.RatingKey, "key": "/library/metadata/" + it.RatingKey, "guid": "plex://" + typ + "/" + it.RatingKey,
		"type": typ, "title": it.Title, "year": it.Year, "thumb": "/library/metadata/" + it.RatingKey + "/thumb",
		"Guid": []map[string]string{{"id": fmt.Sprintf("tmdb://%d", it.TMDbID)}, {"id": "imdb://tt" + strconv.Itoa(9000000+it.TMDbID%1000000)}},
	}
	if it.TMDbID == 0 {
		m["Guid"] = []map[string]string{}
	}
	return m
}

// serveAuthPage is the fake app.plex.tv/auth: a page that signs the PIN
// in as one of the fake accounts (the code is in the URL fragment).
func (p *Plex) serveAuthPage(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	var b strings.Builder
	b.WriteString(`<!doctype html><html lang="en"><head><meta charset="utf-8"><title>Plex (fake) · sign in</title></head><body><main>`)
	b.WriteString(`<h1>Sign in to Plex (fake)</h1><p>Fake plex.tv for tests: pick an account to approve the sign-in.</p>`)
	b.WriteString(`<form method="post" action="/fake/approve"><input type="hidden" name="code" id="code">`)
	for _, a := range p.accounts {
		b.WriteString(`<button type="submit" name="user" value="` + html.EscapeString(a.Username) + `">Sign in as ` + html.EscapeString(a.Title) + `</button> `)
	}
	b.WriteString(`</form><script>var h=location.hash.replace(/^#\??/,'');var q=new URLSearchParams(h);document.getElementById('code').value=q.get('code')||'';</script>`)
	b.WriteString(`</main></body></html>`)
	_, _ = w.Write([]byte(b.String()))
}

func (p *Plex) servePMS(w http.ResponseWriter, r *http.Request) {
	if p.OnPMS != nil {
		p.OnPMS(r.URL.Path)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.requests = append(p.requests, "pms "+r.Method+" "+r.URL.Path)
	if r.URL.Path != "/identity" && plexToken(r) != p.ServerToken {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte("<html><head><title>Unauthorized</title></head><body><h1>401 Unauthorized</h1></body></html>")) //nolint:misspell // what Plex sends
		return
	}
	path := r.URL.Path
	switch {
	case path == "/identity":
		writeJSONStatus(w, http.StatusOK, map[string]any{"MediaContainer": map[string]any{"size": 0, "apiVersion": "1.1.1", "claimed": true,
			"machineIdentifier": p.MachineID, "version": "1.41.2.9200-c6bbc1b53"}})
	case path == "/library/sections":
		dirs := []map[string]any{}
		for _, s := range p.Sections {
			locs := []map[string]any{}
			for i, pa := range s.Paths {
				locs = append(locs, map[string]any{"id": i + 1, "path": pa})
			}
			dirs = append(dirs, map[string]any{"allowSync": true, "art": "/:/resources/" + s.Type + "-fanart.jpg", "composite": "/library/sections/" + s.Key + "/composite/1",
				"filters": true, "refreshing": false, "thumb": "/:/resources/" + s.Type + ".png", "key": s.Key, "type": s.Type, "title": s.Title,
				"agent": "tv.plex.agents." + s.Type, "scanner": "Plex " + s.Type + "", "language": "en-GB", "uuid": "uuid-" + s.Key,
				"updatedAt": 1763600000, "createdAt": 1700000000, "scannedAt": 1763600000, "content": true, "directory": true,
				"contentChangedAt": 1234, "hidden": 0, "Location": locs})
		}
		writeJSONStatus(w, http.StatusOK, map[string]any{"MediaContainer": map[string]any{"size": len(dirs), "allowSync": false, "title1": "Plex Library", "Directory": dirs}})
	case strings.HasPrefix(path, "/library/sections/") && strings.HasSuffix(path, "/refresh"):
		key := strings.TrimSuffix(strings.TrimPrefix(path, "/library/sections/"), "/refresh")
		p.refreshes = append(p.refreshes, PlexRefresh{Section: key, Path: r.URL.Query().Get("path")})
		w.WriteHeader(http.StatusOK)
	case strings.HasPrefix(path, "/library/sections/") && strings.HasSuffix(path, "/all"):
		key := strings.TrimSuffix(strings.TrimPrefix(path, "/library/sections/"), "/all")
		title := strings.ToLower(r.URL.Query().Get("title"))
		meta := []map[string]any{}
		total := 0
		for _, it := range p.Items {
			if it.Section != key {
				continue
			}
			total++
			if title != "" && !strings.Contains(strings.ToLower(it.Title), title) {
				continue
			}
			meta = append(meta, plexMeta(it))
		}
		size, _ := strconv.Atoi(r.URL.Query().Get("X-Plex-Container-Size"))
		if r.URL.Query().Has("X-Plex-Container-Size") && size == 0 {
			meta = []map[string]any{}
		}
		writeJSONStatus(w, http.StatusOK, map[string]any{"MediaContainer": map[string]any{"size": len(meta), "totalSize": total, "offset": 0,
			"librarySectionID": key, "Metadata": meta}})
	default:
		http.NotFound(w, r)
	}
}

// AddItem puts a title in one of the fake server's libraries.
func (p *Plex) AddItem(it PlexItem) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.Items = append(p.Items, it)
}
