package cardigann

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"golang.org/x/text/encoding/charmap"

	"github.com/stayarrwhile/stayarrwhile/internal/indexers/newznab"
)

// A site in windows-1251: a sign-in with a Cyrillic button, a search by
// form value and one by a word in the path. All invented.
const cyrillicDef = `
id: kettle-board
name: Kettle Board
type: private
encoding: %s
links:
  - http://kettle.invalid/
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
    login: "Вход"
  test:
    path: index.php
    selector: a.logout
search:
  paths:
    - path: tracker.php
      inputs:
        nm: "{{ .Keywords }}"
    - path: "search/{{ .Keywords }}"
      inheritinputs: false
  rows:
    selector: tr.row
  fields:
    title:
      selector: a.title
    download:
      selector: a.title
      attribute: href
    size:
      text: 1 GB
    category:
      text: 1
    seeders:
      text: 5
    leechers:
      text: 0
`

func cp1251(t *testing.T, s string) string {
	t.Helper()
	b, err := charmap.Windows1251.NewEncoder().String(s)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func fromCP1251(t *testing.T, s string) string {
	t.Helper()
	b, err := charmap.Windows1251.NewDecoder().String(s)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// cyrillicSite answers as the site would, reading what it's sent the way
// it reads its own forms: in enc's bytes. It records what it understood.
func cyrillicSite(t *testing.T, decode func(string) string, got map[string]string) *site {
	return newSite(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/login.php" && r.Method == http.MethodPost:
			v := r.PostForm // newSite parsed it: the bytes as sent
			got["user"], got["pass"], got["button"] = decode(v.Get("login_username")), decode(v.Get("login_password")), decode(v.Get("login"))
			http.SetCookie(w, &http.Cookie{Name: "bb_session", Value: "s1"})
			htmlOut(w, []byte("<html><body>ok</body></html>"))
		case r.URL.Path == "/index.php":
			htmlOut(w, []byte(`<html><body><a class="logout" href="login.php?logout=1">x</a></body></html>`))
		case r.URL.Path == "/tracker.php":
			v, _ := url.ParseQuery(r.URL.RawQuery)
			got["nm"] = decode(v.Get("nm"))
			htmlOut(w, []byte(cp1251(t, `<html><body><table><tr class="row"><td><a class="title" href="dl.php?t=1">Кино - Группа крови - 1988, FLAC</a></td></tr></table><a class="logout">x</a></body></html>`)))
		case strings.HasPrefix(r.URL.Path, "/search/"):
			p, _ := url.QueryUnescape(strings.TrimPrefix(r.URL.EscapedPath(), "/search/")) // words in a path go as a query value does
			got["path"] = decode(p)
			htmlOut(w, []byte(`<html><body><a class="logout">x</a></body></html>`))
		default:
			http.NotFound(w, r)
		}
	})
}

// What StayArrwhile sends a windows-1251 site is written in windows-1251,
// as the site's own forms send it: a Cyrillic artist's name sent as UTF-8
// arrived as nonsense and found nothing. A character the set lacks goes as
// a browser sends it, "&#NNNN;". The site's pages are read in it too.
func TestAWindows1251SiteGetsItsWordsInWindows1251(t *testing.T) {
	d, err := Parse([]byte(strings.Replace(cyrillicDef, "%s", "windows-1251", 1)))
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	s := cyrillicSite(t, func(v string) string { return fromCP1251(t, v) }, got)
	e := engineFor(t, d, s, map[string]string{"username": "Игорь", "password": "пароль"})
	rels, err := e.Search(context.Background(), newznab.Query{Type: "search", Q: "Кино Группа крови 東"})
	if err != nil {
		t.Fatal(err)
	}
	if got["user"] != "Игорь" || got["pass"] != "пароль" || got["button"] != "Вход" {
		t.Errorf("the sign-in, as the site read it: %q %q %q", got["user"], got["pass"], got["button"])
	}
	if got["nm"] != "Кино Группа крови &#26481;" {
		t.Errorf("the search words, as the site read them: %q", got["nm"])
	}
	if got["path"] != "Кино Группа крови &#26481;" {
		t.Errorf("the words in the path, as the site read them: %q", got["path"])
	}
	if len(rels) != 1 || rels[0].Title != "Кино - Группа крови - 1988, FLAC" {
		t.Errorf("the page read in windows-1251: %+v", rels)
	}
}

// A UTF-8 site gets UTF-8, as before.
func TestAUTF8SiteGetsUTF8(t *testing.T) {
	d, err := Parse([]byte(strings.Replace(cyrillicDef, "%s", "UTF-8", 1)))
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	s := cyrillicSite(t, func(v string) string { return v }, got)
	e := engineFor(t, d, s, map[string]string{"username": "Игорь", "password": "пароль"})
	if _, err := e.Search(context.Background(), newznab.Query{Type: "search", Q: "Кино 東"}); err != nil {
		t.Fatal(err)
	}
	if got["user"] != "Игорь" || got["nm"] != "Кино 東" || got["path"] != "Кино 東" {
		t.Errorf("as the site read them: %v", got)
	}
}
