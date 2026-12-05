package opensubtitles

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/httpx"
	"github.com/stayarrwhile/stayarrwhile/internal/subtitles"
	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
)

func fake(t *testing.T) *testfakes.OpenSubtitles {
	t.Helper()
	f := testfakes.NewOpenSubtitles("fake-os-key", map[string]string{"harbourh": "os-pass"}, []testfakes.OSSub{
		{FileID: 101, Language: "en", Release: "Undertow.S02E03.1080p.WEB-DL.DDP5.1.H.264-HARBOUR", ParentTMDbID: 91001, Season: 2, Episode: 3, Count: 900},
		{FileID: 102, Language: "en", Release: "Undertow.S02E03.720p.HDTV.x264-FGT", ParentTMDbID: 91001, Season: 2, Episode: 3, HI: true},
		{FileID: 103, Language: "cy", Release: "Undertow.S02E03.WEB", ParentTMDbID: 91001, Season: 2, Episode: 3, MovieHash: "00000000000abc01"},
		{FileID: 104, Language: "en", Release: "Undertow.S02E04.1080p.WEB-DL-HARBOUR", ParentTMDbID: 91001, Season: 2, Episode: 4},
		{FileID: 201, Language: "en", Release: "Northlight.2024.2160p.WEB-DL-TIDE", TMDbID: 812001, Forced: true},
	}, "127.0.0.1:0")
	t.Cleanup(f.Close)
	return f
}

func client(o *testfakes.OpenSubtitles, key, user, pw string) *Client {
	c := New(o.BaseURL(), key, user, pw, "1.2.3", httpx.NewClient(5*time.Second, false))
	c.Limiter = httpx.NewLimiter(1000, 1000) // tests don't wait on the shared limit
	return c
}

func TestSearchDownloadAndQuota(t *testing.T) {
	o := fake(t)
	ctx := context.Background()
	c := client(o, "fake-os-key", "harbourh", "os-pass")

	q, err := c.Check(ctx)
	if err != nil || q.Total != 20 || q.Remaining != 20 {
		t.Fatalf("check = %+v, %v", q, err)
	}
	cs, err := c.Search(ctx, subtitles.Query{Kind: "episode", Title: "Undertow", TMDbID: 91001, Season: 2, Episode: 3,
		Languages: []string{"en", "cy"}, Hash: "00000000000ABC01", HI: "include"})
	if err != nil {
		t.Fatal(err)
	}
	if len(cs) != 3 {
		t.Fatalf("candidates = %+v", cs)
	}
	byID := map[string]subtitles.Candidate{}
	for _, x := range cs {
		byID[x.ID] = x
	}
	if !byID["103"].HashMatch || byID["101"].HashMatch || !byID["102"].HI || byID["101"].Downloads != 900 || byID["103"].Lang != "cy" {
		t.Fatalf("candidates = %+v", byID)
	}
	// The query went out sorted and lower-case (the fake refuses anything else), with the app's User-Agent.
	var search testfakes.OSRequest
	for _, r := range o.Requests() {
		if r.Path == "/api/v1/subtitles" {
			search = r
		}
		if r.UserAgent != "StayArrwhile v1.2.3" || r.APIKey != "fake-os-key" {
			t.Fatalf("request headers = %+v", r)
		}
	}
	if search.RawQuery != "episode_number=3&foreign_parts_only=exclude&hearing_impaired=include&languages=cy,en&moviehash=00000000000abc01&parent_tmdb_id=91001&season_number=2&type=episode" {
		t.Fatalf("query = %s", search.RawQuery)
	}

	body, q, err := c.Download(ctx, byID["101"])
	if err != nil || !strings.Contains(string(body), "-->") || q.Remaining != 19 || q.Total != 20 || q.ResetAt.IsZero() {
		t.Fatalf("download = %q %+v %v", body, q, err)
	}

	// Used up: the 406 becomes a QuotaError with the reset time.
	o.SetUsed(20)
	_, q, err = c.Download(ctx, byID["101"])
	var qe *subtitles.QuotaError
	if !errors.As(err, &qe) || qe.ResetAt.IsZero() || q.Remaining != 0 {
		t.Fatalf("quota = %+v %v", q, err)
	}
	if !strings.Contains(err.Error(), "download quota used up until") {
		t.Fatalf("message = %v", err)
	}

	// Films search by TMDB id; forced subtitles only when asked.
	cs, err = c.Search(ctx, subtitles.Query{Kind: "film", Title: "Northlight", TMDbID: 812001, Languages: []string{"en"}, ForcedOnly: true})
	if err != nil || len(cs) != 1 || !cs[0].Forced {
		t.Fatalf("film forced = %+v %v", cs, err)
	}
}

func TestRefusedKeyAndPassword(t *testing.T) {
	o := fake(t)
	ctx := context.Background()
	_, err := client(o, "wrong-key", "harbourh", "os-pass").Search(ctx, subtitles.Query{Kind: "film", TMDbID: 812001, Languages: []string{"en"}})
	if !errors.Is(err, subtitles.ErrAuth) || !strings.Contains(err.Error(), "API key") {
		t.Fatalf("bad key = %v", err)
	}
	_, err = client(o, "fake-os-key", "harbourh", "nope").Check(ctx)
	if !errors.Is(err, subtitles.ErrAuth) || !strings.Contains(err.Error(), "username or password") {
		t.Fatalf("bad password = %v", err)
	}
	// Only a key: Check confirms it with a read-only call and says what's missing.
	_, err = client(o, "fake-os-key", "", "").Check(ctx)
	if !errors.Is(err, subtitles.ErrAuth) || !strings.Contains(err.Error(), "The API key works") {
		t.Fatalf("key only = %v", err)
	}
	_, err = client(o, "wrong-key", "", "").Check(ctx)
	if !errors.Is(err, subtitles.ErrAuth) || !strings.Contains(err.Error(), "refused the API key") {
		t.Fatalf("wrong key only = %v", err)
	}
	_, _, err = client(o, "fake-os-key", "", "").Download(ctx, subtitles.Candidate{ID: "101"})
	if !errors.Is(err, subtitles.ErrAuth) || !strings.Contains(err.Error(), "username and password") {
		t.Fatalf("no account = %v", err)
	}
}

// TestFakeMatchesShapes keeps the fake honest: it answers with at least the
// fields of the API documentation (testdata/subtitles/opensubtitles-shapes.json).
func TestFakeMatchesShapes(t *testing.T) {
	o := fake(t)
	b, err := os.ReadFile("../../../testdata/subtitles/opensubtitles-shapes.json")
	if err != nil {
		t.Fatal(err)
	}
	var shapes map[string]any
	if err := json.Unmarshal(b, &shapes); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	call := func(method, path, body, token string) (int, map[string]any) {
		req, _ := http.NewRequestWithContext(ctx, method, o.BaseURL()+path, strings.NewReader(body))
		req.Header.Set("Api-Key", "fake-os-key")
		req.Header.Set("User-Agent", "StayArrwhile vtest")
		req.Header.Set("Content-Type", "application/json")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var out map[string]any
		_ = json.NewDecoder(resp.Body).Decode(&out)
		return resp.StatusCode, out
	}
	has := func(what string, v any) {
		t.Helper()
		m, ok := v.(map[string]any)
		if !ok {
			t.Fatalf("%s: not an object", what)
		}
		for _, f := range shapes[what].([]any) {
			if _, ok := m[f.(string)]; !ok {
				t.Errorf("%s: no %q", what, f)
			}
		}
	}
	_, login := call("POST", "/login", `{"username":"harbourh","password":"os-pass"}`, "")
	has("login", login)
	has("login.user", login["user"])
	tok := login["token"].(string)
	_, info := call("GET", "/infos/user", "", tok)
	has("infos/user.data", info["data"])
	_, search := call("GET", "/subtitles?episode_number=3&languages=en&parent_tmdb_id=91001&season_number=2&type=episode", "", "")
	has("subtitles", search)
	item := search["data"].([]any)[0]
	has("subtitles.data[]", item)
	attrs := item.(map[string]any)["attributes"]
	has("subtitles.data[].attributes", attrs)
	has("subtitles.data[].attributes.files[]", attrs.(map[string]any)["files"].([]any)[0])
	has("subtitles.data[].attributes.feature_details", attrs.(map[string]any)["feature_details"])
	_, dl := call("POST", "/download", `{"file_id":101}`, tok)
	has("download", dl)
	o.SetUsed(20)
	st, full := call("POST", "/download", `{"file_id":101}`, tok)
	if st != http.StatusNotAcceptable {
		t.Fatalf("quota status = %d", st)
	}
	has("download.406", full)
}

// TestRefusalSaysWhichCallAndHost is field notes item 68: OpenSubtitles
// answered "Invalid domain" for one film, and the warning only said the
// key was refused. A refusal now names the call (sign-in, search,
// download) and the host that answered, and never the key.
func TestRefusalSaysWhichCallAndHost(t *testing.T) {
	o := fake(t)
	o.Refuse = func(r *http.Request) string {
		if strings.HasSuffix(r.URL.Path, "/download") {
			return "Invalid domain"
		}
		return ""
	}
	ctx := context.Background()
	c := client(o, "fake-os-key", "harbourh", "os-pass")
	if _, err := c.Search(ctx, subtitles.Query{Kind: "movie", Title: "Northlight", TMDbID: 812001, Languages: []string{"en"}}); err != nil {
		t.Fatalf("search = %v (only downloads are refused)", err)
	}
	_, _, err := c.Download(ctx, subtitles.Candidate{ID: "201"})
	host := strings.TrimPrefix(o.URL, "http://")
	if !errors.Is(err, subtitles.ErrAuth) || err.Error() != "OpenSubtitles refused the download (Invalid domain) on the download at "+host {
		t.Fatalf("err = %v", err)
	}
	if !subtitles.DownloadRefused(err) {
		t.Fatal("a refused download isn't marked as the download's: it would rest the account (item 129, R5-2)")
	}
	if strings.Contains(err.Error(), "fake-os-key") {
		t.Fatal("the key is in the error")
	}
}

// TestSignInBaseURLIsHonoured: the base_url sign-in hands back (a VIP
// account's own API host, given with or without a scheme or path) is used
// for the calls after it; sign-in itself stays on the configured address.
// The fake answers on 127.0.0.1 and, as the "VIP" host, on localhost.
func TestSignInBaseURLIsHonoured(t *testing.T) {
	for _, form := range []string{"%s", "http://%s", "%s/api/v1"} {
		t.Run(form, func(t *testing.T) {
			o := fake(t)
			vip := strings.Replace(strings.TrimPrefix(o.URL, "http://"), "127.0.0.1", "localhost", 1)
			o.LoginBaseURL = strings.ReplaceAll(form, "%s", vip)
			c := client(o, "fake-os-key", "harbourh", "os-pass")
			if _, err := c.Check(context.Background()); err != nil {
				t.Fatal(err)
			}
			got := []string{}
			for _, r := range o.Requests() {
				got = append(got, r.Path+" @ "+strings.SplitN(r.Host, ":", 2)[0])
			}
			if strings.Join(got, ", ") != "/api/v1/login @ 127.0.0.1, /api/v1/infos/user @ localhost" {
				t.Fatalf("requests = %v", got)
			}
		})
	}
}

// vipFake is the fake with a VIP account: sign-in hands back the host
// "localhost:port", which (like vip-api.opensubtitles.com) refuses every call
// without the sign-in token with "Invalid domain" (field notes item 90).
func vipFake(t *testing.T) (*testfakes.OpenSubtitles, string) {
	t.Helper()
	o := fake(t)
	vip := strings.Replace(strings.TrimPrefix(o.URL, "http://"), "127.0.0.1", "localhost", 1)
	o.LoginBaseURL = vip
	return o, vip
}

func calls(o *testfakes.OpenSubtitles) string {
	var got []string
	for _, r := range o.Requests() {
		auth := ""
		if r.Auth {
			auth = " +token"
		}
		got = append(got, strings.TrimPrefix(r.Path, "/api/v1")+" @ "+strings.SplitN(r.Host, ":", 2)[0]+auth)
	}
	return strings.Join(got, ", ")
}

var undertowQuery = subtitles.Query{Kind: "episode", Title: "Undertow", TMDbID: 91001, Season: 2, Episode: 3, Languages: []string{"en"}, HI: "include"}

// TestVIPSearchSendsTheToken is item 90: after a VIP sign-in every call
// goes to the VIP host, and the search went there without the token, so it
// was refused with "Invalid domain". With an account, a search now signs
// in and sends the token.
func TestVIPSearchSendsTheToken(t *testing.T) {
	o, _ := vipFake(t)
	c := client(o, "fake-os-key", "harbourh", "os-pass")
	ctx := context.Background()
	if _, err := c.Check(ctx); err != nil {
		t.Fatal(err)
	}
	cs, err := c.Search(ctx, undertowQuery)
	if err != nil || len(cs) != 2 {
		t.Fatalf("search after the test = %d candidates, %v", len(cs), err)
	}
	// A fresh client (a restart): the search signs in first.
	o2, _ := vipFake(t)
	c2 := client(o2, "fake-os-key", "harbourh", "os-pass")
	if _, err := c2.Search(ctx, undertowQuery); err != nil {
		t.Fatal(err)
	}
	if got := calls(o2); got != "/login @ 127.0.0.1, /subtitles @ localhost +token" {
		t.Fatalf("calls = %s", got)
	}
}

// TestKeyOnlySearchesTheConfiguredHost: with only an API key there is no
// sign-in and no token; the search goes to the configured address.
func TestKeyOnlySearchesTheConfiguredHost(t *testing.T) {
	o, _ := vipFake(t)
	c := client(o, "fake-os-key", "", "")
	if _, err := c.Search(context.Background(), undertowQuery); err != nil {
		t.Fatal(err)
	}
	if got := calls(o); got != "/subtitles @ 127.0.0.1" {
		t.Fatalf("calls = %s", got)
	}
}

// TestVIPRefusalSignsInAgainThenFallsBack: a refusal at the VIP host signs
// in again once and retries; refused again, the call goes to the
// configured host, and later calls stay there until the next sign-in.
func TestVIPRefusalSignsInAgainThenFallsBack(t *testing.T) {
	ctx := context.Background()
	t.Run("once", func(t *testing.T) {
		o, vip := vipFake(t)
		refused := 0
		o.Refuse = func(r *http.Request) string {
			if r.Host == vip && strings.HasSuffix(r.URL.Path, "/subtitles") && refused == 0 {
				refused++
				return "Invalid domain"
			}
			return ""
		}
		c := client(o, "fake-os-key", "harbourh", "os-pass")
		if _, err := c.Search(ctx, undertowQuery); err != nil {
			t.Fatal(err)
		}
		if got := calls(o); got != "/login @ 127.0.0.1, /subtitles @ localhost +token, /login @ 127.0.0.1, /subtitles @ localhost +token" {
			t.Fatalf("calls = %s", got)
		}
	})
	t.Run("always", func(t *testing.T) {
		o, vip := vipFake(t)
		o.Refuse = func(r *http.Request) string {
			if r.Host == vip {
				return "Invalid domain"
			}
			return ""
		}
		c := client(o, "fake-os-key", "harbourh", "os-pass")
		var logs strings.Builder
		c.Log = slog.New(slog.NewTextHandler(&logs, nil))
		if _, err := c.Search(ctx, undertowQuery); err != nil {
			t.Fatal(err)
		}
		if _, _, err := c.Download(ctx, subtitles.Candidate{ID: "101"}); err != nil {
			t.Fatal(err)
		}
		want := "/login @ 127.0.0.1, /subtitles @ localhost +token, /login @ 127.0.0.1, /subtitles @ localhost +token, " +
			"/subtitles @ 127.0.0.1 +token, /download @ 127.0.0.1 +token"
		if got := calls(o); !strings.HasPrefix(got, want) {
			t.Fatalf("calls = %s\nwant  %s, then the file", got, want)
		}
		if !strings.Contains(logs.String(), "using the configured address") || strings.Contains(logs.String(), "fake-os-key") {
			t.Fatalf("log = %s", logs.String())
		}
	})
}
