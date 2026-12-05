package testfakes

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strconv"
	"strings"
	"sync"
)

// JellyfinUser is an account on the fake Jellyfin.
type JellyfinUser struct {
	ID       string
	Name     string
	Password string
	Admin    bool
	Disabled bool
}

// JellyfinMessage is a message shown on a session.
type JellyfinMessage struct {
	SessionID, UserID, Header, Text string
}

// JellyfinItem is a library item.
type JellyfinItem struct {
	ID, Name, Type string // Type: Movie | Series
	Year           int
	TMDbID         int
	Library        string // virtual folder name
}

// JellyfinLibrary is a virtual folder.
type JellyfinLibrary struct {
	Name, CollectionType, ItemID string
	Locations                    []string
}

// Jellyfin fakes a Jellyfin 10.10 server: system info, virtual folders,
// items, path-scoped library updates, AuthenticateByName, sessions and
// session messages. Response shapes follow the real API.
type Jellyfin struct {
	*httptest.Server
	APIKey   string
	ServerID string

	mu        sync.Mutex
	Users     []JellyfinUser
	Libraries []JellyfinLibrary
	Items     []JellyfinItem
	// Sessions maps a user id to their open session ids.
	Sessions  map[string][]string
	tokens    map[string]string // access token → user id
	updates   [][]string
	messages  []JellyfinMessage
	logouts   int
	requests  []string
	nextToken int
}

var tokenRe = regexp.MustCompile(`Token="([^"]*)"`)

// NewJellyfin starts the fake ("Harbour House", fixture users).
func NewJellyfin(apiKey string, addr ...string) *Jellyfin {
	j := &Jellyfin{APIKey: apiKey, ServerID: "f0e1d2c3b4a5968778695a4b3c2d1e0f", tokens: map[string]string{},
		Sessions: map[string][]string{}}
	j.Users = []JellyfinUser{
		{ID: "a1000000000000000000000000000001", Name: "h", Password: "h-jellyfin-pass", Admin: true},
		{ID: "a1000000000000000000000000000002", Name: "sam", Password: "sam-jellyfin-pass"},
		{ID: "a1000000000000000000000000000003", Name: "mia", Password: "mia-jellyfin-pass"},
		{ID: "a1000000000000000000000000000004", Name: "theo", Password: "theo-jellyfin-pass"},
	}
	j.Sessions["a1000000000000000000000000000002"] = []string{"sess-sam-phone", "sess-sam-tv"}
	j.Libraries = []JellyfinLibrary{
		{Name: "TV", CollectionType: "tvshows", ItemID: "lib-tv", Locations: []string{"/data/tv"}},
		{Name: "Films", CollectionType: "movies", ItemID: "lib-films", Locations: []string{"/data/films"}},
		{Name: "Music", CollectionType: "music", ItemID: "lib-music", Locations: []string{"/data/music"}},
	}
	j.Items = []JellyfinItem{
		{ID: "jf-glass-harbour", Name: "Glass Harbour", Type: "Movie", Year: 2025, TMDbID: 812002, Library: "Films"},
		{ID: "jf-undertow", Name: "Undertow", Type: "Series", Year: 2025, TMDbID: 1001001, Library: "TV"},
	}
	j.Server = newServer(http.HandlerFunc(j.serve), addr)
	return j
}

// Updates returns the paths of every /Library/Media/Updated call.
func (j *Jellyfin) Updates() [][]string {
	j.mu.Lock()
	defer j.mu.Unlock()
	out := make([][]string, len(j.updates))
	copy(out, j.updates)
	return out
}

// Messages returns the messages shown on sessions.
func (j *Jellyfin) Messages() []JellyfinMessage {
	j.mu.Lock()
	defer j.mu.Unlock()
	return append([]JellyfinMessage(nil), j.messages...)
}

// Logouts counts ended sign-in sessions.
func (j *Jellyfin) Logouts() int {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.logouts
}

// Requests returns "METHOD path" for every call.
func (j *Jellyfin) Requests() []string {
	j.mu.Lock()
	defer j.mu.Unlock()
	return append([]string(nil), j.requests...)
}

// AddItem adds a library item.
func (j *Jellyfin) AddItem(it JellyfinItem) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.Items = append(j.Items, it)
}

func (j *Jellyfin) token(r *http.Request) string {
	if t := r.Header.Get("X-Emby-Token"); t != "" {
		return t
	}
	for _, h := range []string{r.Header.Get("Authorization"), r.Header.Get("X-Emby-Authorization")} {
		if m := tokenRe.FindStringSubmatch(h); m != nil {
			return m[1]
		}
	}
	return r.URL.Query().Get("api_key")
}

func (j *Jellyfin) serve(w http.ResponseWriter, r *http.Request) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.requests = append(j.requests, r.Method+" "+r.URL.Path)
	path := r.URL.Path
	if path == "/Users/AuthenticateByName" && r.Method == http.MethodPost {
		var in struct{ Username, Pw string }
		_ = json.NewDecoder(r.Body).Decode(&in)
		for _, u := range j.Users {
			if strings.EqualFold(u.Name, in.Username) && u.Password == in.Pw {
				j.nextToken++
				tok := "jf-access-" + strconv.Itoa(j.nextToken) + "-" + u.ID[len(u.ID)-4:]
				j.tokens[tok] = u.ID
				writeJSONStatus(w, http.StatusOK, map[string]any{"User": j.userJSON(u), "SessionInfo": map[string]any{"Id": "auth-" + tok, "UserId": u.ID},
					"AccessToken": tok, "ServerId": j.ServerID})
				return
			}
		}
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte("Error processing request."))
		return
	}
	tok := j.token(r)
	userID, isUser := j.tokens[tok]
	if tok == "" || (tok != j.APIKey && !isUser) {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	admin := tok == j.APIKey
	for _, u := range j.Users {
		if u.ID == userID && u.Admin {
			admin = true
		}
	}
	switch {
	case path == "/System/Info":
		writeJSONStatus(w, http.StatusOK, map[string]any{"OperatingSystemDisplayName": "Linux", "HasPendingRestart": false, "IsShuttingDown": false,
			"SupportsLibraryMonitor": true, "WebSocketPortNumber": 8096, "CanSelfRestart": true, "CanLaunchWebBrowser": false,
			"ProgramDataPath": "/config", "WebPath": "/jellyfin/jellyfin-web", "ItemsByNamePath": "/config/metadata",
			"CachePath": "/cache", "LogPath": "/config/log", "InternalMetadataPath": "/config/metadata", "TranscodingTempPath": "/cache/transcodes",
			"HasUpdateAvailable": false, "EncoderLocation": "System", "SystemArchitecture": "X64",
			"LocalAddress": j.URL, "ServerName": "Harbour House", "Version": "10.10.3", "ProductName": "Jellyfin Server",
			"OperatingSystem": "", "Id": j.ServerID, "StartupWizardCompleted": true})
	case path == "/Library/VirtualFolders" && admin:
		out := []map[string]any{}
		for _, l := range j.Libraries {
			out = append(out, map[string]any{"Name": l.Name, "Locations": l.Locations, "CollectionType": l.CollectionType,
				"LibraryOptions": map[string]any{"Enabled": true, "EnableRealtimeMonitor": true}, "ItemId": l.ItemID,
				"PrimaryImageItemId": l.ItemID, "RefreshStatus": "Idle"})
		}
		writeJSONStatus(w, http.StatusOK, out)
	case path == "/Library/Media/Updated" && r.Method == http.MethodPost && admin:
		var in struct {
			Updates []struct{ Path, UpdateType string }
		}
		_ = json.NewDecoder(r.Body).Decode(&in)
		var ps []string
		for _, u := range in.Updates {
			ps = append(ps, u.Path)
		}
		j.updates = append(j.updates, ps)
		w.WriteHeader(http.StatusNoContent)
	case path == "/Items":
		q := r.URL.Query()
		if q.Get("Limit") == "0" {
			n := 0
			for _, l := range j.Libraries {
				if l.ItemID == q.Get("ParentId") {
					for _, it := range j.Items {
						if it.Library == l.Name {
							n++
						}
					}
				}
			}
			writeJSONStatus(w, http.StatusOK, map[string]any{"Items": []any{}, "TotalRecordCount": n, "StartIndex": 0})
			return
		}
		term := strings.ToLower(q.Get("searchTerm"))
		items := []map[string]any{}
		for _, it := range j.Items {
			if t := q.Get("IncludeItemTypes"); t != "" && t != it.Type {
				continue
			}
			if term != "" && !strings.Contains(strings.ToLower(it.Name), term) {
				continue
			}
			items = append(items, map[string]any{"Name": it.Name, "ServerId": j.ServerID, "Id": it.ID, "ProductionYear": it.Year,
				"Type": it.Type, "IsFolder": it.Type == "Series", "ProviderIds": map[string]string{"Tmdb": strconv.Itoa(it.TMDbID), "Imdb": "tt0000001"}})
		}
		writeJSONStatus(w, http.StatusOK, map[string]any{"Items": items, "TotalRecordCount": len(items), "StartIndex": 0})
	case path == "/Users" && admin:
		out := []map[string]any{}
		for _, u := range j.Users {
			out = append(out, j.userJSON(u))
		}
		writeJSONStatus(w, http.StatusOK, out)
	case path == "/Sessions" && r.Method == http.MethodGet:
		out := []map[string]any{}
		for uid, ids := range j.Sessions {
			for _, id := range ids {
				out = append(out, map[string]any{"Id": id, "UserId": uid, "Client": "Jellyfin Web", "DeviceName": "Phone",
					"SupportsRemoteControl": true, "IsActive": true})
			}
		}
		writeJSONStatus(w, http.StatusOK, out)
	case path == "/Sessions/Logout" && r.Method == http.MethodPost:
		delete(j.tokens, tok)
		j.logouts++
		w.WriteHeader(http.StatusNoContent)
	case strings.HasPrefix(path, "/Sessions/") && strings.HasSuffix(path, "/Message") && r.Method == http.MethodPost && admin:
		id := strings.TrimSuffix(strings.TrimPrefix(path, "/Sessions/"), "/Message")
		var in struct{ Header, Text string }
		_ = json.NewDecoder(r.Body).Decode(&in)
		uid := ""
		for u, ids := range j.Sessions {
			for _, s := range ids {
				if s == id {
					uid = u
				}
			}
		}
		if uid == "" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		j.messages = append(j.messages, JellyfinMessage{SessionID: id, UserID: uid, Header: in.Header, Text: in.Text})
		w.WriteHeader(http.StatusNoContent)
	default:
		if !admin {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		http.NotFound(w, r)
	}
}

func (j *Jellyfin) userJSON(u JellyfinUser) map[string]any {
	return map[string]any{"Name": u.Name, "ServerId": j.ServerID, "Id": u.ID, "HasPassword": true, "HasConfiguredPassword": true,
		"EnableAutoLogin": false, "LastLoginDate": "2026-11-20T09:41:00Z", "LastActivityDate": "2026-11-20T09:41:00Z",
		"Configuration": map[string]any{"PlayDefaultAudioTrack": true}, "Policy": map[string]any{"IsAdministrator": u.Admin,
			"IsHidden": false, "IsDisabled": u.Disabled, "EnableAllFolders": true, "AuthenticationProviderId": "Jellyfin.Server.Implementations.Users.DefaultAuthenticationProvider"}}
}
