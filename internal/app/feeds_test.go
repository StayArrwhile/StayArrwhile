package app_test

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/indexers/newznab"
	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
)

// capsWithIDs is a fake indexer that searches TV and films by id.
const capsWithIDs = `<?xml version="1.0" encoding="UTF-8"?><caps><server title="Fake"/><limits max="100" default="100"/>` +
	`<searching><search available="yes" supportedParams="q"/><tv-search available="yes" supportedParams="q,season,ep,tvdbid"/>` +
	`<movie-search available="yes" supportedParams="q,imdbid,tmdbid"/></searching>` +
	`<categories><category id="2000" name="Movies"><subcat id="2045" name="Movies/UHD"/></category>` +
	`<category id="5000" name="TV"><subcat id="5040" name="TV/HD"/></category></categories></caps>`

var feedReleases = append(append([]testfakes.Release{}, northlightReleases...),
	testfakes.Release{Title: "Undertow.S02E04.Harbour.Lights.1080p.WEB-DL.DDP5.1.H.264-NTb", Size: 2300 << 20, Age: 7 * 24 * time.Hour, Seeders: 140, TVDbID: 401001},
	testfakes.Release{Title: "Undertow.S02E04.720p.HDTV.x264-FGT", Size: 900 << 20, Age: 7 * 24 * time.Hour, Seeders: 30, TVDbID: 401001},
)

type nsAttr struct {
	Name  string `xml:"name,attr"`
	Value string `xml:"value,attr"`
}

// sonarrItem reads an item the way Sonarr's Torznab/Newznab parsers do:
// attributes by namespace, the enclosure for the download link and size.
type sonarrItem struct {
	Title     string `xml:"title"`
	GUID      string `xml:"guid"`
	PubDate   string `xml:"pubDate"`
	Link      string `xml:"link"`
	Comments  string `xml:"comments"`
	Size      int64  `xml:"size"`
	Enclosure struct {
		URL    string `xml:"url,attr"`
		Length int64  `xml:"length,attr"`
		Type   string `xml:"type,attr"`
	} `xml:"enclosure"`
	Torznab []nsAttr `xml:"http://torznab.com/schemas/2015/feed attr"`
	Newznab []nsAttr `xml:"http://www.newznab.com/DTD/2010/feeds/attributes/ attr"`
}

type sonarrFeed struct {
	XMLName xml.Name `xml:"rss"`
	Channel struct {
		Items []sonarrItem `xml:"item"`
	} `xml:"channel"`
}

type feedError struct {
	XMLName     xml.Name `xml:"error"`
	Code        int      `xml:"code,attr"`
	Description string   `xml:"description,attr"`
}

func attrs(as []nsAttr) map[string]string {
	m := map[string]string{}
	for _, a := range as {
		if _, ok := m[a.Name]; !ok {
			m[a.Name] = a.Value
		}
	}
	return m
}

// Checklist 5: other apps can add StayArrwhile as a Torznab/Newznab indexer
// and search it. Every request Sonarr, Radarr, Prowlarr and Lidarr make is
// replayed and the answers are read as their parsers read them; a release
// is grabbed through the feed's own download link.
func TestFeedsContract(t *testing.T) {
	w := newIndexerWorld(t)
	tor := testfakes.NewIndexer(true, "tor-key", feedReleases)
	tor.CapsXML = capsWithIDs
	t.Cleanup(tor.Close)
	nzb := testfakes.NewIndexer(false, "nzb-key", northlightReleases[:3])
	t.Cleanup(nzb.Close)
	torID := w.addTorznab(t, "Harbour", tor.URL, "tor-key", map[string]any{"tvCategories": []int{5000}})
	expect(t, w.c.do("POST", "/api/v1/indexers", map[string]any{"name": "Gull", "kind": "newznab", "url": nzb.URL, "apiKey": "nzb-key",
		"priority": 25, "enabled": true, "enableRss": true, "enableSearch": true, "categories": []int{2000}}, nil), http.StatusCreated)

	var key map[string]any
	expect(t, w.c.do("POST", "/api/v1/settings/apikey/reveal", nil, &key), http.StatusOK)
	apiKey := key["key"].(string)
	var info map[string]any
	expect(t, w.c.do("GET", "/api/v1/indexers/feeds", nil, &info), http.StatusOK)
	if info["torrents"] != w.h.srv.URL+"/feeds/torrents/api" || info["apiKeyLast4"] != apiKey[len(apiKey)-4:] {
		t.Fatalf("feed info %v", info)
	}

	raw, err := os.ReadFile("../../testdata/compat/torznab/clients.json")
	if err != nil {
		t.Fatal(err)
	}
	var spec struct {
		Clients []struct {
			App, Kind, Feed string
			Steps           []struct {
				What, Path, Expect, TitleHas string
				MinItems                     int  `json:"minItems"`
				MaxItems                     *int `json:"maxItems"`
				Code                         int
			}
		}
		Prowlarr []struct {
			What, Path string
			List       bool
			Fields     []string
		}
	}
	if err := json.Unmarshal(raw, &spec); err != nil {
		t.Fatal(err)
	}
	hc := &http.Client{Timeout: 30 * time.Second}
	get := func(u string, hdr ...string) (*http.Response, []byte) {
		t.Helper()
		req, _ := http.NewRequestWithContext(context.Background(), http.MethodGet, u, nil)
		if len(hdr) == 2 {
			req.Header.Set(hdr[0], hdr[1])
		}
		resp, err := hc.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = resp.Body.Close() }()
		b, _ := io.ReadAll(resp.Body)
		return resp, b
	}
	var grabbed bool
	for _, cl := range spec.Clients {
		base := w.h.srv.URL + "/feeds/" + cl.Feed + "/api"
		for _, st := range cl.Steps {
			name := cl.App + " · " + st.What
			resp, body := get(base + strings.ReplaceAll(st.Path, "{key}", apiKey))
			switch st.Expect {
			case "error":
				var e feedError
				if err := xml.Unmarshal(body, &e); err != nil || e.Code != st.Code || e.Description == "" {
					t.Errorf("%s: want error %d, got %d %s", name, st.Code, resp.StatusCode, body)
				}
			case "caps":
				// Read with StayArrwhile's own client, which follows the same rules.
				c := &newznab.Client{BaseURL: w.h.srv.URL + "/feeds/" + cl.Feed, APIKey: apiKey, Torznab: cl.Kind == "torznab", HTTP: hc}
				caps, err := c.Caps(context.Background())
				if err != nil || !caps.Search || !caps.TVSearch || !caps.MovieSearch || len(caps.Categories) == 0 || caps.Limit != 100 {
					t.Errorf("%s: caps %+v %v\n%s", name, caps, err, body)
				}
				if !bytes.Contains(body, []byte(`<category id="2000" name="Movies">`)) {
					t.Errorf("%s: categories missing:\n%s", name, body)
				}
			case "items":
				if resp.StatusCode != http.StatusOK || !strings.HasPrefix(resp.Header.Get("Content-Type"), "application/rss+xml") {
					t.Errorf("%s: %d %s", name, resp.StatusCode, resp.Header.Get("Content-Type"))
				}
				var f sonarrFeed
				if err := xml.Unmarshal(body, &f); err != nil {
					t.Fatalf("%s: not RSS: %v\n%s", name, err, body)
				}
				items := f.Channel.Items
				if len(items) < st.MinItems || (st.MaxItems != nil && len(items) > *st.MaxItems) {
					t.Errorf("%s: %d items\n%s", name, len(items), body)
				}
				for _, it := range items {
					if st.TitleHas != "" && !strings.Contains(it.Title, st.TitleHas) {
						t.Errorf("%s: off-target %q", name, it.Title)
					}
					if it.Title == "" || it.GUID == "" || it.Enclosure.URL == "" || it.Enclosure.URL != it.Link || it.Enclosure.Length <= 0 || it.Size != it.Enclosure.Length {
						t.Errorf("%s: item fields %+v", name, it)
					}
					if _, err := time.Parse(time.RFC1123Z, it.PubDate); err != nil {
						t.Errorf("%s: pubDate %q", name, it.PubDate)
					}
					if strings.Contains(it.Link, "tor-key") || strings.Contains(it.Link, "nzb-key") || strings.Contains(string(body), "tor-key") {
						t.Fatalf("%s: an indexer's own key leaked into the feed", name)
					}
					switch it.Enclosure.Type {
					case "application/x-bittorrent":
						a := attrs(it.Torznab)
						if a["seeders"] == "" || a["peers"] == "" || a["category"] == "" || a["size"] == "" || len(it.Newznab) > 0 {
							t.Errorf("%s: torznab attrs %v", name, a)
						}
						if cl.Kind == "newznab" {
							t.Errorf("%s: a torrent in the usenet feed", name)
						}
						if !grabbed {
							r2, data := get(it.Enclosure.URL)
							if r2.StatusCode != http.StatusOK || r2.Header.Get("Content-Type") != "application/x-bittorrent" || !bytes.HasPrefix(data, []byte("d")) {
								t.Fatalf("%s: grab through the feed: %d %s %.80q", name, r2.StatusCode, r2.Header.Get("Content-Type"), data)
							}
							grabbed = true
						}
					case "application/x-nzb":
						a := attrs(it.Newznab)
						if a["category"] == "" || a["size"] == "" || len(it.Torznab) > 0 {
							t.Errorf("%s: newznab attrs %v", name, a)
						}
					default:
						t.Errorf("%s: enclosure type %q", name, it.Enclosure.Type)
					}
				}
			}
		}
	}
	if !grabbed {
		t.Fatal("nothing was grabbed through the feed")
	}
	ix := w.indexer(t, torID)
	if ix["stats"].(map[string]any)["grabsToday"] != float64(1) {
		t.Errorf("the feed grab wasn't counted: %v", ix["stats"])
	}
	// A download link from another install (or tampered with) is refused.
	resp, body := get(w.h.srv.URL + "/feeds/1/dl/bm90LWEtdG9rZW4?apikey=" + apiKey)
	if resp.StatusCode != http.StatusNotFound || !bytes.Contains(body, []byte(`code="300"`)) {
		t.Errorf("bad token: %d %s", resp.StatusCode, body)
	}

	// Prowlarr v1: apps that read from Prowlarr.
	for _, p := range spec.Prowlarr {
		resp, body := get(w.h.srv.URL+p.Path, "X-Api-Key", apiKey)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("prowlarr %s: %d %s", p.What, resp.StatusCode, body)
		}
		var objs []map[string]any
		if p.List {
			if err := json.Unmarshal(body, &objs); err != nil || len(objs) == 0 {
				t.Fatalf("prowlarr %s: %v %s", p.What, err, body)
			}
		} else {
			var o map[string]any
			if err := json.Unmarshal(body, &o); err != nil {
				t.Fatal(err)
			}
			objs = []map[string]any{o}
		}
		for _, o := range objs {
			for _, f := range p.Fields {
				if _, ok := o[f]; !ok {
					t.Errorf("prowlarr %s: no %q in %v", p.What, f, o)
				}
			}
		}
		if p.What == "system status" && (objs[0]["appName"] != "Prowlarr" || !strings.HasPrefix(objs[0]["version"].(string), "1.")) {
			t.Errorf("status %v", objs[0])
		}
		if p.What == "search" {
			for _, o := range objs {
				if o["protocol"] != "torrent" || !strings.Contains(o["title"].(string), "Northlight") {
					t.Errorf("search item %v", o)
				}
			}
			r2, data := get(objs[0]["downloadUrl"].(string))
			if r2.StatusCode != http.StatusOK || !bytes.HasPrefix(data, []byte("d")) {
				t.Errorf("prowlarr download: %d %.60q", r2.StatusCode, data)
			}
		}
		if p.What == "search with id tokens" {
			for _, o := range objs {
				if !strings.Contains(o["title"].(string), "Undertow.S02E04") {
					t.Errorf("token search item %v", o["title"])
				}
			}
		}
	}
	// Without a key the Prowlarr API answers 401.
	resp, _ = get(w.h.srv.URL + "/prowlarr/api/v1/indexer")
	if resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("no key: %d", resp.StatusCode)
	}
}
