package testfakes

import (
	"bytes"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Phase 8: a fake MusicBrainz (ws/2 JSON) and Cover Art Archive with an
// invented catalogue from the design fixtures. The MusicBrainz fake logs
// every request with its arrival time and answers 503, as the real
// service does, when two arrive less than a second apart; tests read the
// log to prove the client never breaks the limit.

// MBTrack is a track: title and length.
type MBTrack struct {
	Title string
	Len   string // "4:22"
}

// MBRelease is one edition of a release group.
type MBRelease struct {
	ID, Title, Country, Date, Status, Disambiguation, Label string
	// Media holds each disc's format and tracks.
	Media []MBMedium
}

// MBMedium is a disc.
type MBMedium struct {
	Format string
	Tracks []MBTrack
}

// MBGroup is a release group (an album, EP or single).
type MBGroup struct {
	ID, Title, Primary, Date string
	Secondary                []string
	Releases                 []MBRelease
	// Cover colours for the fake archive ("" = no cover).
	Bg, Fg string
}

// MBArtist is an artist with their release groups.
type MBArtist struct {
	ID, Name, Sort, Type, Country, Disambiguation, Begin string
	Aliases                                              []string
	Genres                                               []string
	Groups                                               []MBGroup
}

func secs(l string) int64 {
	m, s, _ := strings.Cut(l, ":")
	mm, _ := strconv.Atoi(m)
	ss, _ := strconv.Atoi(s)
	return int64(mm*60+ss) * 1000
}

// TrackMs is a track's length in milliseconds.
func (t MBTrack) TrackMs() int64 { return secs(t.Len) }

func rgID(n int) string  { return fmt.Sprintf("00000000-0000-4000-8000-%012d", n) }
func relID(n int) string { return fmt.Sprintf("00000000-0000-4000-a000-%012d", n) }

// ArtistMBID returns a fixture artist's MBID (1 The Northern Arc, 2
// Brightwater, 3 Moth & Lantern), matching the Lidarr contract fixtures.
func ArtistMBID(n int) string { return fmt.Sprintf("00000000-0000-4000-9000-%012d", n) }

// GroupMBID returns a fixture release group's MBID (101–109 The Northern
// Arc, 201–203 Brightwater, 301 Moth & Lantern).
func GroupMBID(n int) string { return rgID(n) }

func tracks(pairs ...string) []MBTrack {
	var out []MBTrack
	for i := 0; i+1 < len(pairs); i += 2 {
		out = append(out, MBTrack{pairs[i], pairs[i+1]})
	}
	return out
}

func digital(id int, title, date string, t []MBTrack) MBRelease {
	return MBRelease{ID: relID(id), Title: title, Country: "XW", Date: date, Status: "Official", Label: "Lowlight Records",
		Media: []MBMedium{{Format: "Digital Media", Tracks: t}}}
}

func cd(id int, title, date string, t []MBTrack) MBRelease {
	return MBRelease{ID: relID(id), Title: title, Country: "GB", Date: date, Status: "Official", Label: "Lowlight Records",
		Media: []MBMedium{{Format: "CD", Tracks: t}}}
}

// Track lists (invented, from the D2Artist reference).
var (
	lowlandTracks = tracks("Static on the Fen", "3:48", "Pylon Song", "4:12", "Low Road Home", "3:31", "Marsh Lights", "5:02",
		"Radio for Nobody", "4:26", "Flood Year", "3:57", "Reedbed", "2:44", "The Long Field", "6:10")
	copperTracks = tracks("Copper Wire", "4:05", "Hymn for the Substation", "3:38", "Telegraph", "4:44", "Small Hours Service", "5:16",
		"Solder", "3:12", "Line Noise", "4:01", "Choir of Insulators", "4:50", "Earth Return", "6:32")
	tideTracks = tracks("Tideline", "3:55", "Salt Ladder", "4:18", "Estuary Hours", "5:07", "Wrack", "3:26",
		"Buoy 62", "4:40", "Slipway", "3:49", "Neap", "4:11", "Tidewater", "7:03")
	glassTracks = tracks("Barometer Falling", "4:22", "Glass Weather", "5:10", "Isobar", "3:47", "Anvil Cloud", "4:58",
		"Fair by Morning", "4:03", "Mackerel Sky", "3:36", "Squall Line", "5:41", "After the Front", "6:48")
	liveTracks = tracks("Tuning Up", "1:52", "Pylon Song (live)", "4:40", "Copper Wire (live)", "4:31", "Estuary Hours (live)", "6:02",
		"Isobar (live)", "4:15", "Glass Weather (live)", "6:20", "Earth Return (live)", "8:05", "The Long Field (encore)", "7:12")
	nightTracks = tracks("Nightswimmer", "4:36", "Phosphor", "3:58", "Cold Shelf", "4:14", "Lamp on the Water", "5:05",
		"Undertone", "3:42", "Breathing Lane", "4:27", "Moon Pool", "5:33", "Shoreward", "6:01")
	// BrightwaterTracks are the 11 tracks of Brightwater's "Brightwater" (2026).
	BrightwaterTracks = tracks("Brightwater", "4:02", "Shingle", "3:41", "Saltglass", "4:11", "Harbour Wall", "5:20",
		"The Low Light", "3:58", "Kelp Forest", "4:47", "Undercurrent", "5:12", "Grey Seal", "3:35", "Lantern Rock", "4:26",
		"Spindrift", "3:09", "Home Water", "6:14")
	mothTracks = tracks("Moth & Lantern", "3:44", "Paper Wings", "4:05", "Porch Light", "3:51", "Night Shift", "4:33",
		"Ember Street", "3:28", "Dusk Bus", "4:17", "Small Flame", "3:59", "Window Glow", "4:40", "Last Bus Home", "5:02",
		"Lantern Out", "4:21")
)

// GlassWeatherTracks are Glass Weather's 8 tracks (the low-confidence test).
var GlassWeatherTracks = glassTracks

// NightswimmerTracks are Nightswimmer's 8 tracks.
var NightswimmerTracks = nightTracks

// MusicCatalog is the fake MusicBrainz catalogue (all invented).
var MusicCatalog = []MBArtist{
	{ID: ArtistMBID(1), Name: "The Northern Arc", Sort: "Northern Arc, The", Type: "Group", Country: "GB", Begin: "2012",
		Aliases: []string{"Northern Arc"}, Genres: []string{"folk", "post-rock"}, Groups: []MBGroup{
			{ID: rgID(101), Title: "Lowland Static", Primary: "Album", Date: "2016-03-04", Bg: "#2E2A25", Fg: "#D9A35F",
				Releases: []MBRelease{digital(10101, "Lowland Static", "2016-03-04", lowlandTracks), cd(10102, "Lowland Static", "2016-03-04", lowlandTracks)}},
			{ID: rgID(102), Title: "Copper Wire Hymns", Primary: "Album", Date: "2018-05-11", Bg: "#5A1F2B", Fg: "#E37B5B",
				Releases: []MBRelease{cd(10201, "Copper Wire Hymns", "2018-05-11", copperTracks), digital(10202, "Copper Wire Hymns", "2018-05-11", copperTracks)}},
			{ID: rgID(103), Title: "Tidewater", Primary: "Album", Date: "2020-06-19", Bg: "#123A44", Fg: "#6FD6C8",
				Releases: []MBRelease{digital(10301, "Tidewater", "2020-06-19", tideTracks), cd(10302, "Tidewater", "2020-06-19", tideTracks),
					{ID: relID(10303), Title: "Tidewater", Country: "GB", Date: "2020-09-04", Status: "Official", Label: "Lowlight Records",
						Media: []MBMedium{{Format: `12" Vinyl`, Tracks: tideTracks}}}}},
			{ID: rgID(104), Title: "Glass Weather", Primary: "Album", Date: "2022-04-08", Bg: "#1D2550", Fg: "#E8B04B",
				Releases: []MBRelease{cd(10401, "Glass Weather", "2022-04-08", glassTracks), digital(10402, "Glass Weather", "2022-04-08", glassTracks),
					{ID: relID(10403), Title: "Glass Weather", Disambiguation: "deluxe edition", Country: "XW", Date: "2023-04-07", Status: "Official",
						Label: "Lowlight Records", Media: []MBMedium{{Format: "Digital Media", Tracks: append(append([]MBTrack{}, glassTracks...),
							MBTrack{"Pressure Drop", "4:09"}, MBTrack{"Barometer Falling (demo)", "3:55"})}}}}},
			{ID: rgID(105), Title: "Live at Pier Hall", Primary: "Album", Date: "2024-02-16", Bg: "#3D2F52", Fg: "#F0B5C2",
				Releases: []MBRelease{digital(10501, "Live at Pier Hall", "2024-02-16", liveTracks),
					{ID: relID(10502), Title: "Live at Pier Hall", Country: "GB", Date: "2024-02-16", Status: "Official", Label: "Lowlight Records",
						Media: []MBMedium{{Format: "CD", Tracks: liveTracks[:4]}, {Format: "CD", Tracks: liveTracks[4:]}}}}},
			{ID: rgID(106), Title: "Nightswimmer", Primary: "Album", Date: "2026-11-25", Bg: "#0F3B3A", Fg: "#C9D27A",
				Releases: []MBRelease{digital(10601, "Nightswimmer", "2026-11-25", nightTracks), cd(10602, "Nightswimmer", "2026-11-25", nightTracks)}},
			{ID: rgID(107), Title: "Pylon Song", Primary: "Single", Date: "2015-11-02",
				Releases: []MBRelease{digital(10701, "Pylon Song", "2015-11-02", lowlandTracks[1:2])}},
			{ID: rgID(108), Title: "Phosphor", Primary: "Single", Date: "2026-10-09", Bg: "#0F3B3A", Fg: "#6FD6C8",
				Releases: []MBRelease{digital(10801, "Phosphor", "2026-10-09", tracks("Phosphor", "3:58", "Phosphor (radio edit)", "3:21"))}},
			{ID: rgID(109), Title: "Early Recordings", Primary: "Album", Secondary: []string{"Compilation"}, Date: "2019-01-25",
				Releases: []MBRelease{digital(10901, "Early Recordings", "2019-01-25", tracks("Fen Demo", "3:11", "Pylon Demo", "4:02"))}},
		}},
	{ID: ArtistMBID(2), Name: "Brightwater", Sort: "Brightwater", Type: "Group", Country: "GB", Begin: "2011", Genres: []string{"folk"},
		Groups: []MBGroup{
			{ID: rgID(201), Title: "Brightwater I", Primary: "Album", Date: "2014-04-01", Bg: "#123A44", Fg: "#ECE7DA",
				Releases: []MBRelease{digital(20101, "Brightwater I", "2014-04-01", BrightwaterTracks[:6])}},
			{ID: rgID(202), Title: "Brightwater II", Primary: "Album", Date: "2016-04-01", Bg: "#1F3A2C", Fg: "#C9D27A",
				Releases: []MBRelease{digital(20201, "Brightwater II", "2016-04-01", BrightwaterTracks[5:])}},
			{ID: rgID(203), Title: "Brightwater", Primary: "Album", Date: "2026-11-20", Bg: "#0F3B3A", Fg: "#6FD6C8",
				Releases: []MBRelease{digital(20301, "Brightwater", "2026-11-20", BrightwaterTracks), cd(20302, "Brightwater", "2026-11-20", BrightwaterTracks)}},
		}},
	{ID: ArtistMBID(3), Name: "Moth & Lantern", Sort: "Moth & Lantern", Type: "Group", Country: "IE", Begin: "2019",
		Aliases: []string{"Moth and Lantern"}, Genres: []string{"indie"}, Groups: []MBGroup{
			{ID: rgID(301), Title: "Moth & Lantern", Primary: "Album", Date: "2026-03-13", Bg: "#2E2A25", Fg: "#D9A35F",
				Releases: []MBRelease{digital(30101, "Moth & Lantern", "2026-03-13", mothTracks)}},
		}},
	{ID: ArtistMBID(99), Name: "The Northern Line Band", Sort: "Northern Line Band, The", Type: "Group", Country: "GB", Disambiguation: "brass band",
		Groups: []MBGroup{}},
	// Item 161: MusicBrainz's special Various Artists. Its real catalogue is
	// enormous, so the fake answers a browse of it with VACatalogSize
	// groups and counts it (VABrowses): StayArrwhile must never read it
	// whole, only look its compilations up one at a time.
	{ID: VariousArtistsMBID, Name: "Various Artists", Sort: "Various Artists", Type: "Other", Disambiguation: "add compilations to this artist",
		Groups: []MBGroup{
			{ID: rgID(901), Title: "Harbour Lights: Songs of the Coast", Primary: "Album", Secondary: []string{"Compilation"}, Date: "2014-06-02",
				Releases: []MBRelease{cd(90101, "Harbour Lights: Songs of the Coast", "2014-06-02", HarbourLightsTracks)}},
			{ID: rgID(902), Title: "Tidal Hits Vol. 7", Primary: "Album", Secondary: []string{"Compilation"}, Date: "2013-11-18",
				Releases: []MBRelease{{ID: relID(90201), Title: "Tidal Hits Vol. 7", Country: "GB", Date: "2013-11-18", Status: "Official", Label: "Lowlight Records",
					Media: []MBMedium{{Format: "CD", Tracks: TidalHitsTracks[:6]}, {Format: "CD", Tracks: TidalHitsTracks[6:]}}}}},
			// Two groups of one title: the track count tells them apart.
			{ID: rgID(903), Title: "Lantern Season (Original Soundtrack)", Primary: "Album", Secondary: []string{"Soundtrack"}, Date: "2021-10-01",
				Releases: []MBRelease{digital(90301, "Lantern Season (Original Soundtrack)", "2021-10-01", LanternSeasonTracks)}},
			{ID: rgID(904), Title: "Lantern Season (Original Soundtrack)", Primary: "Album", Secondary: []string{"Soundtrack"}, Date: "2022-03-04",
				Releases: []MBRelease{digital(90401, "Lantern Season (Original Soundtrack)", "2022-03-04",
					append(append([]MBTrack{}, LanternSeasonTracks...), LanternSeasonTracks...))}},
			// Two groups of one title, count and lengths: nothing tells them
			// apart, so a folder of it is listed, never guessed.
			{ID: rgID(905), Title: "Kitchen Radio 2014", Primary: "Album", Secondary: []string{"Compilation"}, Date: "2014-01-06",
				Releases: []MBRelease{cd(90501, "Kitchen Radio 2014", "2014-01-06", KitchenRadioTracks)}},
			{ID: rgID(906), Title: "Kitchen Radio 2014", Primary: "Album", Secondary: []string{"Compilation"}, Date: "2014-07-07",
				Releases: []MBRelease{cd(90601, "Kitchen Radio 2014", "2014-07-07", KitchenRadioTracks)}},
		}},
}

// VariousArtistsMBID is MusicBrainz's Various Artists (item 161).
const VariousArtistsMBID = "89ad4ac3-39f7-470e-963a-56509c546377"

// VACatalogSize is how many release groups a browse of Various Artists
// says it has: what reading it whole would page through.
const VACatalogSize = 24000

// Compilations (item 161, all invented).
var (
	HarbourLightsTracks = tracks("Shore Road", "3:12", "Gull Weather", "2:58", "The Pier at Noon", "4:05", "Lobster Pots", "3:33",
		"Breakwater Blues", "4:47", "Salt in the Wind", "3:21", "Fog Bell", "2:49", "Low Tide Dance", "3:58", "Beach Huts", "3:05",
		"Last Ferry", "5:14")
	TidalHitsTracks = tracks("Riptide Romance", "3:24", "Coastguard", "3:41", "Paper Boat", "2:55", "Sea Glass Heart", "3:37",
		"Lighthouse Keeper", "4:02", "Harbour Master", "3:16", "Undertow Love", "3:49", "Sandbar", "3:03", "Shell Collector", "3:28",
		"North Sea Radio", "4:11", "Anchor Down", "3:55")
	LanternSeasonTracks = tracks("Main Title", "2:14", "First Frost", "3:02", "The Lamplighter", "2:47", "Market at Dusk", "3:30",
		"Snowfall Waltz", "4:01", "Chase Through the Lanes", "2:36", "Embers", "3:44", "Lantern Parade", "4:20", "End Credits", "5:05")
	KitchenRadioTracks = tracks("Toast", "3:05", "Kettle On", "2:51", "Sunday Roast", "3:40", "Washing Up", "3:12",
		"Radio Static", "2:20", "Back Door", "3:33")
)

// MBRequest is one request the fake answered.
type MBRequest struct {
	At        time.Time
	Path      string
	Query     string
	UserAgent string
	Status    int
}

// MusicBrainz is the fake ws/2 server.
type MusicBrainz struct {
	*httptest.Server
	Catalog []MBArtist
	// MinGap is the spacing the fake enforces (default 1 s, less a 5 ms
	// allowance for scheduling).
	MinGap time.Duration

	mu        sync.Mutex
	requests  []MBRequest
	failNext  int
	lastAt    time.Time
	vaBrowses int
	// removed are artists MusicBrainz no longer has (Remove).
	removed map[string]bool
}

// Remove makes an artist's own page answer 404, as MusicBrainz does for an
// artist merged into another or deleted; Restore brings it back.
func (m *MusicBrainz) Remove(mbid string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.removed == nil {
		m.removed = map[string]bool{}
	}
	m.removed[mbid] = true
}

// Restore undoes Remove.
func (m *MusicBrainz) Restore(mbid string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.removed, mbid)
}

// VABrowses counts the requests that read Various Artists' catalogue
// whole (item 161): a browse of its release groups or releases. It must
// stay 0.
func (m *MusicBrainz) VABrowses() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.vaBrowses
}

// NewMusicBrainz starts the fake.
func NewMusicBrainz(addr ...string) *MusicBrainz {
	m := &MusicBrainz{Catalog: MusicCatalog, MinGap: time.Second - 5*time.Millisecond}
	m.Server = newServer(http.HandlerFunc(m.serve), addr)
	return m
}

// FailNext makes the next n requests answer 503 with Retry-After: 1.
func (m *MusicBrainz) FailNext(n int) {
	m.mu.Lock()
	m.failNext = n
	m.mu.Unlock()
}

// Requests returns the log.
func (m *MusicBrainz) Requests() []MBRequest {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]MBRequest(nil), m.requests...)
}

// Violations counts requests that arrived sooner than MinGap after the
// previous one.
func (m *MusicBrainz) Violations() int {
	rs := m.Requests()
	n := 0
	for i := 1; i < len(rs); i++ {
		if rs[i].At.Sub(rs[i-1].At) < m.MinGap {
			n++
		}
	}
	return n
}

// Reset clears the log.
func (m *MusicBrainz) Reset() {
	m.mu.Lock()
	m.requests = nil
	m.mu.Unlock()
}

func (m *MusicBrainz) serve(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/_fake/requests" {
		// The request counter (not logged itself): how many requests came,
		// how many came sooner than MinGap after the one before, and the
		// smallest gap seen.
		rs := m.Requests()
		minGap := int64(-1)
		for i := 1; i < len(rs); i++ {
			if g := rs[i].At.Sub(rs[i-1].At).Milliseconds(); minGap < 0 || g < minGap {
				minGap = g
			}
		}
		statuses := map[string]int{}
		for _, q := range rs {
			statuses[strconv.Itoa(q.Status)]++
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"requests": len(rs), "violations": m.Violations(), "minGapMs": minGap, "statuses": statuses,
			"vaBrowses": m.VABrowses(),
		})
		return
	}
	now := time.Now()
	m.mu.Lock()
	rec := MBRequest{At: now, Path: r.URL.Path, Query: r.URL.RawQuery, UserAgent: r.Header.Get("User-Agent"), Status: 200}
	tooSoon := !m.lastAt.IsZero() && now.Sub(m.lastAt) < m.MinGap
	m.lastAt = now
	fail := m.failNext > 0
	if fail {
		m.failNext--
	}
	idx := len(m.requests)
	m.requests = append(m.requests, rec)
	m.mu.Unlock()
	setStatus := func(code int) {
		m.mu.Lock()
		m.requests[idx].Status = code
		m.mu.Unlock()
	}
	w.Header().Set("Content-Type", "application/json")
	if !strings.HasPrefix(rec.UserAgent, "StayArrwhile/") || !strings.Contains(rec.UserAgent, "(") {
		setStatus(403)
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"error":"Your requests are being blocked: please send a meaningful User-Agent."}`))
		return
	}
	if tooSoon || fail {
		setStatus(503)
		w.Header().Set("Retry-After", "1")
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte(`{"error":"Your requests are exceeding the allowable rate limit. Please see http://wiki.musicbrainz.org/XMLWebService for more information."}`))
		return
	}
	q := r.URL.Query()
	path := strings.TrimPrefix(r.URL.Path, "/ws/2")
	if (path == "/release-group" || path == "/release") && strings.EqualFold(q.Get("artist"), VariousArtistsMBID) {
		// Item 161: reading Various Artists whole. Counted, and answered as
		// the real one would be: a page of a catalogue far too big to want.
		m.mu.Lock()
		m.vaBrowses++
		m.mu.Unlock()
		kind := strings.TrimPrefix(path, "/")
		var filler []map[string]any
		for i := range 100 {
			filler = append(filler, groupJSON(MBGroup{ID: rgID(1_000_000 + i), Title: fmt.Sprintf("Compilation %d", i+1), Primary: "Album",
				Secondary: []string{"Compilation"}, Date: "2001-01-01"}))
		}
		if kind == "release" {
			filler = nil // a release browse: its count says enough
		}
		off, _ := strconv.Atoi(q.Get("offset")) // a number, as MusicBrainz sends it (the fake sent the query's string)
		_ = json.NewEncoder(w).Encode(map[string]any{kind + "-count": VACatalogSize, kind + "-offset": off, kind + "s": filler})
		return
	}
	switch {
	case path == "/release-group" && q.Get("query") != "":
		m.searchGroups(w, q.Get("query"))
	case path == "/artist" && q.Get("query") != "":
		m.searchArtists(w, q.Get("query"))
	case strings.HasPrefix(path, "/artist/"):
		id := strings.TrimPrefix(path, "/artist/")
		m.mu.Lock()
		removed := m.removed[id]
		m.mu.Unlock()
		a := m.artist(id)
		if a == nil || removed {
			setStatus(404)
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"error":"Not Found"}`))
			return
		}
		_ = json.NewEncoder(w).Encode(artistJSON(*a, 0))
	case path == "/release-group" && q.Get("artist") != "":
		a := m.artist(q.Get("artist"))
		var groups []map[string]any
		if a != nil {
			for _, g := range a.Groups {
				groups = append(groups, groupJSON(g))
			}
		}
		page(w, "release-group", groups, q)
	case path == "/release":
		var rels []map[string]any
		for _, a := range m.Catalog {
			for _, g := range a.Groups {
				if (q.Get("artist") != "" && a.ID != q.Get("artist")) || (q.Get("release-group") != "" && g.ID != q.Get("release-group")) {
					continue
				}
				if q.Get("artist") == "" && q.Get("release-group") == "" {
					continue
				}
				for _, rel := range g.Releases {
					rels = append(rels, releaseJSON(g, rel))
				}
			}
		}
		if strings.Contains(q.Get("inc"), "recordings") {
			pageTracks(w, rels, q)
			return
		}
		page(w, "release", rels, q)
	default:
		setStatus(400)
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":"Invalid request"}`))
	}
}

func page(w http.ResponseWriter, kind string, items []map[string]any, q map[string][]string) {
	off, _ := strconv.Atoi(firstOf(q["offset"]))
	lim, _ := strconv.Atoi(firstOf(q["limit"]))
	if lim <= 0 || lim > 100 {
		lim = 25
	}
	total := len(items)
	if off > total {
		off = total
	}
	end := min(off+lim, total)
	if items == nil {
		items = []map[string]any{}
	}
	_ = json.NewEncoder(w).Encode(map[string]any{kind + "-count": total, kind + "-offset": off, kind + "s": items[off:end]})
}

// pageTracks is page for a release browse with track lists: as the real
// one (limit_releases_by_tracks, WS_TRACK_LIMIT 500), a page holds no more
// than 500 tracks, so it can hold fewer releases than asked for (audit
// C1-5).
func pageTracks(w http.ResponseWriter, items []map[string]any, q map[string][]string) {
	off, _ := strconv.Atoi(firstOf(q["offset"]))
	lim, _ := strconv.Atoi(firstOf(q["limit"]))
	if lim <= 0 || lim > 100 {
		lim = 25
	}
	total := len(items)
	if off > total {
		off = total
	}
	out := []map[string]any{}
	tracks := 0
	for _, it := range items[off:min(off+lim, total)] {
		n := 0
		for _, md := range it["media"].([]map[string]any) {
			n += md["track-count"].(int)
		}
		if len(out) > 0 && tracks+n > 500 {
			break
		}
		tracks += n
		out = append(out, it)
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"release-count": total, "release-offset": off, "releases": out})
}

func firstOf(v []string) string {
	if len(v) == 0 {
		return ""
	}
	return v[0]
}

func (m *MusicBrainz) artist(id string) *MBArtist {
	for i := range m.Catalog {
		if m.Catalog[i].ID == id {
			return &m.Catalog[i]
		}
	}
	return nil
}

func (m *MusicBrainz) searchArtists(w http.ResponseWriter, query string) {
	term := strings.ToLower(query)
	term = strings.TrimPrefix(term, "artist:")
	term = strings.Trim(term, `"`)
	term = strings.ReplaceAll(term, `\"`, `"`)
	type hit struct {
		a     MBArtist
		score int
	}
	var hits []hit
	for _, a := range m.Catalog {
		name := strings.ToLower(a.Name)
		score := 0
		switch {
		case name == term || strings.TrimPrefix(name, "the ") == strings.TrimPrefix(term, "the "):
			score = 100
		case strings.Contains(name, term):
			score = 90
		default:
			for _, f := range strings.Fields(term) {
				if f != "the" && strings.Contains(name, f) {
					score = 60
				}
			}
		}
		if score > 0 {
			hits = append(hits, hit{a, score})
		}
	}
	sort.SliceStable(hits, func(i, j int) bool { return hits[i].score > hits[j].score })
	out := []map[string]any{}
	for _, h := range hits {
		out = append(out, artistJSON(h.a, h.score))
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"created": "2026-11-20T10:58:00.000Z", "count": len(out), "offset": 0, "artists": out})
}

// searchQuery reads `releasegroup:"Title" AND arid:<mbid>`, as the client
// sends it.
var searchQuery = regexp.MustCompile(`^releasegroup:"((?:[^"\\]|\\.)*)"(?:\s+AND\s+arid:([0-9a-f-]+))?$`)

// searchGroups is MusicBrainz's release-group search: the groups titled
// so (exactly first, then containing it), of the artist when arid names one.
func (m *MusicBrainz) searchGroups(w http.ResponseWriter, query string) {
	sm := searchQuery.FindStringSubmatch(strings.TrimSpace(query))
	out := []map[string]any{}
	if sm != nil {
		term := strings.ToLower(strings.NewReplacer(`\"`, `"`, `\\`, `\`).Replace(sm[1]))
		type hit struct {
			g     MBGroup
			score int
		}
		var hits []hit
		for _, a := range m.Catalog {
			if sm[2] != "" && !strings.EqualFold(a.ID, sm[2]) {
				continue
			}
			for _, g := range a.Groups {
				switch title := strings.ToLower(g.Title); {
				case title == term:
					hits = append(hits, hit{g, 100})
				case strings.Contains(title, term):
					hits = append(hits, hit{g, 80})
				}
			}
		}
		sort.SliceStable(hits, func(i, j int) bool { return hits[i].score > hits[j].score })
		for _, h := range hits {
			j := groupJSON(h.g)
			j["score"] = h.score
			out = append(out, j)
		}
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"created": "2026-11-20T10:58:00.000Z", "count": len(out), "offset": 0, "release-groups": out})
}

func artistJSON(a MBArtist, score int) map[string]any {
	aliases := []map[string]any{}
	for _, al := range a.Aliases {
		aliases = append(aliases, map[string]any{"name": al, "sort-name": al, "type": "Artist name", "primary": nil})
	}
	genres := []map[string]any{}
	for i, g := range a.Genres {
		genres = append(genres, map[string]any{"name": g, "count": 5 - i, "id": fmt.Sprintf("g-%d", i)})
	}
	out := map[string]any{"id": a.ID, "name": a.Name, "sort-name": a.Sort, "type": a.Type, "country": a.Country,
		"disambiguation": a.Disambiguation, "life-span": map[string]any{"begin": a.Begin, "end": nil, "ended": false},
		"aliases": aliases, "genres": genres}
	if score > 0 {
		out["score"] = score
	}
	return out
}

func groupJSON(g MBGroup) map[string]any {
	sec := g.Secondary
	if sec == nil {
		sec = []string{}
	}
	return map[string]any{"id": g.ID, "title": g.Title, "primary-type": g.Primary, "secondary-types": sec,
		"first-release-date": g.Date, "disambiguation": ""}
}

// recordingID is a track's recording: the same in every edition of its
// release group, wherever the edition places it, as in MusicBrainz, where a
// recording keeps its id when a release is renumbered or another edition
// splits it over other discs (audit R4-2, R4-3).
func recordingID(group, title string) string {
	h := fnv.New64a()
	_, _ = h.Write([]byte(group + "|" + title))
	return fmt.Sprintf("00000000-0000-4000-c000-%012d", h.Sum64()%1_000_000_000_000)
}

func releaseJSON(g MBGroup, rel MBRelease) map[string]any {
	media := []map[string]any{}
	n := 0
	for i, md := range rel.Media {
		ts := []map[string]any{}
		for j, t := range md.Tracks {
			n++
			relNum, _ := strconv.Atoi(rel.ID[24:])
			tid := fmt.Sprintf("00000000-0000-4000-b000-%012d", relNum*10000+(i+1)*100+j+1)
			ts = append(ts, map[string]any{"id": tid, "position": j + 1, "number": strconv.Itoa(j + 1), "title": t.Title,
				"length": t.TrackMs(), "recording": map[string]any{"id": recordingID(g.ID, t.Title), "title": t.Title, "length": t.TrackMs()}})
		}
		media = append(media, map[string]any{"position": i + 1, "format": md.Format, "track-count": len(md.Tracks), "tracks": ts})
	}
	return map[string]any{"id": rel.ID, "title": rel.Title, "status": rel.Status, "date": rel.Date, "country": rel.Country,
		"disambiguation": rel.Disambiguation, "release-group": groupJSON(g),
		"label-info": []map[string]any{{"catalog-number": "LOW" + rel.ID[30:], "label": map[string]any{"name": rel.Label}}},
		"media":      media}
}

// CoverArt is the fake Cover Art Archive.
type CoverArt struct {
	*httptest.Server
	Catalog []MBArtist
	mu      sync.Mutex
	count   int
	cache   map[string][]byte
}

// NewCoverArt starts the fake archive.
func NewCoverArt(addr ...string) *CoverArt {
	c := &CoverArt{Catalog: MusicCatalog, cache: map[string][]byte{}}
	c.Server = newServer(http.HandlerFunc(c.serve), addr)
	return c
}

// Count is how many covers it served.
func (c *CoverArt) Count() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.count
}

func (c *CoverArt) serve(w http.ResponseWriter, r *http.Request) {
	// /release-group/{mbid}/front-250
	parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	if len(parts) != 3 || parts[0] != "release-group" || !strings.HasPrefix(parts[2], "front") {
		http.NotFound(w, r)
		return
	}
	var g *MBGroup
	for i := range c.Catalog {
		for j := range c.Catalog[i].Groups {
			if c.Catalog[i].Groups[j].ID == parts[1] {
				g = &c.Catalog[i].Groups[j]
			}
		}
	}
	if g == nil || g.Bg == "" {
		http.NotFound(w, r)
		return
	}
	size := 250
	if parts[2] == "front-500" {
		size = 500
	}
	key := g.ID + strconv.Itoa(size)
	c.mu.Lock()
	b, ok := c.cache[key]
	c.count++
	c.mu.Unlock()
	if !ok {
		b = coverPNG(size, hexColor(g.Bg), hexColor(g.Fg), len(g.Title))
		c.mu.Lock()
		c.cache[key] = b
		c.mu.Unlock()
	}
	w.Header().Set("Content-Type", "image/png")
	_, _ = w.Write(b)
}

func hexColor(h string) color.RGBA {
	h = strings.TrimPrefix(h, "#")
	v, _ := strconv.ParseUint(h, 16, 32)
	return color.RGBA{uint8(v >> 16), uint8(v >> 8), uint8(v), 255}
}

// coverPNG draws placeholder geometry like the mockups: a field and a disc.
func coverPNG(size int, bg, fg color.RGBA, seed int) []byte {
	img := image.NewRGBA(image.Rect(0, 0, size, size))
	cx, cy := size*(30+seed%40)/100, size*(25+seed%30)/100
	rad := size * (22 + seed%15) / 100
	horizon := size * 62 / 100
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			c := bg
			dx, dy := x-cx, y-cy
			if dx*dx+dy*dy <= rad*rad {
				c = fg
			}
			if y > horizon {
				c = color.RGBA{bg.R / 2, bg.G / 2, bg.B / 2, 255}
			}
			img.SetRGBA(x, y, c)
		}
	}
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return buf.Bytes()
}
