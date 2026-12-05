package testfakes

import (
	"bytes"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// Strict fakes (F35 stage 2, item 7; audit C1): the qBittorrent, SABnzbd
// and MusicBrainz fakes are checked against what the real services answer,
// kept as field names and JSON types in testdata/fakes (read from their
// source and documentation, no values). A fake may leave fields out, but
// every field it sends must be one the real service sends, with the same
// type; every state or status must be a real one; and every field
// StayArrwhile reads must be there. A fake kinder than the real thing (a
// number where the service sends a string, a folder where it names the
// file, a 409 a version doesn't send) hides the bugs it should show.

type strictFile map[string]json.RawMessage

func loadStrict(t *testing.T, name string) strictFile {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "testdata", "fakes", name))
	if err != nil {
		t.Fatal(err)
	}
	f := strictFile{}
	if err := json.Unmarshal(b, &f); err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	return f
}

// shape is a key's field → type map.
func (f strictFile) shape(t *testing.T, key string) map[string]string {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(f[key], &m); err != nil || m == nil {
		t.Fatalf("testdata/fakes: no shape %q", key)
	}
	out := map[string]string{}
	for k, v := range m {
		if s, ok := v.(string); ok && !strings.HasPrefix(k, "_") {
			out[k] = s
		}
	}
	return out
}

// list is a key's list (reads, states).
func (f strictFile) list(t *testing.T, key string) []string {
	t.Helper()
	var l []string
	if err := json.Unmarshal(f[key], &l); err != nil || len(l) == 0 {
		t.Fatalf("testdata/fakes: no list %q", key)
	}
	return l
}

// value is one of a key's literal values (a status code, a body).
func (f strictFile) value(t *testing.T, key, field string) any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(f[key], &m); err != nil {
		t.Fatalf("testdata/fakes: no %q", key)
	}
	v, ok := m[field]
	if !ok {
		t.Fatalf("testdata/fakes: no %q in %q", field, key)
	}
	return v
}

func jsonType(v any) string {
	switch v.(type) {
	case nil:
		return "null"
	case string:
		return "string"
	case float64:
		return "number"
	case bool:
		return "bool"
	case []any:
		return "array"
	case map[string]any:
		return "object"
	}
	return "?"
}

// strictObject checks one object the fake sent against shape: no field the
// real one doesn't send, no type it doesn't send, and every field read.
func strictObject(t *testing.T, what string, v any, shape map[string]string, reads []string) map[string]any {
	t.Helper()
	m, ok := v.(map[string]any)
	if !ok {
		t.Errorf("%s: %s, want an object", what, jsonType(v))
		return nil
	}
	for k, val := range m {
		want, ok := shape[k]
		switch {
		case !ok:
			t.Errorf("%s: sends %q, which the real service doesn't", what, k)
		case !slices.Contains(strings.Split(want, "|"), jsonType(val)):
			t.Errorf("%s: %q is %s (%v), the real service sends %s", what, k, jsonType(val), val, want)
		}
	}
	for _, k := range reads {
		if _, ok := m[k]; !ok {
			t.Errorf("%s: no %q, which StayArrwhile reads", what, k)
		}
	}
	return m
}

func items(t *testing.T, what string, v any) []any {
	t.Helper()
	a, ok := v.([]any)
	if !ok {
		t.Fatalf("%s: %s, want an array", what, jsonType(v))
	}
	return a
}

func strictGet(t *testing.T, hc *http.Client, req *http.Request) (int, []byte) {
	t.Helper()
	resp, err := hc.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, b
}

func decodeAny(t *testing.T, what string, b []byte) any {
	t.Helper()
	var v any
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatalf("%s: %q: %v", what, b, err)
	}
	return v
}

func TestQBitIsNoKinderThanQBittorrent(t *testing.T) {
	f := loadStrict(t, "qbittorrent-5.0.json")
	dir := t.TempDir()
	q := NewQBit("admin", "pass", filepath.Join(dir, "done"))
	t.Cleanup(q.Close)
	q.Configure(func(q *QBit) {
		q.Step = 0.34
		q.DownloadDir = filepath.Join(dir, "incomplete")
		q.MovePolls = 2
		q.Interfaces = map[string][]string{"wg0": {"10.13.0.2"}}
		q.Interface = "wg0"
	})
	hc := &http.Client{Timeout: 10 * time.Second}
	req := func(method, path string, body io.Reader, ctype string, cookie *http.Cookie) *http.Request {
		r, _ := http.NewRequest(method, q.URL+path, body)
		if ctype != "" {
			r.Header.Set("Content-Type", ctype)
		}
		if cookie != nil {
			r.AddCookie(cookie)
		}
		return r
	}
	form := func(v url.Values) (io.Reader, string) {
		return strings.NewReader(v.Encode()), "application/x-www-form-urlencoded"
	}

	// Signing in, and a request without a session.
	if st, _ := strictGet(t, hc, req("GET", "/api/v2/torrents/info", nil, "", nil)); float64(st) != f.value(t, "without a session", "status") {
		t.Errorf("without a session: %d, qBittorrent answers %v", st, f.value(t, "without a session", "status"))
	}
	b, ct := form(url.Values{"username": {"admin"}, "password": {"wrong"}})
	if st, body := strictGet(t, hc, req("POST", "/api/v2/auth/login", b, ct, nil)); float64(st) != f.value(t, "POST /api/v2/auth/login", "status") || string(body) != f.value(t, "POST /api/v2/auth/login", "fail") {
		t.Errorf("a wrong password: %d %q", st, body)
	}
	b, ct = form(url.Values{"username": {"admin"}, "password": {"pass"}})
	resp, err := hc.Do(req("POST", "/api/v2/auth/login", b, ct, nil))
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if float64(resp.StatusCode) != f.value(t, "POST /api/v2/auth/login", "status") || string(body) != f.value(t, "POST /api/v2/auth/login", "ok") ||
		len(resp.Cookies()) == 0 || resp.Cookies()[0].Name != f.value(t, "POST /api/v2/auth/login", "cookie") {
		t.Fatalf("signing in: %d %q %v", resp.StatusCode, body, resp.Cookies())
	}
	sid := resp.Cookies()[0]

	_, body = strictGet(t, hc, req("GET", "/api/v2/app/preferences", nil, "", sid))
	strictObject(t, "preferences", decodeAny(t, "preferences", body), f.shape(t, "GET /api/v2/app/preferences"), nil)
	_, body = strictGet(t, hc, req("GET", "/api/v2/app/networkInterfaceList", nil, "", sid))
	for _, it := range items(t, "interfaces", decodeAny(t, "interfaces", body)) {
		strictObject(t, "an interface", it, f.shape(t, "GET /api/v2/app/networkInterfaceList[]"), []string{"name", "value"})
	}

	// Categories: a new one, then the same again.
	for i, want := range []any{f.value(t, "POST /api/v2/torrents/createCategory", "status"), f.value(t, "POST /api/v2/torrents/createCategory", "exists")} {
		b, ct := form(url.Values{"category": {"stayarr-films"}, "savePath": {""}})
		if st, _ := strictGet(t, hc, req("POST", "/api/v2/torrents/createCategory", b, ct, sid)); float64(st) != want {
			t.Errorf("createCategory, time %d: %d, qBittorrent 5.0 answers %v", i+1, st, want)
		}
	}
	_, body = strictGet(t, hc, req("GET", "/api/v2/torrents/categories", nil, "", sid))
	cats, _ := decodeAny(t, "categories", body).(map[string]any)
	if len(cats) == 0 {
		t.Fatalf("categories: %s", body)
	}
	for name, c := range cats {
		strictObject(t, "category "+name, c, f.shape(t, "GET /api/v2/torrents/categories{}"), []string{"name", "savePath"})
	}

	// Adding: a one-file torrent in a folder, a single file, several files;
	// then the first again, which qBittorrent before 5.2 answers 200 Fails.
	add := func(data []byte) (int, string) {
		var buf bytes.Buffer
		mw := multipart.NewWriter(&buf)
		fw, _ := mw.CreateFormFile("torrents", "x.torrent")
		_, _ = fw.Write(data)
		_ = mw.WriteField("category", "stayarr-films")
		_ = mw.WriteField("stopped", "false")
		_ = mw.Close()
		st, body := strictGet(t, hc, req("POST", "/api/v2/torrents/add", &buf, mw.FormDataContentType(), sid))
		return st, string(body)
	}
	one, _ := MakeTorrent("Glass.Harbour.2025.1080p", []TorrentFile{{Path: "Glass.Harbour.2025.1080p.mkv", Size: 1 << 10}})
	single, _ := MakeTorrent("Northlight.2024.1080p.mkv", []TorrentFile{{Size: 1 << 10}})
	many, _ := MakeTorrent("Undertow.S01.1080p", []TorrentFile{{Path: "Undertow.S01E01.mkv", Size: 1 << 10}, {Path: "Undertow.S01E02.mkv", Size: 1 << 10}})
	for _, data := range [][]byte{one, single, many} {
		if st, body := add(data); float64(st) != f.value(t, "POST /api/v2/torrents/add", "status") || body != f.value(t, "POST /api/v2/torrents/add", "ok") {
			t.Fatalf("add: %d %q", st, body)
		}
	}
	if st, body := add(one); float64(st) != f.value(t, "POST /api/v2/torrents/add", "status") || body != f.value(t, "POST /api/v2/torrents/add", "fail") {
		t.Errorf("adding a torrent it has, as qBittorrent 5.1: %d %q, want 200 Fails. (409 is 5.2's)", st, body)
	}

	// Every poll, every torrent: real fields, real types, real states.
	shape, reads, states := f.shape(t, "GET /api/v2/torrents/info[]"), f.list(t, "GET /api/v2/torrents/info[] reads"), f.list(t, "states")
	seen := map[string]bool{}
	for poll := range 8 {
		if poll == 1 {
			b, ct := form(url.Values{"hashes": {"all"}})
			strictGet(t, hc, req("POST", "/api/v2/torrents/stop", b, ct, sid))
		}
		if poll == 2 {
			b, ct := form(url.Values{"hashes": {"all"}})
			strictGet(t, hc, req("POST", "/api/v2/torrents/start", b, ct, sid))
		}
		_, body := strictGet(t, hc, req("GET", "/api/v2/torrents/info", nil, "", sid))
		for _, it := range items(t, "torrents", decodeAny(t, "torrents", body)) {
			m := strictObject(t, "a torrent", it, shape, reads)
			if st, _ := m["state"].(string); !slices.Contains(states, st) {
				t.Errorf("a torrent's state %q isn't one qBittorrent 5.0 reports", st)
			} else {
				seen[st] = true
			}
		}
	}
	if !seen["stoppedDL"] || !seen["uploading"] || !seen["moving"] {
		t.Errorf("the polls saw %v; want stopped, moving and finished torrents among them", seen)
	}
}

func TestSABIsNoKinderThanSABnzbd(t *testing.T) {
	f := loadStrict(t, "sabnzbd.json")
	s := NewSAB("sab-key", t.TempDir())
	t.Cleanup(s.Close)
	s.mu.Lock()
	s.Step = 0.5
	s.Cats = []string{"*", "stayarr-films"}
	s.mu.Unlock()
	hc := &http.Client{Timeout: 10 * time.Second}
	api := func(key string, v url.Values) any {
		t.Helper()
		v.Set("apikey", key)
		v.Set("output", "json")
		r, _ := http.NewRequest("GET", s.URL+"/api?"+v.Encode(), nil)
		_, body := strictGet(t, hc, r)
		return decodeAny(t, v.Get("mode"), body)
	}
	m := strictObject(t, "a wrong key", api("wrong", url.Values{"mode": {"queue"}}), f.shape(t, "wrong key"), []string{"status", "error"})
	if m["error"] != f.value(t, "wrong key", "_error") {
		t.Errorf("a wrong key: %v", m)
	}
	strictObject(t, "version", api("sab-key", url.Values{"mode": {"version"}}), f.shape(t, "mode=version"), []string{"version"})
	strictObject(t, "categories", api("sab-key", url.Values{"mode": {"get_cats"}}), f.shape(t, "mode=get_cats"), []string{"categories"})
	strictObject(t, "an unknown mode", api("sab-key", url.Values{"mode": {"no_such_mode"}}), f.shape(t, "unknown mode"), []string{"status", "error"})

	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, _ := mw.CreateFormFile("name", "Glass.Harbour.2025.1080p.nzb")
	_, _ = fw.Write([]byte("<nzb/>"))
	_ = mw.Close()
	v := url.Values{"mode": {"addfile"}, "apikey": {"sab-key"}, "output": {"json"}, "nzbname": {"Glass.Harbour.2025.1080p"}, "cat": {"stayarr-films"}}
	r, _ := http.NewRequest("POST", s.URL+"/api?"+v.Encode(), &buf)
	r.Header.Set("Content-Type", mw.FormDataContentType())
	_, body := strictGet(t, hc, r)
	strictObject(t, "addfile", decodeAny(t, "addfile", body), f.shape(t, "mode=addfile"), []string{"status", "nzo_ids"})

	queueStatuses, historyStatuses := f.list(t, "queue statuses"), f.list(t, "history statuses")
	var done bool
	for poll := 0; poll < 6 && !done; poll++ {
		top := strictObject(t, "queue answer", api("sab-key", url.Values{"mode": {"queue"}}), f.shape(t, "mode=queue"), []string{"queue"})
		qu := strictObject(t, "queue", top["queue"], f.shape(t, "mode=queue queue"), f.list(t, "mode=queue queue reads"))
		for _, it := range items(t, "queue slots", qu["slots"]) {
			sl := strictObject(t, "a queue slot", it, f.shape(t, "mode=queue slots[]"), f.list(t, "mode=queue slots[] reads"))
			if st, _ := sl["status"].(string); !slices.Contains(queueStatuses, st) {
				t.Errorf("a queue slot's status %q isn't one SABnzbd reports", st)
			}
		}
		top = strictObject(t, "history answer", api("sab-key", url.Values{"mode": {"history"}}), f.shape(t, "mode=history"), []string{"history"})
		hi := strictObject(t, "history", top["history"], f.shape(t, "mode=history history"), []string{"slots"})
		for _, it := range items(t, "history slots", hi["slots"]) {
			sl := strictObject(t, "a history slot", it, f.shape(t, "mode=history slots[]"), f.list(t, "mode=history slots[] reads"))
			if st, _ := sl["status"].(string); !slices.Contains(historyStatuses, st) {
				t.Errorf("a history slot's status %q isn't one SABnzbd reports", st)
			}
			done = true
		}
	}
	if !done {
		t.Fatal("the download never reached the history")
	}
	for _, v := range []url.Values{{"mode": {"queue"}, "name": {"pause"}, "value": {"SABnzbd_nzo_0001"}},
		{"mode": {"queue"}, "name": {"delete"}, "value": {"SABnzbd_nzo_0001"}}, {"mode": {"history"}, "name": {"delete"}, "value": {"SABnzbd_nzo_0001"}}} {
		strictObject(t, v.Get("mode")+" "+v.Get("name"), api("sab-key", v), f.shape(t, "name=delete|pause|resume"), []string{"status"})
	}
}

func TestMusicBrainzFakeIsNoKinderThanMusicBrainz(t *testing.T) {
	f := loadStrict(t, "musicbrainz.json")
	m := NewMusicBrainz()
	t.Cleanup(m.Close)
	setGap := func(d time.Duration) {
		m.mu.Lock()
		m.MinGap = d
		m.mu.Unlock()
	}
	setGap(0)
	hc := &http.Client{Timeout: 10 * time.Second}
	get := func(path string) any {
		t.Helper()
		r, _ := http.NewRequest("GET", m.URL+"/ws/2"+path, nil)
		r.Header.Set("User-Agent", "StayArrwhile/test ( https://github.com/StayArrwhile/StayArrwhile )")
		st, body := strictGet(t, hc, r)
		if st != http.StatusOK {
			t.Fatalf("%s: %d %s", path, st, body)
		}
		return decodeAny(t, path, body)
	}
	artist := func(what string, v any) {
		t.Helper()
		a := strictObject(t, what, v, f.shape(t, "artist"), f.list(t, "artist reads"))
		if ls, ok := a["life-span"]; ok {
			strictObject(t, what+" life-span", ls, f.shape(t, "life-span"), nil)
		}
		for _, al := range items(t, "aliases", orEmpty(a["aliases"])) {
			strictObject(t, what+" alias", al, f.shape(t, "alias"), nil)
		}
		for _, g := range items(t, "genres", orEmpty(a["genres"])) {
			strictObject(t, what+" genre", g, f.shape(t, "genre"), nil)
		}
		for _, tg := range items(t, "tags", orEmpty(a["tags"])) {
			strictObject(t, what+" tag", tg, f.shape(t, "tag"), nil)
		}
	}
	group := func(what string, v any) {
		t.Helper()
		strictObject(t, what, v, f.shape(t, "release-group"), f.list(t, "release-group reads"))
	}
	mbid := ArtistMBID(2)
	artist("an artist", get("/artist/"+mbid+"?inc=aliases+genres&fmt=json"))
	found := strictObject(t, "an artist search", get("/artist?query=Brightwater&fmt=json"), f.shape(t, "search"), []string{"artists"})
	for _, a := range items(t, "artists", found["artists"]) {
		artist("a found artist", a)
	}
	browse := strictObject(t, "a release-group browse", get("/release-group?artist="+mbid+"&fmt=json"), f.shape(t, "release-group browse"), []string{"release-groups"})
	var groupID string
	for _, g := range items(t, "release-groups", browse["release-groups"]) {
		group("a release group", g)
		groupID, _ = g.(map[string]any)["id"].(string)
	}
	found = strictObject(t, "a release-group search", get("/release-group?query=Brightwater&fmt=json"), f.shape(t, "search"), []string{"release-groups"})
	for _, g := range items(t, "release-groups", found["release-groups"]) {
		group("a found release group", g)
	}
	va := strictObject(t, "a Various Artists browse", get("/release-group?artist="+VariousArtistsMBID+"&offset=0&fmt=json"), f.shape(t, "release-group browse"), nil)
	for _, g := range items(t, "release-groups", va["release-groups"]) {
		group("a Various Artists group", g)
	}
	rels := strictObject(t, "a release browse", get("/release?release-group="+groupID+"&inc=recordings+media+labels&fmt=json"), f.shape(t, "release browse"), []string{"releases"})
	if len(items(t, "releases", rels["releases"])) == 0 {
		t.Fatal("the release browse found nothing")
	}
	for _, it := range items(t, "releases", rels["releases"]) {
		rel := strictObject(t, "a release", it, f.shape(t, "release"), f.list(t, "release reads"))
		if g, ok := rel["release-group"]; ok {
			group("a release's group", g)
		}
		for _, li := range items(t, "label-info", orEmpty(rel["label-info"])) {
			l := strictObject(t, "label-info", li, f.shape(t, "label-info"), nil)
			if lb, ok := l["label"]; ok && lb != nil {
				strictObject(t, "a label", lb, f.shape(t, "label"), nil)
			}
		}
		for _, md := range items(t, "media", rel["media"]) {
			medium := strictObject(t, "a medium", md, f.shape(t, "medium"), []string{"position", "track-count", "tracks"})
			for _, tr := range items(t, "tracks", medium["tracks"]) {
				track := strictObject(t, "a track", tr, f.shape(t, "track"), []string{"id", "number", "position", "title", "length", "recording"})
				strictObject(t, "a recording", track["recording"], f.shape(t, "recording"), []string{"id", "title"})
			}
		}
	}

	// Over the rate, every answer is 503.
	setGap(time.Second)
	codes := []int{}
	for range 2 {
		r, _ := http.NewRequest("GET", m.URL+"/ws/2/artist/"+mbid+"?fmt=json", nil)
		r.Header.Set("User-Agent", "StayArrwhile/test ( https://github.com/StayArrwhile/StayArrwhile )")
		st, _ := strictGet(t, hc, r)
		codes = append(codes, st)
	}
	if codes[1] != http.StatusServiceUnavailable {
		t.Errorf("two requests at once: %v, want the second refused with 503", codes)
	}
}

func orEmpty(v any) any {
	if v == nil {
		return []any{}
	}
	return v
}
