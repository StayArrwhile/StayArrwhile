// Package qbittorrent drives qBittorrent through its WebUI API v2.
package qbittorrent

import (
	"bytes"
	"context"
	"crypto/sha1" //nolint:gosec // BitTorrent v1 info hashes are SHA-1 by definition
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/downloads/client"
	"github.com/stayarrwhile/stayarrwhile/internal/httpx"
	"github.com/stayarrwhile/stayarrwhile/internal/pathmatch"
)

// Client is a qBittorrent connection.
type Client struct {
	BaseURL  string // http://host:port[/base]
	Username string
	Password string
	HTTP     *http.Client

	mu  sync.Mutex
	sid *http.Cookie // the session cookie, under the name qBittorrent gave it
}

var _ client.Client = (*Client)(nil)

// ErrAuth means the username or password was refused.
var ErrAuth = errors.New("qBittorrent refused the username or password")

// ErrNoSession means qBittorrent accepted the sign-in but sent no session
// cookie StayArrwhile recognises.
var ErrNoSession = errors.New("qBittorrent accepted the sign-in but sent no session cookie; check that nothing between StayArrwhile and qBittorrent (a proxy, for example) strips cookies")

// isSessionCookie reports whether a cookie is qBittorrent's session: "SID"
// up to 5.1, "QBT_SID_<port>" from 5.2.0.
func isSessionCookie(name string) bool {
	return name == "SID" || strings.HasPrefix(name, "QBT_SID")
}

func (c *Client) login(ctx context.Context) error {
	form := url.Values{"username": {c.Username}, "password": {c.Password}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+"/api/v2/auth/login", strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Referer", c.BaseURL)
	resp, err := httpx.Do(c.HTTP, nil, "", req)
	if err != nil {
		var se *httpx.StatusError
		if errors.As(err, &se) {
			switch se.Code {
			case http.StatusUnauthorized: // 5.2.0+: wrong user name or password
				return ErrAuth
			case http.StatusForbidden:
				return errors.New("qBittorrent has banned this address after too many failed sign-ins; wait or restart it")
			}
		}
		return fmt.Errorf("qBittorrent sign-in: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	// Up to 5.1: 200 with "Ok." or "Fails.". From 5.2.0: 204 with no body on
	// success, 401 on failure (above). Accept any 2xx that isn't "Fails.".
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
	if strings.HasPrefix(strings.TrimSpace(string(body)), "Fails") {
		return ErrAuth
	}
	for _, ck := range resp.Cookies() {
		if isSessionCookie(ck.Name) && ck.Value != "" {
			c.sid = &http.Cookie{Name: ck.Name, Value: ck.Value} //nolint:gosec // a request cookie sent back to the client, not one we set
		}
	}
	if c.sid == nil {
		return ErrNoSession
	}
	return nil
}

// do sends a request with the session cookie, signing in again once if
// the session expired.
func (c *Client) do(ctx context.Context, method, path string, body func() (io.Reader, string)) ([]byte, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for attempt := 0; attempt < 2; attempt++ {
		if c.sid == nil {
			if err := c.login(ctx); err != nil {
				return nil, err
			}
		}
		var rd io.Reader
		ctype := ""
		if body != nil {
			rd, ctype = body()
		}
		req, err := http.NewRequestWithContext(ctx, method, c.BaseURL+path, rd)
		if err != nil {
			return nil, err
		}
		if ctype != "" {
			req.Header.Set("Content-Type", ctype)
		}
		req.Header.Set("Referer", c.BaseURL)
		req.AddCookie(c.sid)
		resp, err := httpx.Do(c.HTTP, nil, "", req)
		if err != nil {
			var se *httpx.StatusError
			if errors.As(err, &se) && se.Code == http.StatusForbidden && attempt == 0 {
				c.sid = nil // expired session
				continue
			}
			return nil, fmt.Errorf("qBittorrent %w", err)
		}
		b, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
		_ = resp.Body.Close()
		return b, err
	}
	return nil, ErrAuth
}

// Test signs in and reads the version.
func (c *Client) Test(ctx context.Context) (string, error) {
	b, err := c.do(ctx, http.MethodGet, "/api/v2/app/version", nil)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(b)), nil
}

var btih = regexp.MustCompile(`(?i)xt=urn:btih:([a-z0-9]{32,40})`)

// HashFromMagnet extracts the info hash from a magnet link.
func HashFromMagnet(m string) string {
	s := btih.FindStringSubmatch(m)
	if s == nil {
		return ""
	}
	h := strings.ToLower(s[1])
	if len(h) == 32 { // base32
		return ""
	}
	return h
}

// Add adds a torrent (magnet or .torrent data) to a category and returns
// its info hash.
func (c *Client) Add(ctx context.Context, a client.Add) (string, error) {
	if err := c.ensureCategory(ctx, a.Category); err != nil {
		return "", err
	}
	hash := ""
	var fields func(w *multipart.Writer) error
	switch {
	case len(a.Data) > 0:
		h, err := InfoHash(a.Data)
		if err != nil {
			return "", fmt.Errorf("the .torrent file is damaged: %w", err)
		}
		hash = h
		fields = func(w *multipart.Writer) error {
			name := a.FileName
			if name == "" {
				name = hash + ".torrent"
			}
			fw, err := w.CreateFormFile("torrents", name)
			if err != nil {
				return err
			}
			_, err = fw.Write(a.Data)
			return err
		}
	case strings.HasPrefix(strings.ToLower(a.URL), "magnet:"):
		hash = HashFromMagnet(a.URL)
		fields = func(w *multipart.Writer) error { return w.WriteField("urls", a.URL) }
	default:
		return "", errors.New("qBittorrent needs a magnet link or the .torrent file")
	}
	if hash == "" {
		return "", errors.New("couldn't read the torrent's info hash")
	}
	body, err := c.do(ctx, http.MethodPost, "/api/v2/torrents/add", func() (io.Reader, string) {
		var buf bytes.Buffer
		w := multipart.NewWriter(&buf)
		_ = fields(w)
		_ = w.WriteField("category", a.Category)
		// Start it whatever "Do not start the download automatically"
		// says: qBittorrent 5 reads "stopped", 4.x "paused", and each
		// ignores the other (audit C1-3).
		_ = w.WriteField("stopped", "false")
		_ = w.WriteField("paused", "false")
		_ = w.Close()
		return &buf, w.FormDataContentType()
	})
	var se *httpx.StatusError
	conflict := errors.As(err, &se) && se.Code == http.StatusConflict
	if err != nil && !conflict {
		return "", err
	}
	// qBittorrent 5.x answers 409 Conflict when the torrent is already in
	// it (up to 4.x, 200 "Fails."): added earlier, by hand or by another
	// app. Retrying can't change that (field notes item 59).
	if conflict || strings.HasPrefix(strings.TrimSpace(string(body)), "Fails") {
		return c.alreadyThere(ctx, hash, a.Category)
	}
	return hash, nil
}

// alreadyThere looks up a torrent qBittorrent refused to add: in our
// category it is ours to follow (its hash is returned); elsewhere it's
// client.InClient. Not listed at all, qBittorrent refused it for another
// reason.
func (c *Client) alreadyThere(ctx context.Context, hash, category string) (string, error) {
	b, err := c.do(ctx, http.MethodGet, "/api/v2/torrents/info?hashes="+url.QueryEscape(hash), nil)
	if err != nil {
		return "", fmt.Errorf("qBittorrent refused the torrent (it may already have it), and listing it failed: %w", err)
	}
	var ts []torrent
	_ = json.Unmarshal(b, &ts)
	for _, t := range ts {
		if !strings.EqualFold(t.Hash, hash) {
			continue
		}
		if t.Category == category {
			return strings.ToLower(t.Hash), nil
		}
		return "", &client.InClient{ID: strings.ToLower(t.Hash), Name: t.Name, Category: t.Category}
	}
	return "", fmt.Errorf("qBittorrent %w (409 Conflict) and doesn't list it; its log says why", client.ErrRefused)
}

func (c *Client) ensureCategory(ctx context.Context, cat string) error {
	if cat == "" {
		return nil
	}
	b, err := c.do(ctx, http.MethodGet, "/api/v2/torrents/categories", nil)
	if err != nil {
		return err
	}
	var cats map[string]any
	if json.Unmarshal(b, &cats) == nil {
		if _, ok := cats[cat]; ok {
			return nil
		}
	}
	form := url.Values{"category": {cat}, "savePath": {""}}
	_, err = c.do(ctx, http.MethodPost, "/api/v2/torrents/createCategory", func() (io.Reader, string) {
		return strings.NewReader(form.Encode()), "application/x-www-form-urlencoded"
	})
	// 409 Conflict: there already (another grab created it since the list
	// was read, the first two grabs on a new install), or a name it refuses.
	// A second look tells which.
	var se *httpx.StatusError
	if errors.As(err, &se) && se.Code == http.StatusConflict {
		if b, lerr := c.do(ctx, http.MethodGet, "/api/v2/torrents/categories", nil); lerr == nil && json.Unmarshal(b, &cats) == nil {
			if _, ok := cats[cat]; ok {
				return nil
			}
		}
	}
	return err
}

type torrent struct {
	Hash        string  `json:"hash"`
	Name        string  `json:"name"`
	Size        int64   `json:"size"`
	TotalSize   int64   `json:"total_size"`
	Progress    float64 `json:"progress"`
	DLSpeed     int64   `json:"dlspeed"`
	ETA         int64   `json:"eta"`
	State       string  `json:"state"`
	Category    string  `json:"category"`
	SavePath    string  `json:"save_path"`
	ContentPath string  `json:"content_path"`
	// DownloadPath is "Keep incomplete torrents in" ("" when it is off).
	DownloadPath string `json:"download_path"`
	AmountLeft   int64  `json:"amount_left"`
	NumSeeds     int    `json:"num_seeds"`
	NumComplete  int    `json:"num_complete"`
	// Private is reported from qBittorrent 5.0 (nil before).
	Private *bool `json:"private"`
}

// Items lists torrents in a category.
func (c *Client) Items(ctx context.Context, category string) ([]client.Item, error) {
	path := "/api/v2/torrents/info"
	if category != "" {
		path += "?category=" + url.QueryEscape(category)
	}
	b, err := c.do(ctx, http.MethodGet, path, nil)
	if err != nil {
		return nil, err
	}
	var ts []torrent
	if err := json.Unmarshal(b, &ts); err != nil {
		return nil, fmt.Errorf("qBittorrent sent an unexpected torrent list: %w", err)
	}
	out := make([]client.Item, 0, len(ts))
	for _, t := range ts {
		size := t.Size
		if size == 0 {
			size = t.TotalSize
		}
		it := client.Item{
			ID: strings.ToLower(t.Hash), Title: t.Name, Category: t.Category, Size: size, Left: t.AmountLeft,
			Progress: t.Progress, SpeedBps: t.DLSpeed, Seeders: max(t.NumSeeds, t.NumComplete),
			OutputPath: t.ContentPath, Private: t.Private != nil && *t.Private,
		}
		if it.OutputPath == "" {
			it.OutputPath = strings.TrimRight(t.SavePath, "/\\") + "/" + t.Name
		}
		if t.ETA > 0 && t.ETA < 8640000 {
			it.ETA = time.Duration(t.ETA) * time.Second
		}
		switch t.State {
		case "error", "missingFiles":
			it.State, it.Message, it.Fault = client.Warning, "qBittorrent reports "+t.State, true
		case "pausedUP", "stoppedUP":
			it.State, it.SeedingDone = client.Completed, true
		case "uploading", "stalledUP", "queuedUP", "forcedUP", "checkingUP":
			it.State = client.Completed
		case "pausedDL", "stoppedDL":
			it.State = client.Paused
		case "queuedDL", "checkingDL", "checkingResumeData", "allocating":
			it.State = client.Queued
		case "metaDL", "forcedMetaDL":
			it.State, it.Message, it.Metadata = client.Queued, "Fetching metadata from peers", true
		case "stalledDL":
			it.State, it.Message = client.Warning, "Stalled: no peers are sending data"
		case "moving":
			it.State, it.Message = client.Moving, "qBittorrent is moving the files to its save folder"
		default:
			it.State = client.Downloading
		}
		if t.Progress >= 1 && it.State != client.Warning && it.State != client.Moving {
			it.State = client.Completed
		}
		// Finished, but still in the incomplete folder: qBittorrent moves the
		// files to the save path next, so they aren't where they'll stay.
		// content_path follows the files (TorrentImpl::contentPath is built
		// from libtorrent's current save_path), download_path and save_path
		// are the settings (src/webui/api/serialize/serialize_torrent.cpp).
		if it.State == client.Completed && stillIncomplete(t) {
			it.State, it.Message, it.SeedingDone = client.Moving, "Waiting for qBittorrent to move the files to its save folder", false
		}
		// A torrent of several files under "Don't create subfolder" has no
		// folder of its own: qBittorrent reports its save folder as the
		// content path, and importing that would take another download's
		// files (audit C1-2). Held with the reason, as Sonarr and Radarr do;
		// Fault keeps the stalled rescue away from it.
		if it.State == client.Completed && contentIsBaseFolder(t) {
			it.State, it.Message, it.Fault, it.SeedingDone = client.Warning, NoSubfolderMessage, true, false
		}
		out = append(out, it)
	}
	return out, nil
}

// NoSubfolderMessage says why a torrent laid out without a folder of its
// own isn't imported, and what to change.
const NoSubfolderMessage = "qBittorrent saved this download's files loose in its save folder (Torrent content layout: Don't create subfolder), " +
	"so they can't be told apart from the other downloads there, and it won't be imported. In qBittorrent, set " +
	"Options › Downloads › Torrent content layout to Original or Create subfolder, then remove this download and search again."

// contentIsBaseFolder reports whether a torrent's content path is its save
// folder (or incomplete folder) itself.
func contentIsBaseFolder(t torrent) bool {
	if strings.TrimSpace(t.ContentPath) == "" {
		return false
	}
	return pathmatch.Same(t.ContentPath, t.SavePath) || (t.DownloadPath != "" && pathmatch.Same(t.ContentPath, t.DownloadPath))
}

// stillIncomplete reports whether a torrent's content is in its
// incomplete folder (download_path) rather than its save path. When one
// folder holds the other, the deeper match is where the files are.
// qBittorrent on Windows reports drive-letter paths, which compare without
// regard to case (pathmatch).
func stillIncomplete(t torrent) bool {
	dl, save := pathmatch.Norm(t.DownloadPath), pathmatch.Norm(t.SavePath)
	if dl == "" || strings.TrimSpace(t.ContentPath) == "" || pathmatch.Same(dl, save) {
		return false
	}
	_, inDL := pathmatch.Within(t.ContentPath, dl)
	_, inSave := pathmatch.Within(t.ContentPath, save)
	if inDL && inSave {
		return len(dl) > len(save)
	}
	return inDL
}

// Remove deletes a torrent.
func (c *Client) Remove(ctx context.Context, id string, deleteData bool) error {
	form := url.Values{"hashes": {id}, "deleteFiles": {fmt.Sprint(deleteData)}}
	_, err := c.do(ctx, http.MethodPost, "/api/v2/torrents/delete", func() (io.Reader, string) {
		return strings.NewReader(form.Encode()), "application/x-www-form-urlencoded"
	})
	return err
}

// InfoHash computes a v1 info hash: SHA-1 of the bencoded "info" dict.
func InfoHash(torrent []byte) (string, error) {
	if len(torrent) == 0 || torrent[0] != 'd' {
		return "", errors.New("not a bencoded dictionary")
	}
	i := 1
	for i < len(torrent) && torrent[i] != 'e' {
		key, next, err := bstring(torrent, i)
		if err != nil {
			return "", err
		}
		end, err := bskip(torrent, next, 0)
		if err != nil {
			return "", err
		}
		if key == "info" {
			sum := sha1.Sum(torrent[next:end]) //nolint:gosec // see import
			return hex.EncodeToString(sum[:]), nil
		}
		i = end
	}
	return "", errors.New("no info dictionary")
}

// IsPrivate reports whether a .torrent is private: its info dictionary has
// "private" set to 1 (BEP 27), as private trackers' torrents do. A damaged
// file is not private.
func IsPrivate(torrent []byte) bool {
	if len(torrent) == 0 || torrent[0] != 'd' {
		return false
	}
	i := 1
	for i < len(torrent) && torrent[i] != 'e' {
		key, next, err := bstring(torrent, i)
		if err != nil {
			return false
		}
		end, err := bskip(torrent, next, 0)
		if err != nil {
			return false
		}
		if key == "info" {
			return dictInt(torrent[next:end], "private") == 1
		}
		i = end
	}
	return false
}

// dictInt reads an integer value from a bencoded dictionary (-1 if absent).
func dictInt(d []byte, want string) int64 {
	if len(d) == 0 || d[0] != 'd' {
		return -1
	}
	i := 1
	for i < len(d) && d[i] != 'e' {
		key, next, err := bstring(d, i)
		if err != nil {
			return -1
		}
		end, err := bskip(d, next, 0)
		if err != nil {
			return -1
		}
		if key == want && d[next] == 'i' {
			n, err := strconv.ParseInt(string(d[next+1:end-1]), 10, 64)
			if err != nil {
				return -1
			}
			return n
		}
		i = end
	}
	return -1
}

func bstring(b []byte, i int) (string, int, error) {
	j := i
	for j < len(b) && b[j] >= '0' && b[j] <= '9' {
		j++
	}
	if j == i || j >= len(b) || b[j] != ':' {
		return "", 0, errors.New("bad string")
	}
	n := 0
	for _, d := range b[i:j] {
		n = n*10 + int(d-'0')
		if n > len(b) {
			return "", 0, errors.New("string too long")
		}
	}
	start := j + 1
	if start+n > len(b) {
		return "", 0, errors.New("string overruns")
	}
	return string(b[start : start+n]), start + n, nil
}

// bskip returns the index just past the value starting at i.
func bskip(b []byte, i, depth int) (int, error) {
	if depth > 64 {
		return 0, errors.New("nested too deeply")
	}
	if i >= len(b) {
		return 0, errors.New("truncated")
	}
	switch c := b[i]; {
	case c == 'i':
		j := bytes.IndexByte(b[i:], 'e')
		if j < 0 {
			return 0, errors.New("bad integer")
		}
		return i + j + 1, nil
	case c == 'l' || c == 'd':
		i++
		for i < len(b) && b[i] != 'e' {
			var err error
			if c == 'd' {
				if _, i, err = bstring(b, i); err != nil {
					return 0, err
				}
			}
			if i, err = bskip(b, i, depth+1); err != nil {
				return 0, err
			}
		}
		if i >= len(b) {
			return 0, errors.New("truncated")
		}
		return i + 1, nil
	case c >= '0' && c <= '9':
		_, next, err := bstring(b, i)
		return next, err
	}
	return 0, errors.New("unexpected byte")
}

// Binding says what qBittorrent is bound to (Advanced · Network
// interface) and whether it still sees that interface with an address
// (v0.4.0, F15: the VPN guard asks only the client, nothing outside).
func (c *Client) Binding(ctx context.Context) (client.Binding, error) {
	b, err := c.do(ctx, http.MethodGet, "/api/v2/app/preferences", nil)
	if err != nil {
		return client.Binding{}, err
	}
	var p struct {
		Interface string `json:"current_network_interface"`
	}
	if err := json.Unmarshal(b, &p); err != nil {
		return client.Binding{}, fmt.Errorf("qBittorrent sent unexpected preferences: %w", err)
	}
	out := client.Binding{Interface: p.Interface, Addresses: []string{}}
	if p.Interface == "" {
		return out, nil
	}
	b, err = c.do(ctx, http.MethodGet, "/api/v2/app/networkInterfaceList", nil)
	if err != nil {
		return out, err
	}
	var ifaces []struct {
		Name  string `json:"name"`
		Value string `json:"value"`
	}
	if err := json.Unmarshal(b, &ifaces); err != nil {
		return out, fmt.Errorf("qBittorrent sent an unexpected interface list: %w", err)
	}
	for _, i := range ifaces {
		if i.Value == p.Interface || i.Name == p.Interface {
			out.Present = true
		}
	}
	if !out.Present {
		return out, nil
	}
	b, err = c.do(ctx, http.MethodGet, "/api/v2/app/networkInterfaceAddressList?iface="+url.QueryEscape(p.Interface), nil)
	if err != nil {
		return out, err
	}
	if err := json.Unmarshal(b, &out.Addresses); err != nil {
		return out, fmt.Errorf("qBittorrent sent an unexpected address list: %w", err)
	}
	return out, nil
}

// SetPaused stops or starts a torrent (v5 names first, v4 as fallback).
func (c *Client) SetPaused(ctx context.Context, id string, paused bool) error {
	verbs := []string{"start", "resume"}
	if paused {
		verbs = []string{"stop", "pause"}
	}
	form := url.Values{"hashes": {id}}
	var err error
	for _, v := range verbs {
		_, err = c.do(ctx, http.MethodPost, "/api/v2/torrents/"+v, func() (io.Reader, string) {
			return strings.NewReader(form.Encode()), "application/x-www-form-urlencoded"
		})
		var se *httpx.StatusError
		if err == nil || !errors.As(err, &se) || se.Code != http.StatusNotFound {
			return err
		}
	}
	return err
}

// SaveFolders reads qBittorrent's default save path, its incomplete folder
// when "Keep incomplete torrents in" is on, and any category with a folder
// of its own. The preferences are save_path, temp_path_enabled and
// temp_path (src/webui/api/appcontroller.cpp, preferencesAction); the
// categories are {"name": {"name", "savePath"}} (torrentscontroller.cpp,
// categoriesAction).
func (c *Client) SaveFolders(ctx context.Context) ([]client.Folder, error) {
	b, err := c.do(ctx, http.MethodGet, "/api/v2/app/preferences", nil)
	if err != nil {
		return nil, err
	}
	var prefs struct {
		SavePath        string `json:"save_path"`
		TempPathEnabled bool   `json:"temp_path_enabled"`
		TempPath        string `json:"temp_path"`
	}
	if err := json.Unmarshal(b, &prefs); err != nil {
		return nil, fmt.Errorf("qBittorrent sent unexpected preferences: %w", err)
	}
	var out []client.Folder
	if prefs.SavePath != "" {
		out = append(out, client.Folder{Path: prefs.SavePath, Role: "save"})
	}
	if prefs.TempPathEnabled && prefs.TempPath != "" {
		out = append(out, client.Folder{Path: prefs.TempPath, Role: "incomplete"})
	}
	b, err = c.do(ctx, http.MethodGet, "/api/v2/torrents/categories", nil)
	if err != nil {
		return out, nil //nolint:nilerr // the preferences are enough
	}
	var cats map[string]struct {
		Name     string `json:"name"`
		SavePath string `json:"savePath"`
	}
	if json.Unmarshal(b, &cats) != nil {
		return out, nil
	}
	names := make([]string, 0, len(cats))
	for n := range cats {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		p := strings.TrimSpace(cats[n].SavePath)
		// An empty or relative category folder sits under the save path,
		// which is listed already.
		if p == "" || (!strings.HasPrefix(p, "/") && !pathmatch.IsWindows(pathmatch.Norm(p))) {
			continue
		}
		if _, under := pathmatch.Within(p, prefs.SavePath); under && prefs.SavePath != "" {
			continue
		}
		out = append(out, client.Folder{Path: p, Role: "category", Category: n})
	}
	return out, nil
}
