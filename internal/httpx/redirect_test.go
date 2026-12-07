package httpx

import (
	"context"
	"errors"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// secretHeaders are the kinds a client here sends: an *arr app's or an
// indexer definition's key, a Plex token, OpenSubtitles' key, a webhook's
// own header, a cookie and a bearer token.
var secretHeaders = map[string]string{"X-Api-Key": "k1", "X-Plex-Token": "k2", "Api-Key": "k3", "X-Hook-Secret": "k4",
	"Cookie": "sid=k5", "Authorization": "Bearer k6"}

// The class (rule 8): a redirect to another host carries none of the
// secrets the first request did, nor its address with the query
// (Referer), and a body isn't sent on to it; within one host nothing
// changes. Here the other host is "localhost" beside the first request's
// 127.0.0.1.
func TestARedirectToAnotherHostCarriesNoSecrets(t *testing.T) {
	t.Parallel()
	var mu sync.Mutex
	var got []http.Header
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		got = append(got, r.Header.Clone())
		mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	}))
	defer other.Close()
	elsewhere := strings.Replace(other.URL, "127.0.0.1", "localhost", 1)
	first := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/same":
			http.Redirect(w, r, "/end?apikey=k7", http.StatusFound)
		case "/end":
			mu.Lock()
			got = append(got, r.Header.Clone())
			mu.Unlock()
			w.WriteHeader(http.StatusNoContent)
		case "/307":
			http.Redirect(w, r, elsewhere+"/hook", http.StatusTemporaryRedirect)
		default:
			http.Redirect(w, r, elsewhere+"/file", http.StatusFound)
		}
	}))
	defer first.Close()
	c := NewClient(5*time.Second, false)
	send := func(method, path string) error {
		t.Helper()
		var body *strings.Reader
		if method == http.MethodPost {
			body = strings.NewReader(`{"text":"Undertow S02E04 arrived"}`)
		}
		req, err := http.NewRequestWithContext(context.Background(), method, first.URL+path+"?apikey=k7", nil)
		if body != nil {
			req, err = http.NewRequestWithContext(context.Background(), method, first.URL+path+"?apikey=k7", body)
		}
		if err != nil {
			t.Fatal(err)
		}
		for k, v := range secretHeaders {
			req.Header.Set(k, v)
		}
		resp, err := c.Do(req)
		if err == nil {
			_ = resp.Body.Close()
		}
		return err
	}
	check := func(what string, wantSecrets bool) {
		t.Helper()
		mu.Lock()
		defer mu.Unlock()
		if len(got) != 1 {
			t.Fatalf("%s: %d requests arrived", what, len(got))
		}
		for k := range secretHeaders {
			if (got[0].Get(k) != "") != wantSecrets {
				t.Errorf("%s: %s = %q", what, k, got[0].Get(k))
			}
		}
		if ref := got[0].Get("Referer"); !wantSecrets && ref != "" {
			t.Errorf("%s: Referer %q", what, ref)
		}
		if got[0].Get("User-Agent") == "" {
			t.Errorf("%s: no User-Agent", what)
		}
		got = nil
	}

	if err := send(http.MethodGet, "/away"); err != nil {
		t.Fatal(err)
	}
	check("a GET sent on to another host", false)
	if err := send(http.MethodPost, "/away"); err != nil { // a 302 after a POST is a GET, without the body
		t.Fatal(err)
	}
	check("a POST sent on to another host as a GET", false)
	if err := send(http.MethodGet, "/same"); err != nil {
		t.Fatal(err)
	}
	check("a redirect within the host", true)
	if err := send(http.MethodPost, "/307"); !errors.Is(err, ErrBodyElsewhere) {
		t.Errorf("a POST sent on with its body: %v", err)
	}
	mu.Lock()
	if len(got) != 0 {
		t.Errorf("the body reached the other host: %v", got)
	}
	mu.Unlock()
}

// Every HTTP client the app builds keeps the rule: built by NewClient, or
// with KeepSecretsHome around any redirect rule of its own. A client
// literal or a CheckRedirect anywhere else in the code fails here.
func TestEveryClientKeepsSecretsHome(t *testing.T) {
	t.Parallel()
	var wrong []string
	err := filepath.WalkDir("..", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if d.Name() == "testfakes" || d.Name() == "gen" {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
			return nil
		}
		b, err := os.ReadFile(p) //nolint:gosec // the repository's own files
		if err != nil {
			return err
		}
		for i, line := range strings.Split(string(b), "\n") {
			if (strings.Contains(line, "http.Client{") || strings.Contains(line, "CheckRedirect")) && !strings.Contains(line, "KeepSecretsHome") &&
				!strings.HasPrefix(strings.TrimSpace(line), "//") {
				wrong = append(wrong, filepath.ToSlash(p)+":"+itoa(i+1)+": "+strings.TrimSpace(line))
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(wrong) > 0 {
		t.Errorf("clients without the redirect rule (use NewClient, or wrap the rule in KeepSecretsHome):\n  %s", strings.Join(wrong, "\n  "))
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for ; n > 0; n /= 10 {
		b = append([]byte{byte('0' + n%10)}, b...)
	}
	return string(b)
}
