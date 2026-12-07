package cardigann

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/stayarrwhile/stayarrwhile/internal/indexers/newznab"
)

// A sign-in page names where its form sends the sign-in details (the
// form's action). One that names a host other than the indexer's own is
// refused, in plain words, and the details go nowhere; the site's own
// address, however it is written, still works, and an empty action is the
// sign-in page itself, as a browser reads it.
func TestTheSignInFormSendsThePasswordOnlyToTheIndexer(t *testing.T) {
	d := loadDef(t, "quay")
	var elsewhere atomic.Int32
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { elsewhere.Add(1) }))
	defer other.Close()
	// "localhost" is another host than the site's 127.0.0.1, as far as a
	// form's action goes.
	away := strings.Replace(other.URL, "127.0.0.1", "localhost", 1) + "/account/session"
	login := fixture(t, "quay", "login.html")
	for _, c := range []struct {
		name    string
		action  func(site string) string
		refused bool
		postsTo string
	}{
		{"another host", func(string) string { return away }, true, ""},
		{"another host, scheme-relative", func(string) string { return strings.TrimPrefix(away, "http:") }, true, ""},
		{"the site's own, written in full", func(site string) string { return site + "/account/session" }, false, "/account/session"},
		{"empty: the sign-in page itself", func(string) string { return "" }, false, "/account/login"},
		{"blank: the sign-in page itself", func(string) string { return " " }, false, "/account/login"},
	} {
		t.Run(c.name, func(t *testing.T) {
			var s *site
			var posted atomic.Value
			signIn := func(w http.ResponseWriter, r *http.Request) {
				posted.Store(r.URL.Path)
				http.SetCookie(w, &http.Cookie{Name: "q", Value: "ok", Path: "/"})
				http.Redirect(w, r, "/account", http.StatusSeeOther)
			}
			s = newSite(t, func(w http.ResponseWriter, r *http.Request) {
				switch {
				case r.URL.Path == "/account/login" && r.Method == http.MethodPost, r.URL.Path == "/account/session":
					signIn(w, r)
				case r.URL.Path == "/account/login":
					htmlOut(w, bytes.Replace(login, []byte(`action="/account/session"`), []byte(`action="`+c.action(s.URL)+`"`), 1))
				case r.URL.Path == "/account":
					htmlOut(w, fixture(t, "quay", "account.html"))
				default:
					htmlOut(w, fixture(t, "quay", "search.html"))
				}
			})
			before := elsewhere.Load()
			e := engineFor(t, d, s, map[string]string{"username": "harbourmaster", "password": "pw"})
			_, err := e.Search(context.Background(), newznab.Query{Type: "search", Q: "Undertow"})
			var le *LoginError
			switch {
			case c.refused && (!errors.As(err, &le) || !strings.Contains(le.Msg, "isn't the indexer's own address") ||
				!strings.Contains(le.Msg, "your sign-in details") || !strings.Contains(le.Msg, "set its new address as the indexer's address")):
				t.Errorf("signing in: %v, want it refused in plain words", err)
			case !c.refused && err != nil:
				t.Errorf("signing in: %v", err)
			case !c.refused && posted.Load() != c.postsTo:
				t.Errorf("the form went to %v, want %s", posted.Load(), c.postsTo)
			}
			if n := elsewhere.Load() - before; n != 0 {
				t.Errorf("%d requests reached the other host", n)
			}
		})
	}
}

// Every kind of host the indexer counts as its own, and look-alikes that
// it doesn't. Case, scheme and port don't count, and a leading "www." on
// either side is the same host; nothing wider.
func TestTheIndexersOwnHosts(t *testing.T) {
	d := &Definition{Name: "Site", Links: []string{"https://site.tld/", "https://www.second.tld/"}, LegacyLinks: []string{"https://old.tld/"},
		Login: &Login{Method: "form", Path: "https://forum.site.tld/login.php", SubmitPath: "https://auth.site.tld/takelogin.php"}}
	e := New(d, "Site", "https://Mirror.Example:8443/sub/", nil, &http.Client{})
	for _, c := range []struct {
		url string
		own bool
	}{
		// The address in use, port or not.
		{"https://mirror.example/x", true},
		{"https://mirror.example:8443/x", true},
		// The definition's sites, and its older ones.
		{"https://site.tld/takelogin.php", true},
		{"https://old.tld/x", true},
		// Where the definition signs in, and sends its sign-in form.
		{"https://forum.site.tld/x", true},
		{"https://auth.site.tld/x", true},
		// Case, scheme and port ignored.
		{"http://SITE.TLD:81/x", true},
		{"HTTPS://Old.Tld/x", true},
		// A leading "www." either way.
		{"https://www.site.tld/x", true},
		{"https://second.tld/x", true},
		{"https://www.second.tld/x", true},
		{"https://WWW.mirror.example/x", true},
		// Nothing wider: other subdomains and look-alikes.
		{"https://www.www.site.tld/x", false},
		{"https://other.site.tld/x", false},
		{"https://wwwsite.tld/x", false},
		{"https://evil-site.tld/x", false},
		{"https://evilsite.tld/x", false},
		{"https://site.tld.evil.test/x", false},
		{"https://site.tld./x", false},
		// The site's name in the user, fragment or query, not the host.
		{"https://site.tld@evil.test/x", false},
		{"https://site.tld:pw@evil.test/x", false},
		{"https://evil.test#@site.tld/x", false},
		{"https://evil.test?@site.tld/x", false},
		{`https://evil.test\@site.tld/x`, false},
		// No host at all.
		{"", false},
		{"/account/session", false},
		{"javascript:void(0)", false},
	} {
		if got := e.ownHost(c.url); got != c.own {
			t.Errorf("ownHost(%q) = %v, want %v", c.url, got, c.own)
		}
	}
}
