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

// A sign-in page names where its form sends the username and password
// (the form's action). One that names a host other than the indexer's own
// is refused, in plain words, and the password goes nowhere; the site's
// own address, however it is written, still works.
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
		name, action string
		refused      bool
	}{
		{"another host", away, true},
		{"another host, scheme-relative", strings.TrimPrefix(away, "http:"), true},
		{"the site's own, written in full", "", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			var s *site
			s = newSite(t, func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/account/login":
					action := c.action
					if action == "" {
						action = s.URL + "/account/session"
					}
					htmlOut(w, bytes.Replace(login, []byte(`action="/account/session"`), []byte(`action="`+action+`"`), 1))
				case "/account/session":
					http.SetCookie(w, &http.Cookie{Name: "q", Value: "ok", Path: "/"})
					http.Redirect(w, r, "/account", http.StatusSeeOther)
				case "/account":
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
			case c.refused && (!errors.As(err, &le) || !strings.Contains(le.Msg, "isn't the indexer's own address")):
				t.Errorf("signing in: %v, want it refused", err)
			case !c.refused && err != nil:
				t.Errorf("signing in: %v", err)
			}
			if n := elsewhere.Load() - before; n != 0 {
				t.Errorf("%d requests reached the other host", n)
			}
		})
	}
}
