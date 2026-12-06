package cardigann

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/stayarrwhile/stayarrwhile/internal/indexers/newznab"
)

// A site that shows its captcha only in its answer to a sign-in (after a
// refused password, or when it suspects a script) is a captcha, which
// means the owner's browser cookie: not "check the username and password",
// which no password could fix.
func TestACaptchaInTheSignInAnswerAsksForTheCookie(t *testing.T) {
	d, err := Parse([]byte(`
id: harbour-gate
name: Harbour Gate
type: private
links: [http://harbour.invalid/]
caps:
  categorymappings:
    - {id: 1, cat: Audio, desc: Music}
  modes:
    search: [q]
settings:
  - {name: username, type: text, label: Username}
  - {name: password, type: password, label: Password}
login:
  path: login.php
  method: post
  inputs:
    login_username: "{{ .Config.username }}"
    login_password: "{{ .Config.password }}"
  captcha:
    type: image
    selector: img[src*="/captcha/"]
    input: cap_code
  error:
    - selector: h4.warn
  test:
    path: index.php
    selector: a.logout
search:
  paths:
    - path: tracker.php
  rows:
    selector: tr.row
  fields:
    title:
      selector: a
    download:
      selector: a
      attribute: href
`))
	if err != nil {
		t.Fatal(err)
	}
	s := newSite(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/login.php" {
			t.Errorf("unexpected %s %s: the captcha must stop the sign-in", r.Method, r.URL)
			http.NotFound(w, r)
			return
		}
		if r.Method == http.MethodGet {
			htmlOut(w, []byte(`<html><body><form action="login.php" method="post"><input name="login_username"><input name="login_password" type="password"></form></body></html>`))
			return
		}
		htmlOut(w, []byte(`<html><body><h4 class="warn">Wrong username or password</h4><img src="/captcha/7/abc.jpg"><input name="cap_code_abc"></body></html>`))
	})
	e := engineFor(t, d, s, map[string]string{"username": "u", "password": "p"})
	_, err = e.Search(context.Background(), newznab.Query{Type: "search", Q: "x"})
	var le *LoginError
	if !errors.As(err, &le) || le.Reason != "captcha" || !strings.Contains(le.Msg, "cookie") {
		t.Errorf("a captcha in the answer: %v", err)
	}
}
