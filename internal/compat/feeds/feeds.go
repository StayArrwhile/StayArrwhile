// Package feeds serves StayArrwhile's own Torznab/Newznab feeds, so other
// apps can add it as an indexer: one feed per indexer at /feeds/{id}/api,
// and aggregated feeds across indexers at /feeds/all/api (everything),
// /feeds/torrents/api and /feeds/usenet/api. Download links point back here
// (/feeds/{id}/dl/{token}), so the indexers' own keys and cookies never
// leave the box. Authentication is the caller's StayArrwhile API key.
package feeds

import (
	"context"
	"encoding/xml"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/indexers"
	"github.com/stayarrwhile/stayarrwhile/internal/indexers/cardigann"
	"github.com/stayarrwhile/stayarrwhile/internal/indexers/newznab"
	"github.com/stayarrwhile/stayarrwhile/internal/secrets"
)

// Deps are what the feeds read through.
type Deps struct {
	Indexers *indexers.Service
	Secrets  *secrets.Store
	Log      *slog.Logger
	Now      func() time.Time
	// BaseURL is how the caller reaches this server (scheme://host/base).
	BaseURL func(r *http.Request) string
	// Authorized reports whether the request carries a valid key.
	Authorized func(r *http.Request) bool
	Version    string
}

// Handler serves the feeds.
type Handler struct {
	Deps
	mu    sync.Mutex
	cache map[string]cached
}

type cached struct {
	at    time.Time
	found []indexers.Found
}

// cacheFor keeps a search's results while an app pages through them.
const cacheFor = 2 * time.Minute

// New returns the handler.
func New(d Deps) *Handler {
	if d.Now == nil {
		d.Now = time.Now
	}
	return &Handler{Deps: d, cache: map[string]cached{}}
}

// Error is a Newznab error response.
func Error(w http.ResponseWriter, code int, desc string) {
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	status := http.StatusOK
	switch code {
	case 100, 101, 102:
		status = http.StatusUnauthorized
	case 300:
		status = http.StatusNotFound
	}
	w.WriteHeader(status)
	_, _ = fmt.Fprintf(w, `<?xml version="1.0" encoding="UTF-8"?>`+"\n"+`<error code="%d" description="%s"/>`, code, xmlEscape(desc))
}

func xmlEscape(s string) string {
	var b strings.Builder
	_ = xml.EscapeText(&b, []byte(s))
	return b.String()
}

// scope is which indexers a feed covers.
type scope struct {
	all      bool
	id       int64
	protocol string
	name     string
}

func (h *Handler) scope(ctx context.Context, seg string) (scope, *indexers.Indexer, bool) {
	switch seg {
	case "all":
		return scope{all: true, name: "All indexers"}, nil, true
	case "torrents":
		return scope{all: true, protocol: "torrent", name: "All torrent indexers"}, nil, true
	case "usenet":
		return scope{all: true, protocol: "usenet", name: "All usenet indexers"}, nil, true
	}
	id, err := strconv.ParseInt(seg, 10, 64)
	if err != nil {
		return scope{}, nil, false
	}
	ix, err := h.Indexers.Get(ctx, id)
	if err != nil {
		return scope{}, nil, false
	}
	return scope{id: id, protocol: ix.Protocol, name: ix.Name}, &ix, true
}

// ServeHTTP handles /feeds/{scope}/api and /feeds/{id}/dl/{token}; the
// prefix before /feeds (or /prowlarr) is ignored.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	p := r.URL.Path
	for _, pre := range []string{"/feeds/", "/prowlarr/"} {
		if i := strings.Index(p, pre); i >= 0 {
			p = p[i+len(pre):]
			break
		}
	}
	parts := strings.Split(strings.Trim(p, "/"), "/")
	if !h.Authorized(r) {
		Error(w, 100, "Incorrect user credentials: send your StayArrwhile API key as apikey")
		return
	}
	switch {
	case len(parts) == 2 && parts[1] == "api":
		h.api(w, r, parts[0])
	case len(parts) == 3 && parts[1] == "dl":
		h.download(w, r, parts[0], parts[2])
	case len(parts) == 2 && parts[1] == "download": // Prowlarr's form: ?link=<token>
		h.download(w, r, parts[0], r.URL.Query().Get("link"))
	default:
		Error(w, 202, "No such function")
	}
}

func (h *Handler) api(w http.ResponseWriter, r *http.Request, seg string) {
	sc, ix, ok := h.scope(r.Context(), seg)
	if !ok {
		Error(w, 300, "No such indexer: "+seg)
		return
	}
	q := r.URL.Query()
	t := strings.ToLower(q.Get("t"))
	switch t {
	case "caps":
		h.caps(w, r, sc, ix)
	case "search", "tvsearch", "tv-search", "movie", "movie-search", "music", "audio", "music-search":
		h.search(w, r, sc, t)
	case "":
		Error(w, 200, "Missing parameter: t")
	default:
		Error(w, 202, "No such function: "+t)
	}
}

type capsSearching struct {
	Available       string `xml:"available,attr"`
	SupportedParams string `xml:"supportedParams,attr"`
}

type capsCat struct {
	ID     int       `xml:"id,attr"`
	Name   string    `xml:"name,attr"`
	Subcat []capsCat `xml:"subcat"`
}

type capsXML struct {
	XMLName xml.Name `xml:"caps"`
	Server  struct {
		Version   string `xml:"version,attr"`
		Title     string `xml:"title,attr"`
		Strapline string `xml:"strapline,attr"`
	} `xml:"server"`
	Limits struct {
		Default int `xml:"default,attr"`
		Max     int `xml:"max,attr"`
	} `xml:"limits"`
	Searching struct {
		Search      capsSearching `xml:"search"`
		TVSearch    capsSearching `xml:"tv-search"`
		MovieSearch capsSearching `xml:"movie-search"`
		MusicSearch capsSearching `xml:"music-search"`
		AudioSearch capsSearching `xml:"audio-search"`
		BookSearch  capsSearching `xml:"book-search"`
	} `xml:"searching"`
	Categories struct {
		Category []capsCat `xml:"category"`
	} `xml:"categories"`
}

func yes(b bool) string {
	if b {
		return "yes"
	}
	return "no"
}

// standardCats are offered by aggregated feeds (films, TV, music).
var standardCats = []int{2000, 2010, 2020, 2030, 2040, 2045, 2050, 2060, 2070, 2080, 5000, 5010, 5020, 5030, 5040, 5045, 5050, 5060, 5070, 5080, 3000, 3010, 3040}

func (h *Handler) caps(w http.ResponseWriter, _ *http.Request, sc scope, ix *indexers.Indexer) {
	var c capsXML
	c.Server.Version, c.Server.Title, c.Server.Strapline = h.Version, "StayArrwhile · "+sc.name, "StayArrwhile indexer feed"
	c.Limits.Default, c.Limits.Max = 100, 100
	// The aggregate searches each indexer the way it can, so it offers
	// every mode; ids an indexer can't use fall back to the title.
	tv, movie, music := true, true, true
	tvp, mvp, mup := "q,season,ep,imdbid,tvdbid,tmdbid", "q,imdbid,tmdbid", "q,artist,album"
	cats := standardCats
	if ix != nil {
		tv, movie, music = ix.Caps.TVSearch, ix.Caps.MovieSearch, ix.Caps.MusicSearch
		tvp, mvp, mup = join(ix.Caps.TVParams, "q,season,ep"), join(ix.Caps.MovieParams, "q"), join(ix.Caps.MusicParams, "q")
		cats = nil
		for _, cat := range ix.Caps.Categories {
			cats = append(cats, cat.ID)
			for _, s := range cat.Subs {
				cats = append(cats, s.ID)
			}
		}
		if len(cats) == 0 {
			cats = append(append([]int{}, ix.Categories...), ix.TVCategories...)
		}
	}
	c.Searching.Search = capsSearching{"yes", "q"}
	c.Searching.TVSearch = capsSearching{yes(tv), tvp}
	c.Searching.MovieSearch = capsSearching{yes(movie), mvp}
	c.Searching.MusicSearch = capsSearching{yes(music), mup}
	c.Searching.AudioSearch = capsSearching{yes(music), mup}
	c.Searching.BookSearch = capsSearching{"no", "q"}
	c.Categories.Category = categoryTree(cats)
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	_, _ = w.Write([]byte(xml.Header))
	enc := xml.NewEncoder(w)
	enc.Indent("", "  ")
	_ = enc.Encode(c)
}

func join(ps []string, def string) string {
	if len(ps) == 0 {
		return def
	}
	return strings.Join(ps, ",")
}

func categoryTree(ids []int) []capsCat {
	byTop := map[int]*capsCat{}
	var order []int
	for _, id := range ids {
		top := id / 1000 * 1000
		if _, ok := byTop[top]; !ok {
			byTop[top] = &capsCat{ID: top, Name: catName(top)}
			order = append(order, top)
		}
		if id != top {
			dup := false
			for _, s := range byTop[top].Subcat {
				dup = dup || s.ID == id
			}
			if !dup {
				byTop[top].Subcat = append(byTop[top].Subcat, capsCat{ID: id, Name: catName(id)})
			}
		}
	}
	sort.Ints(order)
	out := make([]capsCat, 0, len(order))
	for _, t := range order {
		out = append(out, *byTop[t])
	}
	return out
}

func catName(id int) string {
	if n := cardigann.CategoryName(id); n != "" {
		return n
	}
	return strconv.Itoa(id)
}

// ParseQuery reads a Newznab request's parameters.
func ParseQuery(v url.Values, t string) newznab.Query {
	q := newznab.Query{Q: strings.TrimSpace(v.Get("q")), Season: v.Get("season"), Ep: v.Get("ep"), Artist: v.Get("artist"), Album: v.Get("album")}
	switch t {
	case "tvsearch", "tv-search":
		q.Type = "tvsearch"
	case "movie", "movie-search":
		q.Type = "movie"
	case "music", "audio", "music-search":
		q.Type = "music"
	default:
		q.Type = "search"
	}
	if im := strings.TrimSpace(v.Get("imdbid")); im != "" && im != "0" {
		q.IMDbID = "tt" + strings.TrimPrefix(strings.ToLower(im), "tt")
	}
	q.TMDbID, _ = strconv.Atoi(v.Get("tmdbid"))
	q.TVDbID, _ = strconv.Atoi(v.Get("tvdbid"))
	if y, err := strconv.Atoi(v.Get("year")); err == nil {
		q.Year = y
	}
	for _, c := range strings.Split(v.Get("cat"), ",") {
		if n, err := strconv.Atoi(strings.TrimSpace(c)); err == nil && n > 0 {
			q.Categories = append(q.Categories, n)
		}
	}
	return q
}

func cacheKey(sc scope, q newznab.Query) string {
	return fmt.Sprintf("%v|%d|%s|%+v", sc.all, sc.id, sc.protocol, q)
}

// Run searches (or reuses a search from the last two minutes while an app
// pages through it) and returns everything found, newest first.
func (h *Handler) Run(ctx context.Context, all bool, id int64, protocol string, ids []int64, q newznab.Query) []indexers.Found {
	sc := scope{all: all, id: id, protocol: protocol}
	key := cacheKey(sc, q) + fmt.Sprint(ids)
	now := h.Now()
	h.mu.Lock()
	for k, c := range h.cache {
		if now.Sub(c.at) > cacheFor {
			delete(h.cache, k)
		}
	}
	if c, ok := h.cache[key]; ok {
		h.mu.Unlock()
		return c.found
	}
	h.mu.Unlock()
	f := indexers.Filter{Protocol: protocol, IDs: ids}
	if !all {
		f.IDs = []int64{id}
	}
	q.Limit, q.Offset = 0, 0
	found, results, err := h.Indexers.Search(ctx, q, f)
	if err != nil {
		h.Log.Warn("feed search", "err", err)
		return nil
	}
	for _, res := range results {
		if res.Error != "" {
			h.Log.Info("feed search: indexer left out", "indexer", res.Indexer, "error", res.Error)
		}
	}
	found = filterCats(found, q.Categories)
	sort.SliceStable(found, func(i, j int) bool { return found[i].Release.PublishDate.After(found[j].Release.PublishDate) })
	h.mu.Lock()
	h.cache[key] = cached{at: now, found: found}
	h.mu.Unlock()
	return found
}

// filterCats keeps releases in the requested categories (or their parent
// category); releases with no category are kept.
func filterCats(in []indexers.Found, cats []int) []indexers.Found {
	if len(cats) == 0 {
		return in
	}
	want := map[int]bool{}
	for _, c := range cats {
		want[c] = true
	}
	out := in[:0:0]
	for _, f := range in {
		if len(f.Release.Categories) == 0 {
			out = append(out, f)
			continue
		}
		for _, c := range f.Release.Categories {
			if want[c] || want[c/1000*1000] {
				out = append(out, f)
				break
			}
		}
	}
	return out
}

// DownloadURL is the link an app fetches a release through.
func (h *Handler) DownloadURL(r *http.Request, prefix string, f indexers.Found) string {
	link := f.Release.Link
	if strings.HasPrefix(strings.ToLower(link), "magnet:") {
		return link
	}
	tok, err := h.Secrets.SealToken(feedPurpose(f.Indexer.ID, f.Indexer.CreatedAt), link)
	if err != nil {
		return ""
	}
	name := url.PathEscape(fileName(f))
	return fmt.Sprintf("%s/%s/%d/dl/%s?apikey=%s&file=%s", h.BaseURL(r), prefix, f.Indexer.ID, tok, url.QueryEscape(apiKey(r)), name)
}

func apiKey(r *http.Request) string {
	if k := r.Header.Get("X-Api-Key"); k != "" {
		return k
	}
	return r.URL.Query().Get("apikey")
}

func fileName(f indexers.Found) string {
	ext := ".torrent"
	if f.Indexer.Protocol == "usenet" {
		ext = ".nzb"
	}
	return strings.Map(func(r rune) rune {
		if strings.ContainsRune(`<>:"/\|?*`, r) || r < 32 {
			return '_'
		}
		return r
	}, f.Release.Title) + ext
}

type attr struct {
	XMLName xml.Name
	Name    string `xml:"name,attr"`
	Value   string `xml:"value,attr"`
}

type enclosure struct {
	URL    string `xml:"url,attr"`
	Length int64  `xml:"length,attr"`
	Type   string `xml:"type,attr"`
}

type guid struct {
	IsPermaLink bool   `xml:"isPermaLink,attr"`
	Value       string `xml:",chardata"`
}

type itemXML struct {
	Title     string    `xml:"title"`
	GUID      guid      `xml:"guid"`
	Indexer   indexerEl `xml:"prowlarrindexer"`
	Type      string    `xml:"type"`
	Comments  string    `xml:"comments,omitempty"`
	PubDate   string    `xml:"pubDate"`
	Size      int64     `xml:"size"`
	Link      string    `xml:"link"`
	Category  []int     `xml:"category"`
	Enclosure enclosure `xml:"enclosure"`
	Attrs     []attr
}

type indexerEl struct {
	ID   int64  `xml:"id,attr"`
	Name string `xml:",chardata"`
}

const (
	nsTorznab = "http://torznab.com/schemas/2015/feed"
	nsNewznab = "http://www.newznab.com/DTD/2010/feeds/attributes/"
)

func (h *Handler) search(w http.ResponseWriter, r *http.Request, sc scope, t string) {
	v := r.URL.Query()
	q := ParseQuery(v, t)
	if q.Type == "tvsearch" && q.Ep != "" && q.Season == "" {
		Error(w, 201, "Incorrect parameter: ep needs season")
		return
	}
	found := h.Run(r.Context(), sc.all, sc.id, sc.protocol, nil, q)
	offset, _ := strconv.Atoi(v.Get("offset"))
	limit, err := strconv.Atoi(v.Get("limit"))
	if err != nil || limit <= 0 || limit > 100 {
		limit = 100
	}
	total := len(found)
	if offset < 0 {
		offset = 0
	}
	if offset > len(found) {
		found = nil
	} else {
		found = found[offset:min(offset+limit, len(found))]
	}
	h.writeRSS(w, r, sc, found, offset, total)
}

func (h *Handler) writeRSS(w http.ResponseWriter, r *http.Request, sc scope, found []indexers.Found, offset, total int) {
	w.Header().Set("Content-Type", "application/rss+xml; charset=utf-8")
	var b strings.Builder
	b.WriteString(xml.Header)
	b.WriteString(`<rss version="2.0" xmlns:atom="http://www.w3.org/2005/Atom" xmlns:torznab="` + nsTorznab + `" xmlns:newznab="` + nsNewznab + `">` + "\n<channel>\n")
	fmt.Fprintf(&b, "<atom:link href=\"%s\" rel=\"self\" type=\"application/rss+xml\"/>\n", xmlEscape(h.BaseURL(r)+r.URL.Path))
	fmt.Fprintf(&b, "<title>StayArrwhile · %s</title>\n<description>StayArrwhile indexer feed</description>\n<link>%s</link>\n", xmlEscape(sc.name), xmlEscape(h.BaseURL(r)))
	fmt.Fprintf(&b, "<newznab:response offset=\"%d\" total=\"%d\"/>\n", offset, total)
	for _, f := range found {
		rel := f.Release
		torrent := f.Indexer.Protocol == "torrent"
		ns, typ := nsNewznab, "application/x-nzb"
		if torrent {
			ns, typ = nsTorznab, "application/x-bittorrent"
		}
		link := h.DownloadURL(r, "feeds", f)
		cats := rel.Categories
		if len(cats) == 0 {
			cats = []int{8000}
		}
		it := itemXML{Title: rel.Title, GUID: guid{IsPermaLink: false, Value: fmt.Sprintf("stayarr:%d:%s", f.Indexer.ID, rel.GUID)},
			Indexer: indexerEl{ID: f.Indexer.ID, Name: f.Indexer.Name}, Type: "public", Comments: rel.InfoURL,
			PubDate: rel.PublishDate.UTC().Format(time.RFC1123Z), Size: rel.Size, Link: link, Category: cats,
			Enclosure: enclosure{URL: link, Length: rel.Size, Type: typ}}
		add := func(name, value string) {
			if value != "" {
				it.Attrs = append(it.Attrs, attr{XMLName: xml.Name{Space: ns, Local: "attr"}, Name: name, Value: value})
			}
		}
		for _, c := range cats {
			add("category", strconv.Itoa(c))
		}
		add("size", strconv.FormatInt(rel.Size, 10))
		if torrent {
			add("seeders", strconv.Itoa(rel.Seeders))
			add("peers", strconv.Itoa(max(rel.Peers, rel.Seeders)))
			add("infohash", rel.InfoHash)
			add("magneturl", rel.MagnetURL)
			add("downloadvolumefactor", strconv.FormatFloat(rel.DownloadVol, 'f', -1, 64))
			add("uploadvolumefactor", strconv.FormatFloat(rel.UploadVol, 'f', -1, 64))
			if rel.MinRatio > 0 {
				add("minimumratio", strconv.FormatFloat(rel.MinRatio, 'f', -1, 64))
			}
			if rel.IMDbID != "" {
				add("imdbid", rel.IMDbID)
			}
		} else {
			add("grabs", strconv.Itoa(rel.Grabs))
			if rel.IMDbID != "" {
				add("imdb", strings.TrimPrefix(rel.IMDbID, "tt"))
			}
		}
		if rel.Grabs > 0 && torrent {
			add("grabs", strconv.Itoa(rel.Grabs))
		}
		if rel.TMDbID > 0 {
			add("tmdbid", strconv.Itoa(rel.TMDbID))
		}
		if rel.TVDbID > 0 {
			add("tvdbid", strconv.Itoa(rel.TVDbID))
		}
		s, err := xml.Marshal(it)
		if err != nil {
			continue
		}
		b.WriteString(fixNamespaces(string(s)))
		b.WriteString("\n")
	}
	b.WriteString("</channel>\n</rss>\n")
	_, _ = w.Write([]byte(b.String()))
}

// fixNamespaces turns encoding/xml's explicit namespace declarations into
// the torznab:/newznab: prefixes the channel declares (parsers such as
// Sonarr's read them by namespace, others by prefix).
func fixNamespaces(s string) string {
	s = strings.ReplaceAll(s, `<itemXML>`, `<item>`)
	s = strings.ReplaceAll(s, `</itemXML>`, `</item>`)
	s = strings.ReplaceAll(s, `<attr xmlns="`+nsTorznab+`" `, `<torznab:attr `)
	s = strings.ReplaceAll(s, `<attr xmlns="`+nsNewznab+`" `, `<newznab:attr `)
	s = strings.ReplaceAll(s, `></attr>`, `/>`)
	return s
}

func (h *Handler) download(w http.ResponseWriter, r *http.Request, seg, token string) {
	id, err := strconv.ParseInt(seg, 10, 64)
	if err != nil || token == "" {
		Error(w, 300, "No such release")
		return
	}
	ix, err := h.Indexers.DB.Q.GetIndexer(r.Context(), id)
	if err != nil {
		Error(w, 300, "No such release: that indexer is gone")
		return
	}
	link, err := h.Secrets.OpenToken(feedPurpose(id, ix.CreatedAt), token)
	if err != nil {
		Error(w, 300, "That download link isn't valid here (was it made by another install?)")
		return
	}
	data, name, magnet, err := h.Indexers.Fetch(r.Context(), id, link)
	if err != nil {
		h.Log.Warn("feed download failed", "indexer_id", id, "err", err)
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte("StayArrwhile couldn't fetch the release: " + err.Error())) //nolint:gosec // plain text with nosniff, not HTML
		return
	}
	if strings.HasPrefix(strings.ToLower(magnet), "magnet:") {
		http.Redirect(w, r, magnet, http.StatusFound) //nolint:gosec // only ever a magnet: link
		return
	}
	if f := r.URL.Query().Get("file"); f != "" {
		name = f
	}
	ct := "application/x-bittorrent"
	if strings.HasSuffix(strings.ToLower(name), ".nzb") || strings.Contains(string(data[:min(len(data), 200)]), "<nzb") {
		ct = "application/x-nzb"
	}
	w.Header().Set("Content-Type", ct)
	w.Header().Set("Content-Disposition", `attachment; filename="`+strings.ReplaceAll(name, `"`, "")+`"`)
	_, _ = w.Write(data) //nolint:gosec // a .torrent/.nzb attachment with its own content type
}

// feedPurpose seals a feed's download links to its indexer, by id and by
// when it was made: SQLite gives a new indexer a deleted one's id, and the
// old links then fetched through the new one, with its cookies (field notes
// item 132, R8-7).
func feedPurpose(id, createdAt int64) string { return fmt.Sprintf("feed:%d:%d", id, createdAt) }
