package library

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"path"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/clock"
	"github.com/stayarrwhile/stayarrwhile/internal/db"
	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/decision"
	"github.com/stayarrwhile/stayarrwhile/internal/events"
	"github.com/stayarrwhile/stayarrwhile/internal/itemlock"
	"github.com/stayarrwhile/stayarrwhile/internal/metadata/coverart"
	"github.com/stayarrwhile/stayarrwhile/internal/metadata/musicbrainz"
	"github.com/stayarrwhile/stayarrwhile/internal/naming"
	"github.com/stayarrwhile/stayarrwhile/internal/parser"
	"github.com/stayarrwhile/stayarrwhile/internal/quality"
	"github.com/stayarrwhile/stayarrwhile/internal/settings"
)

// Music manages artists, albums (MusicBrainz release groups), their
// releases and tracks (phase 8).
type Music struct {
	DB       *db.DB
	Clock    clock.Clock
	MB       *musicbrainz.Client
	Covers   *coverart.Cache
	Settings *settings.Store
	Profiles *Profiles
	Bus      *events.Bus
	Log      *slog.Logger
	// Zone is the household's time zone: albums count as released from
	// midnight there (nil = Local).
	Zone *time.Location
	// TakeInFolder records the audio files already in an artist's folder
	// against the albums they are, where they are, and says how many it
	// recorded (item 148; Found on disk's linker). nil takes in nothing.
	TakeInFolder func(ctx context.Context, ar dbgen.Artist) int
	// Items is the app's one turn per title (item 157 D-9); a removal
	// takes it (Removing, item 156 M-3).
	Items *itemlock.Locks

	fetchMu  sync.Mutex
	fetching map[int64]FetchState // refreshes running now, by artist
}

func (m *Music) zone() *time.Location {
	if m.Zone != nil {
		return m.Zone
	}
	return time.Local
}

// EventMusicChanged is published when an artist's albums, tracks or
// covers change (the artist page refreshes).
const EventMusicChanged = "music.changed"

// ArtistLookup is an artist found on MusicBrainz (or already in the library).
type ArtistLookup struct {
	MBID           string   `json:"mbid"`
	Name           string   `json:"name"`
	SortName       string   `json:"sortName"`
	Type           string   `json:"type"`
	Country        string   `json:"country"`
	Disambiguation string   `json:"disambiguation"`
	Begin          string   `json:"begin"`
	Genres         []string `json:"genres"`
	Score          int      `json:"score"`
	ArtistID       int64    `json:"artistId,omitempty"`
}

func lookupFrom(a musicbrainz.Artist) ArtistLookup {
	g := []string{}
	for _, t := range a.Genres {
		g = append(g, t.Name)
	}
	if len(g) == 0 {
		for _, t := range a.Tags {
			g = append(g, t.Name)
		}
	}
	if len(g) > 3 {
		g = g[:3]
	}
	return ArtistLookup{MBID: a.ID, Name: a.Name, SortName: a.SortName, Type: a.Type, Country: a.Country,
		Disambiguation: a.Disambiguation, Begin: a.LifeSpan.Begin, Genres: g, Score: a.Score}
}

// Lookup searches MusicBrainz by name, or by MBID ("mbid:…" or a bare id).
func (m *Music) Lookup(ctx context.Context, term string) ([]ArtistLookup, error) {
	term = strings.TrimSpace(term)
	if term == "" {
		return []ArtistLookup{}, nil
	}
	var found []musicbrainz.Artist
	id := strings.TrimSpace(strings.TrimPrefix(strings.ToLower(term), "mbid:"))
	if musicbrainz.ValidMBID(id) {
		a, err := m.MB.Artist(ctx, id)
		if errors.Is(err, musicbrainz.ErrNotFound) {
			return []ArtistLookup{}, nil
		}
		if err != nil {
			return nil, err
		}
		found = []musicbrainz.Artist{*a}
	} else {
		r, err := m.MB.SearchArtists(ctx, term, 10)
		if err != nil {
			return nil, err
		}
		found = r
	}
	ids, err := m.DB.Q.ListArtistMBIDs(ctx)
	if err != nil {
		return nil, fmt.Errorf("list library artists: %w", err)
	}
	have := map[string]int64{}
	for _, r := range ids {
		have[r.Mbid] = r.ID
	}
	out := make([]ArtistLookup, 0, len(found))
	for _, a := range found {
		l := lookupFrom(a)
		l.ArtistID = have[a.ID]
		out = append(out, l)
	}
	return out, nil
}

// AddArtist is a request to add an artist.
type AddArtist struct {
	MBID              string
	ProfileID         int64
	MetadataProfileID int64
	RootFolderID      int64
	Monitored         bool
	// Monitor: all | future | missing | none ("" = all).
	Monitor    string
	MonitorNew string // all | none ("" = all)
	// Path overrides the folder (the *arr import keeps the old one).
	Path string
	// Known, when it names the artist, adds them at once from the search
	// result; the refresh job brings the rest (field notes item 6).
	Known *KnownArtist
}

// KnownArtist is what a MusicBrainz search result already says.
type KnownArtist struct {
	Name, SortName, Type, Country, Disambiguation string
}

// MonitorOptions for albums when an artist is added.
var AlbumMonitorOptions = []string{"all", "future", "missing", "none"}

func (m *Music) musicRoot(ctx context.Context, id int64) (dbgen.RootFolder, error) {
	roots, err := m.DB.Q.ListRootFolders(ctx)
	if err != nil {
		return dbgen.RootFolder{}, fmt.Errorf("list root folders: %w", err)
	}
	var music []dbgen.RootFolder
	for _, r := range roots {
		if r.Kind == "music" {
			music = append(music, r)
		}
	}
	if id == 0 {
		if len(music) == 0 {
			return dbgen.RootFolder{}, &Problem{Status: 422, Title: "No music folder", Detail: "There's no root folder for music yet.", Fix: "Add one under Settings · Media management.", Field: "rootFolderId"}
		}
		return music[0], nil
	}
	for _, r := range music {
		if r.ID == id {
			return r, nil
		}
	}
	return dbgen.RootFolder{}, &Problem{Status: 422, Title: "Unknown root folder", Detail: "That root folder doesn't exist or isn't for music.", Fix: "Pick a music root folder.", Field: "rootFolderId"}
}

// ArtistFolder renders the artist's folder name from the music pattern.
func ArtistFolder(pattern, artist string, colon string) string {
	segs := strings.Split(pattern, "/")
	if len(segs) > 1 {
		if f := naming.RenderPath(segs[0], TrackValues(TrackNaming{Artist: artist}), naming.PathOptions{Colon: colon}); f != "" {
			return f
		}
	}
	return naming.CleanSegment(artist, colon)
}

func (m *Music) defaultProfile(ctx context.Context, root dbgen.RootFolder) (int64, error) {
	if root.DefaultProfileID != nil {
		if pr, err := m.Profiles.Get(ctx, *root.DefaultProfileID); err == nil && pr.Kind == "music" {
			return int64(pr.ID), nil
		}
	}
	ps, err := m.Profiles.MusicProfiles(ctx)
	if err != nil || len(ps) == 0 {
		return 0, problem(422, "No music profile", "There's no music quality profile to use.", "Create one under Profiles · Music.")
	}
	for _, p := range ps {
		if p.Name == decision.ProfileLossless {
			return int64(p.ID), nil
		}
	}
	return int64(ps[0].ID), nil
}

// Add fetches an artist and their release groups from MusicBrainz and adds
// the albums the metadata profile includes. Releases, tracks and covers
// come with Refresh (the caller queues it).
func (m *Music) Add(ctx context.Context, in AddArtist) (dbgen.Artist, error) {
	in.MBID = strings.ToLower(strings.TrimSpace(in.MBID))
	if !musicbrainz.ValidMBID(in.MBID) {
		return dbgen.Artist{}, &Problem{Status: 422, Title: "Not a MusicBrainz id", Detail: fmt.Sprintf("%q isn't a MusicBrainz artist id.", in.MBID), Fix: "Search by name and pick the artist.", Field: "mbid"}
	}
	if musicbrainz.IsVariousArtists(in.MBID, "") {
		return dbgen.Artist{}, errVariousArtists
	}
	if _, err := m.DB.Q.GetArtistByMBID(ctx, in.MBID); err == nil {
		return dbgen.Artist{}, problem(409, "Already in the library", "This artist is already in your library.", "Open them from Music instead.")
	}
	if in.Monitor == "" {
		in.Monitor = "all"
	}
	if in.MonitorNew == "" {
		in.MonitorNew = "all"
	}
	if !slices.Contains(AlbumMonitorOptions, in.Monitor) {
		return dbgen.Artist{}, &Problem{Status: 422, Title: "Unknown monitoring option", Detail: "Monitor must be all, future, missing or none.", Fix: "Pick one of the listed options.", Field: "monitor"}
	}
	if in.MonitorNew != "all" && in.MonitorNew != "none" {
		return dbgen.Artist{}, &Problem{Status: 422, Title: "Unknown option", Detail: "New albums are either all monitored or none.", Fix: "Pick all or none.", Field: "monitorNew"}
	}
	root, err := m.musicRoot(ctx, in.RootFolderID)
	if err != nil {
		return dbgen.Artist{}, err
	}
	if in.ProfileID == 0 {
		if in.ProfileID, err = m.defaultProfile(ctx, root); err != nil {
			return dbgen.Artist{}, err
		}
	}
	if pr, err := m.Profiles.Get(ctx, in.ProfileID); err != nil || pr.Kind != "music" {
		return dbgen.Artist{}, &Problem{Status: 422, Title: "Unknown profile", Detail: "That isn't a music quality profile.", Fix: "Pick a profile from the music list.", Field: "profileId"}
	}
	if in.MetadataProfileID == 0 {
		if in.MetadataProfileID, err = m.Profiles.DefaultMetadataProfileID(ctx); err != nil {
			return dbgen.Artist{}, err
		}
	}
	meta, err := m.Profiles.MetadataProfile(ctx, in.MetadataProfileID)
	if err != nil {
		return dbgen.Artist{}, &Problem{Status: 422, Title: "Unknown metadata profile", Detail: "That metadata profile doesn't exist.", Fix: "Pick one from the list.", Field: "metadataProfileId"}
	}
	if in.Known != nil && strings.TrimSpace(in.Known.Name) != "" {
		return m.addKnown(ctx, in, root)
	}
	a, err := m.MB.Artist(ctx, in.MBID)
	if errors.Is(err, musicbrainz.ErrNotFound) {
		return dbgen.Artist{}, problem(404, "Not on MusicBrainz", "MusicBrainz has no artist with that id.", "Search by name instead.")
	}
	if err != nil {
		return dbgen.Artist{}, &Problem{Status: 502, Title: "MusicBrainz didn't answer", Detail: err.Error(), Fix: "Try again in a minute; check the MusicBrainz server in Settings · General if it keeps failing."}
	}
	groups, err := m.MB.ReleaseGroups(ctx, in.MBID)
	if err != nil {
		return dbgen.Artist{}, &Problem{Status: 502, Title: "MusicBrainz didn't answer", Detail: err.Error(), Fix: "Try again in a minute."}
	}
	mm, _ := m.Settings.MediaManagement(ctx)
	full := in.Path
	if full == "" {
		full = path.Join(strings.ReplaceAll(root.Path, `\`, "/"), ArtistFolder(mm.TrackPattern(), a.Name, mm.ColonReplacement))
	}
	now := m.Clock.Now().UnixMilli()
	rootID := root.ID
	genres, alts := artistExtras(a)
	ar, err := m.DB.Q.CreateArtist(ctx, dbgen.CreateArtistParams{
		Mbid: a.ID, Name: a.Name, SortName: sortName(a), CleanName: parser.CleanTitle(a.Name), Disambiguation: a.Disambiguation,
		ArtistType: a.Type, Country: a.Country, Overview: overviewFor(a), GenresJson: genres, AltNamesJson: alts, Ended: b2i(a.LifeSpan.Ended),
		Monitored: b2i(in.Monitored), MonitorNew: in.MonitorNew, ProfileID: in.ProfileID, MetadataProfileID: in.MetadataProfileID,
		RootFolderID: &rootID, Path: full, AddedAt: now, RefreshedAt: now,
	})
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			return dbgen.Artist{}, problem(409, "Already in the library", "An artist with this id or folder already exists.", "Open them from Music instead.")
		}
		return dbgen.Artist{}, fmt.Errorf("add artist: %w", err)
	}
	added := 0
	today := m.today()
	for _, g := range groups {
		if !TypesMatch(meta.Types, g.PrimaryType, g.SecondaryTypes) {
			continue
		}
		mon := in.Monitored
		at := m.releaseAt(g.FirstReleaseDate)
		switch in.Monitor {
		case "none":
			mon = false
		case "future":
			// An album with no date is taken for released, not upcoming
			// (audit R4-7): mostly an old one MusicBrainz lacks a date for.
			mon = mon && at != 0 && at >= today.UnixMilli()
		}
		if _, err := m.createAlbum(ctx, ar.ID, g, mon); err != nil {
			// Never leave a half-added artist, with some albums and no
			// refresh to follow (audit D1-4).
			if derr := m.DB.Q.DeleteArtist(ctx, ar.ID); derr != nil {
				m.Log.Warn("take back a half-added artist", "artist_id", ar.ID, "err", derr)
			}
			return dbgen.Artist{}, fmt.Errorf("add artist %s: album %s: %w", ar.Name, g.Title, err)
		}
		added++
	}
	m.Log.Info("artist added", "artist_id", ar.ID, "name", ar.Name, "mbid", ar.Mbid, "albums", added, "metadata_profile", meta.Name)
	m.Bus.Publish(EventItemAdded, events.Everyone, ItemEvent{Kind: "artist", ID: ar.ID, Title: ar.Name})
	return ar, nil
}

// addKnown adds an artist at once from what the search result already
// said (name, type, country), without waiting for MusicBrainz: its albums,
// details, track lists and covers come with the refresh job, which applies
// in.Monitor to the albums it creates (RefreshOptions.FirstMonitor). The
// call used to wait for every page of release groups, at one request a
// second, with nothing on screen (field notes item 6).
func (m *Music) addKnown(ctx context.Context, in AddArtist, root dbgen.RootFolder) (dbgen.Artist, error) {
	k := in.Known
	name := strings.TrimSpace(k.Name)
	a := &musicbrainz.Artist{ID: in.MBID, Name: name, SortName: strings.TrimSpace(k.SortName), Type: k.Type, Country: k.Country, Disambiguation: k.Disambiguation}
	mm, _ := m.Settings.MediaManagement(ctx)
	full := in.Path
	if full == "" {
		full = path.Join(strings.ReplaceAll(root.Path, `\`, "/"), ArtistFolder(mm.TrackPattern(), name, mm.ColonReplacement))
	}
	rootID := root.ID
	ar, err := m.DB.Q.CreateArtist(ctx, dbgen.CreateArtistParams{
		Mbid: a.ID, Name: name, SortName: sortName(a), CleanName: parser.CleanTitle(name), Disambiguation: a.Disambiguation,
		ArtistType: a.Type, Country: a.Country, Overview: overviewFor(a), GenresJson: "[]", AltNamesJson: "[]",
		Monitored: b2i(in.Monitored), MonitorNew: in.MonitorNew, ProfileID: in.ProfileID, MetadataProfileID: in.MetadataProfileID,
		RootFolderID: &rootID, Path: full, AddedAt: m.Clock.Now().UnixMilli(),
	})
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			return dbgen.Artist{}, problem(409, "Already in the library", "An artist with this id or folder already exists.", "Open them from Music instead.")
		}
		return dbgen.Artist{}, fmt.Errorf("add artist: %w", err)
	}
	// The albums come with a refresh: whichever refresh first creates them
	// applies the add's monitoring choice, not only the add's own job,
	// which can fail when MusicBrainz is busy (audit R4-1).
	if in.Monitor != "" {
		if err := m.DB.Q.SetArtistFirstMonitor(ctx, dbgen.SetArtistFirstMonitorParams{ID: ar.ID, FirstMonitor: in.Monitor}); err != nil {
			return ar, fmt.Errorf("add artist: %w", err)
		}
		ar.FirstMonitor = in.Monitor
	}
	m.setFetching(ar.ID, &FetchState{Step: "artist", Message: "Waiting to read " + name + " from MusicBrainz"})
	m.Log.Info("artist added; albums follow from MusicBrainz", "artist_id", ar.ID, "name", ar.Name, "mbid", ar.Mbid)
	m.Bus.Publish(EventItemAdded, events.Everyone, ItemEvent{Kind: "artist", ID: ar.ID, Title: ar.Name})
	return ar, nil
}

func sortName(a *musicbrainz.Artist) string {
	if a.SortName != "" {
		return a.SortName
	}
	return SortTitle(a.Name)
}

func overviewFor(a *musicbrainz.Artist) string {
	var parts []string
	if a.Type != "" {
		parts = append(parts, a.Type)
	}
	if a.Country != "" {
		parts = append(parts, "from "+a.Country)
	}
	if a.LifeSpan.Begin != "" {
		parts = append(parts, "since "+a.LifeSpan.Begin[:min(4, len(a.LifeSpan.Begin))])
	}
	if a.Disambiguation != "" {
		parts = append(parts, "("+a.Disambiguation+")")
	}
	return strings.Join(parts, " ")
}

func artistExtras(a *musicbrainz.Artist) (genres, alts string) {
	g := []string{}
	for _, t := range a.Genres {
		g = append(g, t.Name)
	}
	al := []string{}
	seen := map[string]bool{parser.CleanTitle(a.Name): true}
	add := func(n string) {
		if k := parser.CleanTitle(n); k != "" && !seen[k] {
			seen[k] = true
			al = append(al, n)
		}
	}
	for _, x := range a.Aliases {
		add(x.Name)
	}
	// "&" and "and" spell the same name; scene names drop "The".
	add(strings.ReplaceAll(a.Name, "&", "and"))
	gb, _ := json.Marshal(g)
	ab, _ := json.Marshal(al)
	return string(gb), string(ab)
}

// today is the start of the household's current day.
func (m *Music) today() time.Time {
	n := m.Clock.Now().In(m.zone())
	return time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, m.zone())
}

// releaseAt is the start of a release date's day in the household zone
// (0 when unknown; a year alone counts from 1 January).
func (m *Music) releaseAt(date string) int64 {
	if date == "" {
		return 0
	}
	for _, layout := range []string{"2006-01-02", "2006-01", "2006"} {
		if t, err := time.ParseInLocation(layout, date, m.zone()); err == nil {
			return t.UnixMilli()
		}
	}
	return 0
}

func yearOf(date string) int64 {
	if len(date) >= 4 {
		y, _ := strconv.Atoi(date[:4])
		return int64(y)
	}
	return 0
}

// ReleaseYears are the years an album's stored editions came out, each once.
func ReleaseYears(rs []dbgen.AlbumRelease) []int {
	var out []int
	for _, r := range rs {
		if y := int(yearOf(r.Date)); y != 0 && !slices.Contains(out, y) {
			out = append(out, y)
		}
	}
	return out
}

func (m *Music) createAlbum(ctx context.Context, artistID int64, g musicbrainz.ReleaseGroup, monitored bool) (dbgen.Album, error) {
	sec := g.SecondaryTypes
	if sec == nil {
		sec = []string{}
	}
	sj, _ := json.Marshal(lowerAll(sec))
	al, err := m.DB.Q.CreateAlbum(ctx, dbgen.CreateAlbumParams{
		ArtistID: artistID, Mbid: g.ID, Title: g.Title, CleanTitle: parser.CleanTitle(g.Title), Disambiguation: g.Disambiguation,
		PrimaryType: strings.ToLower(orDefault(g.PrimaryType, "album")), SecondaryTypesJson: string(sj), ReleaseDate: g.FirstReleaseDate,
		ReleaseAt: m.releaseAt(g.FirstReleaseDate), Year: yearOf(g.FirstReleaseDate), Monitored: b2i(monitored), AddedAt: m.Clock.Now().UnixMilli(),
	})
	if err != nil {
		return al, fmt.Errorf("add album %s: %w", g.Title, err)
	}
	return al, nil
}

func lowerAll(s []string) []string {
	out := make([]string, len(s))
	for i, x := range s {
		out[i] = strings.ToLower(x)
	}
	return out
}

func orDefault(s, def string) string {
	if s == "" {
		return def
	}
	return s
}

// RefreshResult says what a refresh changed.
type RefreshResult struct {
	Albums      int `json:"albums"`
	NewAlbums   int `json:"newAlbums"`
	Releases    int `json:"releases"`
	Tracks      int `json:"tracks"`
	Covers      int `json:"covers"`
	CoverMissed int `json:"coverMissed"`
}

// RefreshOptions tune one refresh.
type RefreshOptions struct {
	// FirstMonitor applies the monitoring chosen when the artist was added
	// (all | future | missing | none) to the albums this refresh creates:
	// an artist added at once from a search result gets its albums here, not
	// in Add (field notes item 6). "" uses the artist's monitor_new.
	FirstMonitor string
	// Progress hears each step in words (the job's progress).
	Progress func(frac float64, msg string)
}

// FetchState is how far a refresh has got, for the artist page.
type FetchState struct {
	Step    string `json:"step"` // artist | albums | tracks | covers
	Done    int    `json:"done"`
	Total   int    `json:"total"`
	Message string `json:"message"`
}

func (m *Music) setFetching(id int64, st *FetchState) {
	m.fetchMu.Lock()
	defer m.fetchMu.Unlock()
	if m.fetching == nil {
		m.fetching = map[int64]FetchState{}
	}
	if st == nil {
		delete(m.fetching, id)
		return
	}
	m.fetching[id] = *st
}

// Fetching returns how far a running refresh of the artist has got.
func (m *Music) Fetching(id int64) (FetchState, bool) {
	m.fetchMu.Lock()
	defer m.fetchMu.Unlock()
	st, ok := m.fetching[id]
	return st, ok
}

// Refresh brings an artist in line with MusicBrainz: details, new release
// groups (per the metadata profile and monitor_new), every album's
// releases and tracks, the chosen release, and covers. Albums MusicBrainz
// dropped are kept (they may have files).
func (m *Music) Refresh(ctx context.Context, artistID int64) (RefreshResult, error) {
	return m.RefreshWith(ctx, artistID, RefreshOptions{})
}

// RefreshWith is Refresh with options. Albums appear page by page as
// MusicBrainz answers, and the artist page shows each step.
func (m *Music) RefreshWith(ctx context.Context, artistID int64, o RefreshOptions) (RefreshResult, error) {
	var res RefreshResult
	ar, err := m.DB.Q.GetArtist(ctx, artistID)
	if err != nil {
		return res, notFound(err)
	}
	step := func(st FetchState, frac float64) {
		m.setFetching(ar.ID, &st)
		if o.Progress != nil {
			o.Progress(frac, st.Message)
		}
	}
	defer m.setFetching(ar.ID, nil)
	step(FetchState{Step: "artist", Message: "Reading " + ar.Name + " from MusicBrainz (it allows one request a second)"}, 0.05)
	a, err := m.MB.Artist(ctx, ar.Mbid)
	if err != nil {
		return res, fmt.Errorf("artist %s from MusicBrainz: %w", ar.Name, err)
	}
	genres, alts := artistExtras(a)
	if err := m.DB.Q.UpdateArtistMetadata(ctx, dbgen.UpdateArtistMetadataParams{ID: ar.ID, Name: a.Name, SortName: sortName(a),
		CleanName: parser.CleanTitle(a.Name), Disambiguation: a.Disambiguation, ArtistType: a.Type, Country: a.Country, Overview: overviewFor(a),
		GenresJson: genres, AltNamesJson: alts, Ended: b2i(a.LifeSpan.Ended), RefreshedAt: m.Clock.Now().UnixMilli()}); err != nil {
		return res, fmt.Errorf("update artist: %w", err)
	}
	meta, err := m.Profiles.MetadataProfile(ctx, ar.MetadataProfileID)
	if err != nil {
		return res, err
	}
	albums, err := m.DB.Q.ListAlbumsForArtist(ctx, ar.ID)
	if err != nil {
		return res, err
	}
	byMBID := map[string]dbgen.Album{}
	for _, al := range albums {
		byMBID[al.Mbid] = al
	}
	today := m.today()
	first := o.FirstMonitor
	if first == "" {
		first = ar.FirstMonitor // the add's choice, until its albums exist
	}
	monitoredNew := func(g musicbrainz.ReleaseGroup) bool {
		if first == "" {
			return ar.Monitored != 0 && ar.MonitorNew == "all"
		}
		mon := ar.Monitored != 0
		switch first {
		case "none":
			mon = false
		case "future":
			at := m.releaseAt(g.FirstReleaseDate)
			// An album with no date is taken for released, not upcoming
			// (audit R4-7): mostly an old one MusicBrainz lacks a date for.
			mon = mon && at != 0 && at >= today.UnixMilli()
		}
		return mon
	}
	if musicbrainz.IsVariousArtists(ar.Mbid, "") {
		// Item 161: Various Artists holds only the compilations chosen;
		// its catalogue is never read. Each album's own releases only.
		return m.refreshCompilations(ctx, ar, step)
	}
	err = m.MB.ReleaseGroupPages(ctx, ar.Mbid, func(groups []musicbrainz.ReleaseGroup, page, pages int) error {
		for _, g := range groups {
			if al, ok := byMBID[g.ID]; ok {
				sj, _ := json.Marshal(lowerAll(append([]string{}, g.SecondaryTypes...)))
				_ = m.DB.Q.UpdateAlbumMetadata(ctx, dbgen.UpdateAlbumMetadataParams{ID: al.ID, Title: g.Title, CleanTitle: parser.CleanTitle(g.Title),
					Disambiguation: g.Disambiguation, PrimaryType: strings.ToLower(orDefault(g.PrimaryType, "album")), SecondaryTypesJson: string(sj),
					ReleaseDate: g.FirstReleaseDate, ReleaseAt: m.releaseAt(g.FirstReleaseDate), Year: yearOf(g.FirstReleaseDate)})
				continue
			}
			if !TypesMatch(meta.Types, g.PrimaryType, g.SecondaryTypes) {
				continue
			}
			al, err := m.createAlbum(ctx, ar.ID, g, monitoredNew(g))
			if err != nil {
				return err
			}
			byMBID[g.ID] = al
			res.NewAlbums++
		}
		step(FetchState{Step: "albums", Done: page, Total: pages,
			Message: fmt.Sprintf("Fetching albums from MusicBrainz… %d of %d pages (MusicBrainz allows one request a second)", page, pages)},
			0.05+0.25*float64(page)/float64(max(pages, 1)))
		// Albums show up on the artist page as each page arrives.
		m.Bus.Publish(EventMusicChanged, events.Everyone, map[string]any{"artistId": ar.ID})
		return nil
	})
	if err != nil {
		return res, fmt.Errorf("release groups of %s: %w", ar.Name, err)
	}
	if ar.FirstMonitor != "" {
		// The albums exist now; later ones follow the artist's monitor_new.
		if err := m.DB.Q.SetArtistFirstMonitor(ctx, dbgen.SetArtistFirstMonitorParams{ID: ar.ID}); err != nil {
			m.Log.Warn("clear the artist's first monitoring choice", "artist_id", ar.ID, "err", err)
		}
	}
	if m.TakeInFolder != nil {
		// Item 148: the albums already in the artist's folder are taken in
		// before the track lists, which join them to their tracks, so a
		// complete one isn't wanted and downloaded again, as Lidarr does.
		if n := m.TakeInFolder(ctx, ar); n > 0 {
			m.Log.Info("took in the albums already in the artist's folder", "artist_id", ar.ID, "name", ar.Name, "files", n)
		}
	}
	step(FetchState{Step: "tracks", Message: "Fetching track lists from MusicBrainz… (one request a second)"}, 0.35)
	rels, err := m.MB.Releases(ctx, ar.Mbid)
	if err != nil {
		return res, fmt.Errorf("releases of %s: %w", ar.Name, err)
	}
	byGroup := map[string][]musicbrainz.Release{}
	for _, r := range rels {
		if r.ReleaseGroup != nil {
			byGroup[r.ReleaseGroup.ID] = append(byGroup[r.ReleaseGroup.ID], r)
		}
	}
	albums, _ = m.DB.Q.ListAlbumsForArtist(ctx, ar.ID)
	res.Albums = len(albums)
	g, _ := m.Settings.General(ctx)
	for i, al := range albums {
		rs := byGroup[al.Mbid]
		if len(rs) == 0 {
			// Releases credited to another artist (a split, a guest): ask for
			// the group's own releases.
			if more, err := m.MB.ReleasesOfGroup(ctx, al.Mbid); err == nil {
				rs = more
			}
		}
		// In the album's turn (F35), not waited for (182.6): a busy one waits.
		unlock, ok := m.albumTurn(ctx, al.ID, 0)
		if !ok {
			m.Log.Info("refresh: an album's files are being moved; its track lists wait for the next refresh", "album_id", al.ID, "title", al.Title)
			continue
		}
		n, t, err := m.saveReleases(ctx, al, rs, g.Metadata.CertificationCountry)
		if err == nil {
			err = m.adoptFiles(ctx, al.ID)
		}
		unlock()
		if err != nil {
			return res, err
		}
		res.Releases += n
		res.Tracks += t
		step(FetchState{Step: "tracks", Done: i + 1, Total: len(albums),
			Message: fmt.Sprintf("Track lists: %d of %d albums", i+1, len(albums))}, 0.35+0.4*float64(i+1)/float64(max(len(albums), 1)))
	}
	step(FetchState{Step: "covers", Message: "Fetching covers from the Cover Art Archive"}, 0.8)
	got, missed := m.FetchCovers(ctx, ar.ID, false)
	res.Covers, res.CoverMissed = got, missed
	m.Bus.Publish(EventMusicChanged, events.Everyone, map[string]any{"artistId": ar.ID})
	return res, nil
}

// saveReleases stores an album's releases and tracks and picks one.
// dropStaleTracks deletes a release's tracks MusicBrainz no longer lists
// (current holds the disc and number of those it does). Kept, an album
// could never be complete: wanted for good, each import held in Needs you,
// and grabbed again (audit R4-2). A stale track's file moves first to the
// listed track of the same recording that has none (a release renumbered,
// one disc of 20 split into two of 10, say).
func dropStaleTracks(ctx context.Context, q *dbgen.Queries, releaseID int64, current map[[2]int64]bool) error {
	rows, err := q.ListReleaseTracks(ctx, releaseID)
	if err != nil {
		return fmt.Errorf("read the release's tracks: %w", err)
	}
	free := map[string]int64{} // recording → a listed track with no file
	for _, t := range rows {
		if current[[2]int64{t.Disc, t.Number}] && t.FileID == nil && t.RecordingMbid != "" {
			if _, ok := free[t.RecordingMbid]; !ok {
				free[t.RecordingMbid] = t.ID
			}
		}
	}
	for _, t := range rows {
		if current[[2]int64{t.Disc, t.Number}] {
			continue
		}
		if t.FileID != nil && t.RecordingMbid != "" {
			if to, ok := free[t.RecordingMbid]; ok {
				if err := q.SetTrackFile(ctx, dbgen.SetTrackFileParams{ID: to, FileID: t.FileID}); err != nil {
					return fmt.Errorf("move a renumbered track's file: %w", err)
				}
				delete(free, t.RecordingMbid)
			}
		}
		if err := q.DeleteTrack(ctx, t.ID); err != nil {
			return fmt.Errorf("drop a track MusicBrainz no longer lists: %w", err)
		}
	}
	return nil
}

func (m *Music) saveReleases(ctx context.Context, al dbgen.Album, rs []musicbrainz.Release, country string) (releases, tracks int, err error) {
	if len(rs) == 0 {
		return 0, 0, nil
	}
	tx, err := m.DB.SQL.BeginTx(ctx, nil)
	if err != nil {
		return 0, 0, err
	}
	defer func() { _ = tx.Rollback() }()
	q := m.DB.Q.WithTx(tx)
	var saved []dbgen.AlbumRelease
	for _, r := range rs {
		row, err := q.UpsertAlbumRelease(ctx, dbgen.UpsertAlbumReleaseParams{
			AlbumID: al.ID, Mbid: r.ID, Title: r.Title, Disambiguation: r.Disambiguation, Status: r.Status, Country: r.Country, Date: r.Date,
			Formats: r.Formats(), Label: r.Label(), TrackCount: int64(r.TrackCount()), DiscCount: int64(max(len(r.Media), 1)), DurationMs: r.Duration(),
		})
		if err != nil {
			return 0, 0, fmt.Errorf("save release: %w", err)
		}
		saved = append(saved, row)
		pos := 0
		current := map[[2]int64]bool{}
		for di, md := range r.Media {
			disc := md.Position
			if disc == 0 {
				disc = di + 1
			}
			for ti, t := range md.Tracks {
				pos++
				num := t.Position
				if num == 0 {
					num = ti + 1
				}
				l := t.Length
				if l == 0 {
					l = t.Recording.Length
				}
				if _, err := q.UpsertTrack(ctx, dbgen.UpsertTrackParams{AlbumID: al.ID, ReleaseID: row.ID, Mbid: t.ID, RecordingMbid: t.Recording.ID,
					Disc: int64(disc), Number: int64(num), Position: int64(pos), Title: orDefault(t.Title, t.Recording.Title), DurationMs: l}); err != nil {
					return 0, 0, fmt.Errorf("save track: %w", err)
				}
				current[[2]int64{int64(disc), int64(num)}] = true
				tracks++
			}
		}
		if err := dropStaleTracks(ctx, q, row.ID, current); err != nil {
			return 0, 0, err
		}
	}
	if al.ReleaseLocked == 0 || al.SelectedReleaseID == nil {
		// An album with files keeps the edition its files complete (item 93);
		// only an album with none follows MusicBrainz's numbers.
		best, err := chooseRelease(ctx, q, al, saved, country)
		if err != nil {
			return 0, 0, err
		}
		if al.SelectedReleaseID == nil || *al.SelectedReleaseID != best.ID {
			if err := q.SetAlbumRelease(ctx, dbgen.SetAlbumReleaseParams{ID: al.ID, ReleaseID: &best.ID, Locked: 0}); err != nil {
				return 0, 0, err
			}
			if err := relinkFiles(ctx, q, al.ID, best.ID); err != nil {
				return 0, 0, err
			}
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, 0, err
	}
	return len(saved), tracks, nil
}

// relinkFiles moves files linked to another release's tracks onto the
// chosen release's tracks with the same disc and number.
func relinkFiles(ctx context.Context, q *dbgen.Queries, albumID, releaseID int64) error {
	linked, err := q.ListAlbumTrackFiles(ctx, albumID)
	if err != nil {
		return err
	}
	target, err := q.ListReleaseTracks(ctx, releaseID)
	if err != nil {
		return err
	}
	// A file follows its recording to the new edition first, then its place
	// across all discs, then its disc and number. By disc and number alone,
	// an edition with another disc layout (2 CDs for 1 digital release)
	// lost half its files and the album was grabbed again (audit R4-3).
	taken := map[int64]bool{}
	for _, t := range target {
		if t.FileID != nil {
			taken[t.ID] = true
		}
	}
	free := func(match func(dbgen.Track) bool) (dbgen.Track, bool) {
		for _, t := range target {
			if !taken[t.ID] && match(t) {
				return t, true
			}
		}
		return dbgen.Track{}, false
	}
	for _, t := range linked {
		if t.ReleaseID == releaseID {
			continue
		}
		fid := t.FileID
		if err := q.SetTrackFile(ctx, dbgen.SetTrackFileParams{ID: t.ID, FileID: nil}); err != nil {
			return err
		}
		nt, ok := dbgen.Track{}, false
		if t.RecordingMbid != "" {
			nt, ok = free(func(x dbgen.Track) bool { return x.RecordingMbid == t.RecordingMbid })
		}
		if !ok && t.Position > 0 && len(target) == countRelease(linked, t.ReleaseID) {
			nt, ok = free(func(x dbgen.Track) bool { return x.Position == t.Position })
		}
		if !ok {
			nt, ok = free(func(x dbgen.Track) bool { return x.Disc == t.Disc && x.Number == t.Number })
		}
		if !ok {
			continue
		}
		taken[nt.ID] = true
		if err := q.SetTrackFile(ctx, dbgen.SetTrackFileParams{ID: nt.ID, FileID: fid}); err != nil {
			return err
		}
	}
	return nil
}

// countRelease counts the linked tracks of one edition.
func countRelease(linked []dbgen.Track, releaseID int64) int {
	n := 0
	for _, t := range linked {
		if t.ReleaseID == releaseID {
			n++
		}
	}
	return n
}

// trackKey is a track's disc and number.
type trackKey [2]int64

// albumFiles maps the disc and number each of an album's track files
// stands for to the file: the track it's linked to, or, for a file no
// track holds (an edition switch leaves them so), the number in its name.
// Files are only looked at by name, never opened.
func albumFiles(ctx context.Context, q *dbgen.Queries, albumID int64, all []dbgen.Track) (map[trackKey]int64, error) {
	files, err := q.ListTrackFilesForAlbum(ctx, albumID)
	if err != nil || len(files) == 0 {
		return nil, err
	}
	have := map[trackKey]int64{}
	used := map[int64]bool{}
	for _, t := range all {
		if t.FileID != nil {
			have[trackKey{t.Disc, t.Number}] = *t.FileID
			used[*t.FileID] = true
		}
	}
	for _, f := range files {
		if used[f.ID] {
			continue
		}
		if disc, num, ok := numberOfFile(f.Path); ok {
			if _, taken := have[trackKey{disc, num}]; !taken {
				have[trackKey{disc, num}] = f.ID
			}
		}
	}
	return have, nil
}

// numberOfFile reads a track file's disc and number from its name ("03 -
// Title", "2-03 Title", or "Disc 2/03 - Title"); the disc is 1 when the
// name doesn't say.
func numberOfFile(p string) (disc, num int64, ok bool) {
	p = strings.ReplaceAll(p, `\`, "/")
	base := path.Base(p)
	stem := strings.TrimSuffix(base, path.Ext(base))
	mm := adoptNumberRe.FindStringSubmatch(stem)
	if mm == nil {
		// Lidarr's stock names put the artist and album first ("Artist -
		// Album - 01 - Title"): the last " - NN - " is the track (audit
		// R4-5). Without it those files never joined their tracks and the
		// albums were downloaded again.
		all := adoptNumberLaterRe.FindAllStringSubmatch(stem, -1)
		if len(all) == 0 {
			return 0, 0, false
		}
		mm = all[len(all)-1]
	}
	n, _ := strconv.Atoi(mm[2])
	d := 1
	if mm[1] != "" {
		d, _ = strconv.Atoi(mm[1])
	} else if fd := discOfFolder(path.Base(path.Dir(p))); fd > 0 {
		d = fd
	}
	return int64(d), int64(n), true
}

// completes reports whether every track of an edition has a file.
func completes(tracks []dbgen.Track, have map[trackKey]int64) bool {
	if len(tracks) == 0 {
		return false
	}
	for _, t := range tracks {
		if _, ok := have[trackKey{t.Disc, t.Number}]; !ok {
			return false
		}
	}
	return true
}

// FitRelease picks the edition of an album that has files on disk (field
// notes item 93): of the editions the files complete, the one with the
// most tracks, so every file has a track (ties: the current edition, then
// SelectRelease's order). With none complete, the album is only partly on
// disk and keeps its current edition (SelectRelease's pick if there's
// none). So a refresh never moves a complete album to an edition with
// tracks it lacks: that's the owner's pick to make.
func FitRelease(rs []dbgen.AlbumRelease, tracks map[int64][]dbgen.Track, have map[trackKey]int64, current *int64, firstDate, country string) dbgen.AlbumRelease {
	ranked := rankReleases(rs, firstDate, country)
	if len(ranked) == 0 {
		return dbgen.AlbumRelease{}
	}
	var cur *dbgen.AlbumRelease
	for i := range ranked {
		if current != nil && ranked[i].ID == *current {
			cur = &ranked[i]
		}
	}
	var fit *dbgen.AlbumRelease
	if cur != nil && completes(tracks[cur.ID], have) {
		fit = cur
	}
	for i := range ranked {
		if completes(tracks[ranked[i].ID], have) && (fit == nil || len(tracks[ranked[i].ID]) > len(tracks[fit.ID])) {
			fit = &ranked[i]
		}
	}
	switch {
	case fit != nil:
		return *fit
	case cur != nil:
		return *cur
	}
	return ranked[0]
}

// chooseRelease is the edition StayArrwhile picks for an album: by
// MusicBrainz's numbers (SelectRelease over rs) while it has no files,
// and the one its files fit (FitRelease over every stored edition) once
// it has.
func chooseRelease(ctx context.Context, q *dbgen.Queries, al dbgen.Album, rs []dbgen.AlbumRelease, country string) (dbgen.AlbumRelease, error) {
	all, err := q.ListAlbumTracks(ctx, al.ID)
	if err != nil {
		return dbgen.AlbumRelease{}, fmt.Errorf("album tracks: %w", err)
	}
	have, err := albumFiles(ctx, q, al.ID, all)
	if err != nil {
		return dbgen.AlbumRelease{}, fmt.Errorf("album files: %w", err)
	}
	if len(have) == 0 {
		return SelectRelease(rs, al.ReleaseDate, country), nil
	}
	stored, err := q.ListAlbumReleases(ctx, al.ID)
	if err != nil {
		return dbgen.AlbumRelease{}, err
	}
	byRelease := map[int64][]dbgen.Track{}
	for _, t := range all {
		byRelease[t.ReleaseID] = append(byRelease[t.ReleaseID], t)
	}
	return FitRelease(stored, byRelease, have, al.SelectedReleaseID, al.ReleaseDate, country), nil
}

// completeEdition returns the files of an edition the album's files
// complete, or nil (the decision engine's view of an album whose chosen
// edition lacks tracks its files have elsewhere, item 93).
func (m *Music) completeEdition(ctx context.Context, al dbgen.Album) []int64 {
	all, err := m.DB.Q.ListAlbumTracks(ctx, al.ID)
	if err != nil {
		return nil
	}
	have, err := albumFiles(ctx, m.DB.Q, al.ID, all)
	if err != nil || len(have) == 0 {
		return nil
	}
	byRelease := map[int64][]dbgen.Track{}
	for _, t := range all {
		byRelease[t.ReleaseID] = append(byRelease[t.ReleaseID], t)
	}
	var best []dbgen.Track
	for _, ts := range byRelease {
		if completes(ts, have) && len(ts) > len(best) {
			best = ts
		}
	}
	var ids []int64
	for _, t := range best {
		ids = append(ids, have[trackKey{t.Disc, t.Number}])
	}
	return ids
}

// FitToFiles moves an unpinned album whose chosen edition lacks tracks
// onto an edition its files complete, as an import does (item 93). It
// reports whether it switched; ErrAlbumBusy while its files are busy.
func (m *Music) FitToFiles(ctx context.Context, albumID int64, wait time.Duration) (bool, error) {
	unlock, ok := m.albumTurn(ctx, albumID, wait)
	if !ok {
		return false, busyOr(ctx)
	}
	defer unlock()
	al, err := m.Album(ctx, albumID)
	if err != nil || al.ReleaseLocked != 0 {
		return false, err
	}
	rels, err := m.DB.Q.ListAlbumReleases(ctx, albumID)
	if err != nil || len(rels) == 0 {
		return false, err
	}
	g, _ := m.Settings.General(ctx)
	pick, err := chooseRelease(ctx, m.DB.Q, al, rels, g.Metadata.CertificationCountry)
	if err != nil || pick.ID == 0 || (al.SelectedReleaseID != nil && *al.SelectedReleaseID == pick.ID) {
		return false, err
	}
	if err := m.UseRelease(ctx, albumID, pick.ID, false); err != nil {
		return false, err
	}
	if err := m.adoptFiles(ctx, albumID); err != nil {
		return true, err
	}
	m.Log.Info("album edition fitted to its files", "album_id", albumID, "title", al.Title, "release_id", pick.ID, "tracks", pick.TrackCount)
	return true, nil
}

// SelectRelease picks the edition to match tracks against: official
// first, then the household's country or worldwide, digital or CD, the
// standard edition (no "deluxe" disambiguation), the most common track
// count, and the original date.
func SelectRelease(rs []dbgen.AlbumRelease, firstDate, country string) dbgen.AlbumRelease {
	ranked := rankReleases(rs, firstDate, country)
	if len(ranked) == 0 {
		return dbgen.AlbumRelease{}
	}
	return ranked[0]
}

// rankReleases orders editions best first, by SelectRelease's rules.
func rankReleases(rs []dbgen.AlbumRelease, firstDate, country string) []dbgen.AlbumRelease {
	counts := map[int64]int{}
	for _, r := range rs {
		counts[r.TrackCount]++
	}
	common, best := int64(0), 0
	for n, c := range counts {
		if c > best || (c == best && n < common) {
			common, best = n, c
		}
	}
	score := func(r dbgen.AlbumRelease) int {
		s := 0
		if strings.EqualFold(r.Status, "official") {
			s += 1000
		}
		switch {
		case country != "" && strings.EqualFold(r.Country, country):
			s += 40
		case r.Country == "XW":
			s += 35
		case r.Country == "XE":
			s += 30
		case r.Country == "US":
			s += 20
		}
		f := strings.ToLower(r.Formats)
		switch {
		case strings.Contains(f, "digital"):
			s += 30
		case strings.HasPrefix(f, "cd") || strings.Contains(f, "×cd"):
			s += 25
		case strings.Contains(f, "vinyl"):
			s += 5
		}
		if r.Disambiguation == "" {
			s += 20
		}
		if r.TrackCount == common {
			s += 15
		}
		if firstDate != "" && r.Date == firstDate {
			s += 10
		}
		return s
	}
	sorted := slices.Clone(rs)
	sort.SliceStable(sorted, func(i, j int) bool {
		a, b := score(sorted[i]), score(sorted[j])
		if a != b {
			return a > b
		}
		if sorted[i].Date != sorted[j].Date {
			return sorted[i].Date < sorted[j].Date
		}
		return sorted[i].ID < sorted[j].ID
	})
	return sorted
}

// FetchCovers fetches the front cover of every album that has none yet
// (force: try again those that failed). It returns covers cached and
// albums the archive has none for.
func (m *Music) FetchCovers(ctx context.Context, artistID int64, force bool) (cached, none int) {
	if m.Covers == nil {
		return 0, 0
	}
	albums, err := m.DB.Q.ListAlbumsForArtist(ctx, artistID)
	if err != nil {
		return 0, 0
	}
	type result struct {
		id    int64
		state string
	}
	out := make(chan result, len(albums))
	pending := 0
	for _, al := range albums {
		if al.CoverState == "cached" || (al.CoverState == "none" && !force) {
			if al.CoverState == "cached" {
				cached++
			}
			continue
		}
		if al.CoverState == "failed" && !force && m.Clock.Now().UnixMilli()-al.CoverCheckedAt < int64(6*time.Hour/time.Millisecond) {
			continue
		}
		pending++
		go func(al dbgen.Album) {
			_, err := m.Covers.Fetch(ctx, al.Mbid, "250")
			switch {
			case err == nil:
				out <- result{al.ID, "cached"}
			case errors.Is(err, coverart.ErrNoCover):
				out <- result{al.ID, "none"}
			default:
				m.Log.Warn("cover art", "album_id", al.ID, "title", al.Title, "err", err)
				out <- result{al.ID, "failed"}
			}
		}(al)
	}
	for i := 0; i < pending; i++ {
		r := <-out
		_ = m.DB.Q.SetAlbumCover(ctx, dbgen.SetAlbumCoverParams{ID: r.id, State: r.state, At: m.Clock.Now().UnixMilli()})
		switch r.state {
		case "cached":
			cached++
		case "none":
			none++
		}
	}
	return cached, none
}

// Artist loads an artist.
func (m *Music) Artist(ctx context.Context, id int64) (dbgen.Artist, error) {
	a, err := m.DB.Q.GetArtist(ctx, id)
	return a, notFound(err)
}

// Album loads an album.
func (m *Music) Album(ctx context.Context, id int64) (dbgen.Album, error) {
	a, err := m.DB.Q.GetAlbum(ctx, id)
	return a, notFound(err)
}

// AltNames reads an artist's other names.
func AltNames(a dbgen.Artist) []string {
	var out []string
	_ = json.Unmarshal([]byte(a.AltNamesJson), &out)
	return out
}

// SecondaryTypes reads an album's secondary types.
func SecondaryTypes(al dbgen.Album) []string {
	out := []string{}
	_ = json.Unmarshal([]byte(al.SecondaryTypesJson), &out)
	return out
}

// SelectedTracks returns the tracks of an album's chosen release.
func (m *Music) SelectedTracks(ctx context.Context, al dbgen.Album) ([]dbgen.Track, error) {
	if al.SelectedReleaseID == nil {
		return []dbgen.Track{}, nil
	}
	return m.DB.Q.ListReleaseTracks(ctx, *al.SelectedReleaseID)
}

// Item is the decision-engine view of an album.
func (m *Music) Item(ctx context.Context, al dbgen.Album) (decision.Item, error) {
	ar, err := m.DB.Q.GetArtist(ctx, al.ArtistID)
	if err != nil {
		return decision.Item{}, notFound(err)
	}
	it := decision.Item{Kind: "album", ID: al.ID, Title: al.Title, Year: int(al.Year), Artist: ar.Name, ArtistAltNames: AltNames(ar),
		AllowDiscography: ar.AllowDiscography != 0}
	// The artist's other albums of the same title: the release's year says
	// which one it is (audit R1-6).
	// Each one's MusicBrainz release years place a reissue's year (item 158
	// Q-4); they're stored with the albums, so this asks MusicBrainz nothing.
	if others, err := m.DB.Q.ListAlbumsForArtist(ctx, al.ArtistID); err == nil {
		clean := parser.CleanTitle(al.Title)
		for _, o := range others {
			if o.ID != al.ID && o.Year != 0 && parser.CleanTitle(o.Title) == clean {
				it.SameTitleYears = append(it.SameTitleYears, int(o.Year))
				if it.SameTitleEditions == nil {
					it.SameTitleEditions = map[int][]int{}
				}
				theirs, _ := m.DB.Q.ListAlbumReleases(ctx, o.ID)
				it.SameTitleEditions[int(o.Year)] = append(it.SameTitleEditions[int(o.Year)], ReleaseYears(theirs)...)
			}
		}
	}
	rels, _ := m.DB.Q.ListAlbumReleases(ctx, al.ID)
	if len(it.SameTitleYears) > 0 {
		it.EditionYears = ReleaseYears(rels)
	}
	seen := map[string]bool{parser.CleanTitle(al.Title): true}
	for _, r := range rels {
		if k := parser.CleanTitle(r.Title); !seen[k] {
			seen[k] = true
			it.AltTitles = append(it.AltTitles, r.Title)
		}
	}
	tracks, err := m.SelectedTracks(ctx, al)
	if err != nil {
		return it, err
	}
	var dur int64
	allFiles := len(tracks) > 0
	var files []int64
	for _, t := range tracks {
		dur += t.DurationMs
		if t.FileID == nil {
			allFiles = false
		} else {
			files = append(files, *t.FileID)
		}
	}
	it.TrackCount = len(tracks)
	it.RuntimeMin = int((dur + 30_000) / 60_000)
	if al.ReleaseAt > 0 && m.Clock.Now().UnixMilli() < al.ReleaseAt {
		it.AvailableFrom = time.UnixMilli(al.ReleaseAt).In(m.zone())
	}
	// The album's file quality is its weakest track's; with tracks missing
	// it counts as having no file, so a complete release is wanted. An
	// unpinned album whose files complete another edition is on disk at
	// that edition's quality all the same (item 93): a grab of the same
	// quality is no upgrade. A pinned edition is the owner's, so its
	// missing tracks stay wanted.
	switch {
	case allFiles:
		it.Existing = m.existingFor(ctx, files)
	case al.ReleaseLocked == 0 && len(tracks) > 0:
		if ids := m.completeEdition(ctx, al); len(ids) > 0 {
			it.Existing = m.existingFor(ctx, ids)
		}
	}
	return it, nil
}

func (m *Music) existingFor(ctx context.Context, fileIDs []int64) *decision.ExistingFile {
	var worst *decision.ExistingFile
	for _, id := range fileIDs {
		mf, err := m.DB.Q.GetMediaFile(ctx, id)
		if err != nil {
			continue
		}
		e := &decision.ExistingFile{QualityID: int(mf.QualityID), CFScore: int(mf.CfScore), Size: mf.Size, ReleaseGroup: mf.ReleaseGroup,
			Revision: quality.Revision{Version: int(mf.RevisionVersion), Real: int(mf.RevisionReal), IsRepack: mf.IsRepack != 0}}
		if worst == nil || rankOf(e.QualityID) < rankOf(worst.QualityID) || (e.QualityID == worst.QualityID && e.CFScore < worst.CFScore) {
			worst = e
		}
	}
	return worst
}

func rankOf(id int) int {
	for i, q := range quality.Music {
		if q.ID == id {
			return i + 1
		}
	}
	return 0
}

// ExistingFor returns an album's current file quality (nil if incomplete).
func (m *Music) ExistingFor(ctx context.Context, al dbgen.Album) *decision.ExistingFile {
	it, err := m.Item(ctx, al)
	if err != nil {
		return nil
	}
	return it.Existing
}

// UpdateArtist changes an artist's settings.
type UpdateArtist struct {
	Monitored         *bool
	MonitorNew        string
	ProfileID         int64
	MetadataProfileID int64
	AllowDiscography  *bool
}

// Update applies an UpdateArtist.
func (m *Music) Update(ctx context.Context, id int64, up UpdateArtist) (dbgen.Artist, error) {
	ar, err := m.Artist(ctx, id)
	if err != nil {
		return ar, err
	}
	p := dbgen.UpdateArtistSettingsParams{ID: id, Monitored: ar.Monitored, MonitorNew: ar.MonitorNew, ProfileID: ar.ProfileID,
		MetadataProfileID: ar.MetadataProfileID, AllowDiscography: ar.AllowDiscography}
	if up.Monitored != nil {
		p.Monitored = b2i(*up.Monitored)
	}
	if up.MonitorNew != "" {
		if up.MonitorNew != "all" && up.MonitorNew != "none" {
			return ar, &Problem{Status: 422, Title: "Unknown option", Detail: "New albums are either all monitored or none.", Fix: "Pick all or none.", Field: "monitorNew"}
		}
		p.MonitorNew = up.MonitorNew
	}
	if up.ProfileID != 0 {
		if pr, err := m.Profiles.Get(ctx, up.ProfileID); err != nil || pr.Kind != "music" {
			return ar, &Problem{Status: 422, Title: "Unknown profile", Detail: "That isn't a music quality profile.", Fix: "Pick a profile from the music list.", Field: "profileId"}
		}
		p.ProfileID = up.ProfileID
	}
	if up.MetadataProfileID != 0 {
		if _, err := m.Profiles.MetadataProfile(ctx, up.MetadataProfileID); err != nil {
			return ar, &Problem{Status: 422, Title: "Unknown metadata profile", Detail: "That metadata profile doesn't exist.", Fix: "Pick one from the list.", Field: "metadataProfileId"}
		}
		p.MetadataProfileID = up.MetadataProfileID
	}
	if up.AllowDiscography != nil {
		p.AllowDiscography = b2i(*up.AllowDiscography)
	}
	if err := m.DB.Q.UpdateArtistSettings(ctx, p); err != nil {
		return ar, fmt.Errorf("update artist: %w", err)
	}
	m.Bus.Publish(EventMusicChanged, events.Everyone, map[string]any{"artistId": id})
	return m.Artist(ctx, id)
}

// SetAlbumMonitored switches an album's monitoring.
func (m *Music) SetAlbumMonitored(ctx context.Context, id int64, on bool) error {
	al, err := m.Album(ctx, id)
	if err != nil {
		return err
	}
	if err := m.DB.Q.SetAlbumMonitored(ctx, dbgen.SetAlbumMonitoredParams{ID: id, Monitored: b2i(on)}); err != nil {
		return err
	}
	m.Bus.Publish(EventMusicChanged, events.Everyone, map[string]any{"artistId": al.ArtistID, "albumId": id})
	return nil
}

// ChooseRelease pins an album to one of its releases (the owner's pick);
// releaseID 0 lets StayArrwhile choose again.
func (m *Music) ChooseRelease(ctx context.Context, albumID, releaseID int64) error {
	al, err := m.Album(ctx, albumID)
	if err != nil {
		return err
	}
	unlock, ok := m.albumTurn(ctx, albumID, RemoveWait)
	if !ok {
		return busyAlbum(al.Title)
	}
	defer unlock()
	rels, err := m.DB.Q.ListAlbumReleases(ctx, albumID)
	if err != nil {
		return err
	}
	var pick *dbgen.AlbumRelease
	if releaseID == 0 {
		g, _ := m.Settings.General(ctx)
		if len(rels) > 0 {
			// StayArrwhile's own choice: the edition the files fit, if any.
			best, err := chooseRelease(ctx, m.DB.Q, dbgen.Album{ID: al.ID, ReleaseDate: al.ReleaseDate}, rels, g.Metadata.CertificationCountry)
			if err != nil {
				return err
			}
			pick = &best
		}
	} else {
		for i := range rels {
			if rels[i].ID == releaseID {
				pick = &rels[i]
			}
		}
	}
	if pick == nil {
		return &Problem{Status: 422, Title: "Unknown release", Detail: "That release isn't one of this album's.", Fix: "Pick a release from the list.", Field: "releaseId"}
	}
	return m.UseRelease(ctx, albumID, pick.ID, releaseID != 0)
}

// UseRelease switches an album to one of its releases, moving track files
// onto the new release's tracks; locked keeps imports from switching it.
func (m *Music) UseRelease(ctx context.Context, albumID, releaseID int64, locked bool) error {
	al, err := m.Album(ctx, albumID)
	if err != nil {
		return err
	}
	tx, err := m.DB.SQL.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	q := m.DB.Q.WithTx(tx)
	if err := q.SetAlbumRelease(ctx, dbgen.SetAlbumReleaseParams{ID: albumID, ReleaseID: &releaseID, Locked: b2i(locked)}); err != nil {
		return err
	}
	if err := relinkFiles(ctx, q, albumID, releaseID); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	m.Bus.Publish(EventMusicChanged, events.Everyone, map[string]any{"artistId": al.ArtistID, "albumId": albumID})
	return nil
}

// TrackNaming describes a track file for the renamer.
type TrackNaming struct {
	Artist, AlbumArtist, Album, Title string
	Year, Disc, Discs, Track          int
	Quality                           string
}

// TrackValues are the naming tokens for a track: the phase 8 names
// ({Artist}, {Album}, {Year}, {track:00}, {Title}, {disc}) and Lidarr's
// ({Artist Name}, {Album Title}, {Release Year}, {Track Title}, {medium:00}).
func TrackValues(t TrackNaming) naming.Values {
	artist := t.AlbumArtist
	if artist == "" {
		artist = t.Artist
	}
	return naming.Values{
		"Artist": artist, "Artist Name": artist, "Album": t.Album, "Album Title": t.Album, "Year": t.Year, "Release Year": t.Year,
		"track": t.Track, "Track": t.Track, "Title": t.Title, "Track Title": t.Title, "Track Artist": t.Artist,
		"disc": t.Disc, "medium": t.Disc, "Quality": t.Quality, "Quality Full": t.Quality,
	}
}

// TrackPath renders a track's path under the artist folder (no extension).
// Albums with more than one disc get a "Disc N" folder unless the pattern
// already names the disc.
func TrackPath(pattern string, t TrackNaming, colon string) string {
	segs := strings.Split(pattern, "/")
	if len(segs) > 1 {
		segs = segs[1:] // the first segment is the artist folder
	}
	low := strings.ToLower(pattern)
	if t.Discs > 1 && !strings.Contains(low, "{disc") && !strings.Contains(low, "{medium") {
		segs = append(segs[:len(segs)-1], "Disc {disc}", segs[len(segs)-1])
	}
	return naming.RenderPath(strings.Join(segs, "/"), TrackValues(t), naming.PathOptions{Colon: colon})
}

// MusicTokens are the tokens the music pattern accepts (the editor's chips).
var MusicTokens = []string{"Artist", "Album", "Year", "track", "Title", "disc", "Track Artist", "Quality", "Quality Full",
	"Artist Name", "Album Title", "Release Year", "Track Title", "medium"}

// MusicPreview names the fixture track the way the pattern would.
func MusicPreview(m settings.MediaManagement) string {
	t := TrackNaming{Artist: "Brightwater", Album: "Brightwater", Year: 2026, Disc: 1, Discs: 1, Track: 3, Title: "Saltglass", Quality: "FLAC 24bit"}
	pattern := m.TrackPattern()
	folder := ArtistFolder(pattern, t.Artist, m.ColonReplacement)
	return folder + "/" + TrackPath(pattern, t, m.ColonReplacement) + ".flac"
}

// discFolderName is a disc's folder: "CD2", "Disc 2", or an album's name
// ending so, "Tidal Hits Vol. 7 Disc 2", "… (CD2)", "… [Disk 2]" (item
// 161: a compilation's discs are often folders of their own, side by side).
var discFolderName = regexp.MustCompile(`(?i)(?:^|[\s._(\[-])(?:cd|dis[ck])[\s._-]*(\d{1,2})[)\]]?$`)

func discOfFolder(name string) int {
	if mm := discFolderName.FindStringSubmatch(name); mm != nil {
		n, _ := strconv.Atoi(mm[1])
		return n
	}
	return 0
}
