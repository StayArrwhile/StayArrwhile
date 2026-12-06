package library

import (
	"context"
	"database/sql"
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

	"github.com/stayarrwhile/stayarrwhile/internal/clock"
	"github.com/stayarrwhile/stayarrwhile/internal/db"
	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/decision"
	"github.com/stayarrwhile/stayarrwhile/internal/events"
	"github.com/stayarrwhile/stayarrwhile/internal/itemlock"
	"github.com/stayarrwhile/stayarrwhile/internal/metadata/tmdb"
	"github.com/stayarrwhile/stayarrwhile/internal/naming"
	"github.com/stayarrwhile/stayarrwhile/internal/parser"
	"github.com/stayarrwhile/stayarrwhile/internal/settings"
)

// Series manages the series library: series, seasons and episodes.
type Series struct {
	DB       *db.DB
	Clock    clock.Clock
	TMDB     *tmdb.Client
	Settings *settings.Store
	Profiles *Profiles
	Bus      *events.Bus
	Log      *slog.Logger
	// MoveFolder moves a series' folder to another root folder with its
	// files (item 104), as Films.MoveFolder.
	MoveFolder func(ctx context.Context, kind string, id, rootID int64, dryRun bool) (bool, error)
	// Items is the app's one turn per title (item 157 D-9); a removal
	// takes it (Removing, item 156 M-3).
	Items *itemlock.Locks
	// RenameRenumbered renames the files of episodes TMDB renumbered, once
	// a refresh has synced them (the importer's; nil leaves them).
	RenameRenumbered func(ctx context.Context, seriesID int64)
}

// Series option values.
var (
	SeriesTypes       = []string{"standard", "daily", "anime"}
	MonitorOptions    = []string{"all", "future", "missing", "existing", "firstSeason", "latestSeason", "none"}
	MonitorNewOptions = []string{"all", "none"}
	SeasonPackOptions = []string{"auto", "prefer", "episodes"}
)

// SeriesLookup is a series found on TMDB (or already in the library).
type SeriesLookup struct {
	TMDbID       int     `json:"tmdbId"`
	Title        string  `json:"title"`
	Year         int     `json:"year"`
	Overview     string  `json:"overview"`
	PosterPath   string  `json:"posterPath"`
	BackdropPath string  `json:"backdropPath"`
	Rating       float64 `json:"rating"`
	Popularity   float64 `json:"popularity"`
	Language     string  `json:"originalLanguage"`
	Country      string  `json:"country"`
	SeriesID     int64   `json:"seriesId,omitempty"`
}

var tvdbTerm = regexp.MustCompile(`(?i)^tvdb:\s*(\d+)$`)

// Lookup searches TMDB by title ("Undertow", "Undertow 2025"), TMDB id
// ("tmdb:91001"), TVDB id ("tvdb:401234") or IMDb id.
func (s *Series) Lookup(ctx context.Context, term string) ([]SeriesLookup, error) {
	term = strings.TrimSpace(term)
	if term == "" {
		return []SeriesLookup{}, nil
	}
	var results []tmdb.TVResult
	switch {
	case tmdbTerm.MatchString(term):
		id, _ := strconv.Atoi(tmdbTerm.FindStringSubmatch(term)[1])
		t, err := s.TMDB.TV(ctx, id)
		if errors.Is(err, tmdb.ErrNotFound) {
			return []SeriesLookup{}, nil
		}
		if err != nil {
			return nil, err
		}
		results = []tmdb.TVResult{{ID: t.ID, Name: t.Name, OriginalName: t.OriginalName, OriginalLanguage: t.OriginalLanguage,
			FirstAirDate: t.FirstAirDate, Overview: t.Overview, PosterPath: t.PosterPath, BackdropPath: t.BackdropPath,
			Popularity: t.Popularity, VoteAverage: t.VoteAverage, OriginCountry: t.OriginCountry}}
	case tvdbTerm.MatchString(term):
		r, err := s.TMDB.FindTV(ctx, tvdbTerm.FindStringSubmatch(term)[1], "tvdb_id")
		if err != nil {
			return nil, err
		}
		results = r
	case imdbTerm.MatchString(term):
		r, err := s.TMDB.FindTV(ctx, strings.ToLower(imdbTerm.FindStringSubmatch(term)[1]), "imdb_id")
		if err != nil {
			return nil, err
		}
		results = r
	default:
		q, year := term, 0
		if m := yearAtEnd.FindStringSubmatch(term); m != nil {
			q = m[1]
			year, _ = strconv.Atoi(m[2])
		}
		r, err := s.TMDB.SearchTV(ctx, q, year)
		if err != nil {
			return nil, err
		}
		if len(r) == 0 && year > 0 {
			if r, err = s.TMDB.SearchTV(ctx, term, 0); err != nil {
				return nil, err
			}
		}
		results = r
	}
	ids, err := s.DB.Q.ListSeriesTMDBIDs(ctx)
	if err != nil {
		return nil, fmt.Errorf("list library ids: %w", err)
	}
	have := make(map[int64]int64, len(ids))
	for _, r := range ids {
		have[r.TmdbID] = r.ID
	}
	out := make([]SeriesLookup, 0, len(results))
	for _, r := range results {
		c := ""
		if len(r.OriginCountry) > 0 {
			c = r.OriginCountry[0]
		}
		out = append(out, SeriesLookup{
			TMDbID: r.ID, Title: r.Name, Year: r.Year(), Overview: r.Overview, PosterPath: r.PosterPath,
			BackdropPath: r.BackdropPath, Rating: r.VoteAverage, Popularity: r.Popularity, Language: r.OriginalLanguage,
			Country: c, SeriesID: have[int64(r.ID)],
		})
	}
	return out, nil
}

// AddSeries is a request to add a series.
type AddSeries struct {
	TMDbID          int
	ProfileID       int64
	RootFolderID    int64
	Monitored       bool
	Monitor         string // MonitorOptions; "" = all
	MonitorNew      string // all | none; "" = all
	SeriesType      string // "" = guessed (anime for Japanese animation)
	SeasonFolder    *bool  // nil = on
	AirTime         string // "21:00"; "" = unknown
	Timezone        string // "" = from the network's country
	SeasonPack      string // "" = auto
	IncludeSpecials bool
	Tags            []int64
	// Path overrides the folder (the *arr import keeps the old one).
	Path string
}

// AltTitle is an alternative series title; Season ≥ 0 limits a scene
// title to one season.
type AltTitle struct {
	Title  string `json:"title"`
	Season int    `json:"season"`
}

func altTitlesJSON(t *tmdb.TV, extra []AltTitle) string {
	out := []AltTitle{}
	seen := map[string]bool{}
	for _, a := range extra {
		if k := parser.CleanTitle(a.Title); k != "" && !seen[k] {
			seen[k] = true
			out = append(out, a)
		}
	}
	if t != nil {
		seen[parser.CleanTitle(t.Name)] = true
		for _, a := range t.AltTitles() {
			if k := parser.CleanTitle(a); k != "" && !seen[k] {
				seen[k] = true
				out = append(out, AltTitle{Title: a, Season: -1})
			}
		}
	}
	b, _ := json.Marshal(out)
	return string(b)
}

// AltTitles reads a series' alternative titles.
func AltTitles(sr dbgen.Series) []AltTitle {
	var out []AltTitle
	_ = json.Unmarshal([]byte(sr.AltTitlesJson), &out)
	return out
}

// AltTitleNames lists the alternative titles' names.
func AltTitleNames(sr dbgen.Series) []string {
	alts := AltTitles(sr)
	out := make([]string, 0, len(alts))
	for _, a := range alts {
		out = append(out, a.Title)
	}
	return out
}

// guessType picks anime for Japanese animation, daily for talk and news
// shows, else standard.
func guessType(t *tmdb.TV) string {
	animation := false
	for _, g := range t.GenreNames() {
		if strings.EqualFold(g, "Animation") {
			animation = true
		}
	}
	if animation && t.OriginalLanguage == "ja" {
		return "anime"
	}
	if t.Type == "Talk Show" || t.Type == "News" {
		return "daily"
	}
	return "standard"
}

// SeriesStatus maps TMDB's status to continuing | ended | upcoming.
func SeriesStatus(tmdbStatus string) string {
	switch tmdbStatus {
	case "Ended", "Canceled":
		return "ended"
	case "In Production", "Planned", "Pilot":
		return "upcoming"
	}
	return "continuing"
}

func (s *Series) folderValues(title string, year, tvdb, tmdbID int) naming.Values {
	return naming.EpisodeValues(naming.Episode{SeriesTitle: title, Year: year, TVDbID: tvdb, TMDbID: tmdbID})
}

func (s *Series) rootFolder(ctx context.Context, id int64) (dbgen.RootFolder, error) {
	roots, err := s.DB.Q.ListRootFolders(ctx)
	if err != nil {
		return dbgen.RootFolder{}, fmt.Errorf("list root folders: %w", err)
	}
	var tv []dbgen.RootFolder
	for _, r := range roots {
		if r.Kind == "tv" {
			tv = append(tv, r)
		}
	}
	if id == 0 {
		if len(tv) == 0 {
			return dbgen.RootFolder{}, &Problem{Status: 422, Title: "No series folder", Detail: "There's no root folder for series yet.", Fix: "Add one under Settings · Media management.", Field: "rootFolderId"}
		}
		return tv[0], nil
	}
	for _, r := range tv {
		if r.ID == id {
			return r, nil
		}
	}
	return dbgen.RootFolder{}, &Problem{Status: 422, Title: "Unknown root folder", Detail: "That root folder doesn't exist or isn't for series.", Fix: "Pick a series root folder.", Field: "rootFolderId"}
}

func (s *Series) validate(in *AddSeries) error {
	if in.Monitor == "" {
		in.Monitor = "all"
	}
	if in.MonitorNew == "" {
		in.MonitorNew = "all"
	}
	if in.SeasonPack == "" {
		in.SeasonPack = "auto"
	}
	switch {
	case !contains(MonitorOptions, in.Monitor):
		return &Problem{Status: 422, Title: "Unknown monitoring option", Detail: "Monitor must be all, future, missing, existing, firstSeason, latestSeason or none.", Fix: "Pick one of the listed options.", Field: "monitor"}
	case !contains(MonitorNewOptions, in.MonitorNew):
		return &Problem{Status: 422, Title: "Unknown option", Detail: "New seasons are either all monitored or none.", Fix: "Pick all or none.", Field: "monitorNew"}
	case in.SeriesType != "" && !contains(SeriesTypes, in.SeriesType):
		return &Problem{Status: 422, Title: "Unknown series type", Detail: "A series is standard, daily or anime.", Fix: "Pick one of the three.", Field: "seriesType"}
	case !contains(SeasonPackOptions, in.SeasonPack):
		return &Problem{Status: 422, Title: "Unknown season-pack option", Detail: "Season packs are auto, prefer or episodes.", Fix: "Pick one of the three.", Field: "seasonPack"}
	case !ValidZone(in.Timezone):
		return &Problem{Status: 422, Title: "Unknown time zone", Detail: fmt.Sprintf("%q isn't a time zone StayArrwhile knows.", in.Timezone), Fix: "Use a zone name such as Europe/London.", Field: "timezone"}
	}
	t, err := NormalAirTime(in.AirTime)
	if err != nil {
		return &Problem{Status: 422, Title: "Air time not understood", Detail: fmt.Sprintf("%q isn't a time.", in.AirTime), Fix: "Use a 24-hour time such as 21:00, or leave it empty.", Field: "airTime"}
	}
	in.AirTime = t
	return nil
}

// Add fetches a series from TMDB, adds it with its episodes and applies
// the monitoring option.
func (s *Series) Add(ctx context.Context, in AddSeries) (dbgen.Series, error) {
	if _, err := s.DB.Q.GetSeriesByTMDB(ctx, int64(in.TMDbID)); err == nil {
		return dbgen.Series{}, problem(409, "Already in the library", "This series is already in your library.", "Open it from Series instead.")
	}
	if err := s.validate(&in); err != nil {
		return dbgen.Series{}, err
	}
	root, err := s.rootFolder(ctx, in.RootFolderID)
	if err != nil {
		return dbgen.Series{}, err
	}
	if in.ProfileID == 0 && root.DefaultProfileID != nil {
		in.ProfileID = *root.DefaultProfileID
	}
	if in.ProfileID == 0 {
		id, err := s.Profiles.DefaultFor(ctx, "series")
		if err != nil {
			return dbgen.Series{}, err
		}
		in.ProfileID = id
	}
	if err := ProfileFor(ctx, s.DB.Q, in.ProfileID, "series"); err != nil {
		return dbgen.Series{}, err
	}
	t, err := s.TMDB.TV(ctx, in.TMDbID)
	if errors.Is(err, tmdb.ErrNotFound) {
		return dbgen.Series{}, problem(404, "Not on TMDB", fmt.Sprintf("TMDB has no series with id %d.", in.TMDbID), "Search by title instead.")
	}
	if err != nil {
		return dbgen.Series{}, &Problem{Status: 502, Title: "TMDB didn't answer", Detail: err.Error(), Fix: "Check the TMDB API key in Settings · General, then try again."}
	}
	if in.SeriesType == "" {
		in.SeriesType = guessType(t)
	}
	if in.Timezone == "" {
		in.Timezone = tmdb.ZoneFor(t.Country())
	}
	g, _ := s.Settings.General(ctx)
	mm, _ := s.Settings.MediaManagement(ctx)
	full := in.Path
	if full == "" {
		folder := naming.SeriesFolder(mm.SeriesPattern, s.folderValues(t.Name, t.Year(), t.ExternalIDs.TVDbID, t.ID), naming.PathOptions{Colon: mm.ColonReplacement})
		full = path.Join(strings.ReplaceAll(root.Path, `\`, "/"), folder)
	}
	genres, _ := json.Marshal(nonNil(t.GenreNames()))
	now := s.Clock.Now().UnixMilli()
	rootID := root.ID
	seasonFolder := in.SeasonFolder == nil || *in.SeasonFolder
	sr, err := s.DB.Q.CreateSeries(ctx, dbgen.CreateSeriesParams{
		TmdbID: int64(t.ID), TvdbID: int64(t.ExternalIDs.TVDbID), ImdbID: t.ExternalIDs.IMDbID, Title: t.Name,
		OriginalTitle: t.OriginalName, SortTitle: SortTitle(t.Name), CleanTitle: parser.CleanTitle(t.Name), Year: int64(t.Year()),
		Overview: t.Overview, TmdbStatus: t.Status, Network: t.Network(), Certification: t.Certification(g.Metadata.CertificationCountry),
		GenresJson: string(genres), OriginalLanguage: decision.LanguageFromISO(t.OriginalLanguage), SpokenLanguagesJson: spokenJSON(t.SpokenLanguages),
		AltTitlesJson: altTitlesJSON(t, nil), PosterPath: t.PosterPath, BackdropPath: t.BackdropPath, Rating: t.VoteAverage, Popularity: t.Popularity,
		Runtime: int64(t.Runtime()), SeriesType: in.SeriesType, Monitored: b2i(in.Monitored), MonitorNew: in.MonitorNew,
		ProfileID: in.ProfileID, RootFolderID: &rootID, Path: full, SeasonFolder: b2i(seasonFolder), AirTime: in.AirTime,
		Timezone: in.Timezone, SeasonPack: in.SeasonPack, IncludeSpecials: b2i(in.IncludeSpecials), AddedAt: now, RefreshedAt: now,
	})
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			return dbgen.Series{}, problem(409, "Already in the library", "A series with this TMDB id or folder already exists.", "Open it from Series instead.")
		}
		return dbgen.Series{}, fmt.Errorf("add series: %w", err)
	}
	if err := s.SetTags(ctx, sr.ID, in.Tags); err != nil {
		return sr, err
	}
	if err := s.syncEpisodes(ctx, sr, t); err != nil {
		return sr, err
	}
	if err := s.ApplyMonitor(ctx, sr.ID, in.Monitor); err != nil {
		return sr, err
	}
	s.Log.Info("series added", "series_id", sr.ID, "title", sr.Title, "year", sr.Year, "tmdb_id", sr.TmdbID, "type", sr.SeriesType)
	s.Bus.Publish(EventItemAdded, events.Everyone, ItemEvent{Kind: "series", ID: sr.ID, Title: sr.Title})
	return s.Get(ctx, sr.ID)
}

// episodeRow is an episode from TMDB, ready to save.
type episodeRow struct {
	ep       tmdb.TVEpisode
	absolute int
}

// syncEpisodes brings seasons and episodes in line with TMDB. New seasons
// follow monitor_new; new episodes in a known season follow that season.
// Episodes TMDB dropped are kept while they hold anything (followRenumbered).
func (s *Series) syncEpisodes(ctx context.Context, sr dbgen.Series, t *tmdb.TV) error {
	seasons, err := s.DB.Q.ListSeasons(ctx, sr.ID)
	if err != nil {
		return fmt.Errorf("list seasons: %w", err)
	}
	known := map[int64]bool{}
	for _, se := range seasons {
		known[se.Number] = se.Monitored != 0
	}
	var rows []episodeRow
	for _, sum := range t.Seasons {
		ts, err := s.TMDB.Season(ctx, t.ID, sum.SeasonNumber)
		if err != nil {
			return fmt.Errorf("season %d of %s from TMDB: %w", sum.SeasonNumber, sr.Title, err)
		}
		n := int64(sum.SeasonNumber)
		if _, ok := known[n]; !ok {
			mon := sr.MonitorNew == "all" && (n > 0 || sr.IncludeSpecials != 0)
			if err := s.DB.Q.UpsertSeason(ctx, dbgen.UpsertSeasonParams{SeriesID: sr.ID, Number: n, Monitored: b2i(mon)}); err != nil {
				return fmt.Errorf("save season: %w", err)
			}
			known[n] = mon
		}
		for _, e := range ts.Episodes {
			rows = append(rows, episodeRow{ep: e})
		}
	}
	s.numberAbsolute(ctx, sr, t, rows)
	if rows, err = s.followRenumbered(ctx, sr, rows); err != nil {
		return err
	}
	for _, r := range rows {
		finale := ""
		switch r.ep.EpisodeType {
		case "finale":
			finale = "season"
			if SeriesStatus(t.Status) == "ended" && r.ep.SeasonNumber == lastSeason(t) {
				finale = "series"
			}
		case "mid_season":
			finale = "mid_season"
		}
		runtime := r.ep.Runtime
		if runtime == 0 {
			runtime = t.Runtime()
		}
		if _, err := s.DB.Q.UpsertEpisode(ctx, dbgen.UpsertEpisodeParams{
			SeriesID: sr.ID, TmdbID: int64(r.ep.ID), SeasonNumber: int64(r.ep.SeasonNumber), EpisodeNumber: int64(r.ep.EpisodeNumber),
			AbsoluteNumber: int64(r.absolute), Title: r.ep.Name, Overview: r.ep.Overview, AirDate: r.ep.AirDate,
			AirDateUtc: AirUTC(r.ep.AirDate, sr.AirTime, sr.Timezone), Runtime: int64(runtime), Finale: finale,
			Monitored: b2i(known[int64(r.ep.SeasonNumber)]), StillPath: r.ep.StillPath,
		}); err != nil {
			return fmt.Errorf("save episode S%02dE%02d: %w", r.ep.SeasonNumber, r.ep.EpisodeNumber, err)
		}
	}
	return s.renameRenumbered(ctx, sr)
}

func lastSeason(t *tmdb.TV) int {
	n := 0
	for _, s := range t.Seasons {
		n = max(n, s.SeasonNumber)
	}
	return n
}

// ApplyMonitor sets which episodes are monitored (Sonarr's monitoring
// options). Specials follow include_specials.
func (s *Series) ApplyMonitor(ctx context.Context, id int64, option string) error {
	if !contains(MonitorOptions, option) {
		return &Problem{Status: 422, Title: "Unknown monitoring option", Detail: "Monitor must be all, future, missing, existing, firstSeason, latestSeason or none.", Fix: "Pick one of the listed options.", Field: "monitor"}
	}
	sr, err := s.Get(ctx, id)
	if err != nil {
		return err
	}
	eps, err := s.DB.Q.ListEpisodes(ctx, id)
	if err != nil {
		return err
	}
	now := s.Clock.Now().UnixMilli()
	first, latest := int64(1<<62), int64(0)
	for _, e := range eps {
		if e.SeasonNumber > 0 {
			first = min(first, e.SeasonNumber)
			latest = max(latest, e.SeasonNumber)
		}
	}
	seasonOn := map[int64]bool{}
	for _, e := range eps {
		var on bool
		switch option {
		case "all":
			on = true
		case "future":
			on = e.AirDateUtc == 0 || e.AirDateUtc > now
		case "missing":
			on = e.FileID == nil
		case "existing":
			on = e.FileID != nil
		case "firstSeason":
			on = e.SeasonNumber == first
		case "latestSeason":
			on = e.SeasonNumber == latest
		}
		if e.SeasonNumber == 0 && sr.IncludeSpecials == 0 {
			on = false
		}
		if on {
			seasonOn[e.SeasonNumber] = true
		}
		if (e.Monitored != 0) != on {
			if err := s.DB.Q.SetEpisodeMonitored(ctx, dbgen.SetEpisodeMonitoredParams{ID: e.ID, Monitored: b2i(on)}); err != nil {
				return err
			}
		}
	}
	seasons, err := s.DB.Q.ListSeasons(ctx, id)
	if err != nil {
		return err
	}
	for _, se := range seasons {
		on := seasonOn[se.Number]
		// A season with no episodes listed yet follows the option's spirit.
		if !hasSeason(eps, se.Number) {
			on = option == "all" || option == "future" || (option == "latestSeason" && se.Number >= latest)
		}
		if err := s.DB.Q.SetSeasonMonitored(ctx, dbgen.SetSeasonMonitoredParams{SeriesID: id, Number: se.Number, Monitored: b2i(on)}); err != nil {
			return err
		}
	}
	s.Bus.Publish(EventItemUpdated, events.Everyone, ItemEvent{Kind: "series", ID: id, Title: sr.Title})
	return nil
}

func hasSeason(eps []dbgen.Episode, n int64) bool {
	for _, e := range eps {
		if e.SeasonNumber == n {
			return true
		}
	}
	return false
}

// Get returns one series.
func (s *Series) Get(ctx context.Context, id int64) (dbgen.Series, error) {
	sr, err := s.DB.Q.GetSeries(ctx, id)
	return sr, notFound(err)
}

// UpdateSeries holds editable series settings.
type UpdateSeries struct {
	Monitored       bool
	MonitorNew      string
	ProfileID       int64
	SeriesType      string
	SeasonFolder    bool
	AirTime         string
	Timezone        string
	SeasonPack      string
	IncludeSpecials bool
	Tags            []int64
	RootFolderID    int64 // 0 keeps the current one
}

// Update changes a series' settings. A new air time or zone recomputes
// every episode's air moment.
func (s *Series) Update(ctx context.Context, id int64, in UpdateSeries) (dbgen.Series, error) {
	sr, err := s.Get(ctx, id)
	if err != nil {
		return sr, err
	}
	add := AddSeries{Monitor: "all", MonitorNew: in.MonitorNew, SeriesType: in.SeriesType, SeasonPack: in.SeasonPack, AirTime: in.AirTime, Timezone: in.Timezone}
	if err := s.validate(&add); err != nil {
		return sr, err
	}
	if add.SeriesType == "" {
		add.SeriesType = sr.SeriesType
	}
	if err := ProfileFor(ctx, s.DB.Q, in.ProfileID, "series"); err != nil {
		return sr, err
	}
	// Another root folder: the files move there (item 104), as a film's.
	var rootID *int64
	var p *string
	move := false
	if in.RootFolderID != 0 && (sr.RootFolderID == nil || *sr.RootFolderID != in.RootFolderID) {
		root, err := s.rootFolder(ctx, in.RootFolderID)
		if err != nil {
			return sr, err
		}
		if s.MoveFolder != nil {
			if move, err = s.MoveFolder(ctx, "series", id, root.ID, true); err != nil {
				return sr, err
			}
		}
		if !move {
			np := path.Join(strings.ReplaceAll(root.Path, `\`, "/"), path.Base(sr.Path))
			rootID, p = &root.ID, &np
		}
	}
	if err := s.DB.Q.UpdateSeriesSettings(ctx, dbgen.UpdateSeriesSettingsParams{
		ID: id, Monitored: b2i(in.Monitored), MonitorNew: add.MonitorNew, ProfileID: in.ProfileID, SeriesType: add.SeriesType,
		SeasonFolder: b2i(in.SeasonFolder), AirTime: add.AirTime, Timezone: add.Timezone, SeasonPack: add.SeasonPack,
		IncludeSpecials: b2i(in.IncludeSpecials), RootFolderID: rootID, Path: p,
	}); err != nil {
		return sr, fmt.Errorf("update series: %w", err)
	}
	if move {
		if _, err := s.MoveFolder(ctx, "series", id, in.RootFolderID, false); err != nil {
			return sr, err
		}
	}
	if add.AirTime != sr.AirTime || add.Timezone != sr.Timezone {
		if err := s.recomputeAirTimes(ctx, id, add.AirTime, add.Timezone); err != nil {
			return sr, err
		}
	}
	if in.Tags != nil {
		if err := s.SetTags(ctx, id, in.Tags); err != nil {
			return sr, err
		}
	}
	s.Bus.Publish(EventItemUpdated, events.Everyone, ItemEvent{Kind: "series", ID: id, Title: sr.Title})
	return s.Get(ctx, id)
}

func (s *Series) recomputeAirTimes(ctx context.Context, id int64, airTime, tz string) error {
	eps, err := s.DB.Q.ListEpisodes(ctx, id)
	if err != nil {
		return err
	}
	for _, e := range eps {
		if _, err := s.DB.SQL.ExecContext(ctx, "UPDATE episodes SET air_date_utc = ? WHERE id = ?", AirUTC(e.AirDate, airTime, tz), e.ID); err != nil {
			return fmt.Errorf("update air time: %w", err)
		}
	}
	return nil
}

// SetSeasonMonitored monitors or unmonitors a season and its episodes.
func (s *Series) SetSeasonMonitored(ctx context.Context, id, season int64, on bool) error {
	if _, err := s.Get(ctx, id); err != nil {
		return err
	}
	if err := s.DB.Q.UpsertSeason(ctx, dbgen.UpsertSeasonParams{SeriesID: id, Number: season, Monitored: b2i(on)}); err != nil {
		return err
	}
	if err := s.DB.Q.SetSeasonMonitored(ctx, dbgen.SetSeasonMonitoredParams{SeriesID: id, Number: season, Monitored: b2i(on)}); err != nil {
		return err
	}
	return s.DB.Q.SetSeasonEpisodesMonitored(ctx, dbgen.SetSeasonEpisodesMonitoredParams{SeriesID: id, SeasonNumber: season, Monitored: b2i(on)})
}

// SetEpisodeMonitored monitors or unmonitors one episode.
func (s *Series) SetEpisodeMonitored(ctx context.Context, episodeID int64, on bool) (dbgen.Episode, error) {
	e, err := s.DB.Q.GetEpisode(ctx, episodeID)
	if err != nil {
		return e, notFound(err)
	}
	if err := s.DB.Q.SetEpisodeMonitored(ctx, dbgen.SetEpisodeMonitoredParams{ID: episodeID, Monitored: b2i(on)}); err != nil {
		return e, err
	}
	e.Monitored = b2i(on)
	return e, nil
}

// SetTags replaces a series' tags.
func (s *Series) SetTags(ctx context.Context, id int64, tags []int64) error {
	if err := s.DB.Q.ClearItemTags(ctx, dbgen.ClearItemTagsParams{ItemKind: "series", ItemID: id}); err != nil {
		return fmt.Errorf("clear tags: %w", err)
	}
	for _, t := range tags {
		if err := s.DB.Q.AddItemTag(ctx, dbgen.AddItemTagParams{ItemKind: "series", ItemID: id, TagID: t}); err != nil {
			return &Problem{Status: 422, Title: "Unknown tag", Detail: fmt.Sprintf("Tag %d doesn't exist.", t), Fix: "Create the tag first.", Field: "tags"}
		}
	}
	return nil
}

// Tags returns a series' tag IDs.
func (s *Series) Tags(ctx context.Context, id int64) ([]int64, error) {
	t, err := s.DB.Q.ItemTags(ctx, dbgen.ItemTagsParams{ItemKind: "series", ItemID: id})
	if err != nil {
		return nil, fmt.Errorf("series tags: %w", err)
	}
	return t, nil
}

// Delete removes a series from the library; its files stay on disk.
func (s *Series) Delete(ctx context.Context, id int64) (dbgen.Series, error) {
	sr, err := s.Get(ctx, id)
	if err != nil {
		return sr, err
	}
	if err := s.DB.Q.ClearItemTags(ctx, dbgen.ClearItemTagsParams{ItemKind: "series", ItemID: id}); err != nil {
		return sr, err
	}
	eps, _ := s.DB.Q.ListEpisodes(ctx, id)
	epIDs := make([]int64, 0, len(eps))
	for _, e := range eps {
		_ = s.DB.Q.ClearPendingForItem(ctx, dbgen.ClearPendingForItemParams{ItemKind: "episode", ItemID: e.ID})
		epIDs = append(epIDs, e.ID)
	}
	if err := forgetTitle(ctx, s.DB, titleRows{"series", []int64{id}}, titleRows{"episode", epIDs}); err != nil {
		return sr, err
	}
	if _, err := s.DB.SQL.ExecContext(ctx, "DELETE FROM media_files WHERE kind = 'episode' AND item_id = ?", id); err != nil {
		return sr, fmt.Errorf("forget episode files: %w", err)
	}
	_ = s.Profiles.ClearOverride(ctx, "series", id)
	if err := s.DB.Q.DeleteSeries(ctx, id); err != nil {
		return sr, fmt.Errorf("delete series: %w", err)
	}
	s.Log.Info("series removed from library", "series_id", id, "title", sr.Title)
	s.Bus.Publish(EventItemDeleted, events.Everyone, ItemEvent{Kind: "series", ID: id, Title: sr.Title})
	return sr, nil
}

// Refresh re-reads a series and its episodes from TMDB.
func (s *Series) Refresh(ctx context.Context, id int64) (dbgen.Series, error) {
	sr, err := s.Get(ctx, id)
	if err != nil {
		return sr, err
	}
	// Brought in from Sonarr without a TMDB id: find it by TVDB id first.
	if sr.TmdbID <= 0 && sr.TvdbID > 0 {
		found, err := s.TMDB.FindTV(ctx, strconv.FormatInt(sr.TvdbID, 10), "tvdb_id")
		if err != nil {
			return sr, fmt.Errorf("find %s on TMDB: %w", sr.Title, err)
		}
		if len(found) == 0 {
			return sr, fmt.Errorf("TMDB has no series with TVDB id %d (%s)", sr.TvdbID, sr.Title)
		}
		if err := s.DB.Q.SetSeriesTMDB(ctx, dbgen.SetSeriesTMDBParams{ID: sr.ID, TmdbID: int64(found[0].ID)}); err != nil {
			return sr, fmt.Errorf("save the TMDB id of %s: %w", sr.Title, err)
		}
		sr.TmdbID = int64(found[0].ID)
	}
	t, err := s.TMDB.TV(ctx, int(sr.TmdbID))
	if err != nil {
		return sr, fmt.Errorf("refresh %s from TMDB: %w", sr.Title, err)
	}
	if sr.Timezone == "" {
		if z := tmdb.ZoneFor(t.Country()); z != "" {
			_ = s.DB.Q.SetSeriesZone(ctx, dbgen.SetSeriesZoneParams{ID: sr.ID, Timezone: z})
		}
	}
	g, _ := s.Settings.General(ctx)
	genres, _ := json.Marshal(nonNil(t.GenreNames()))
	// Scene titles from the import stay; TMDB's are refreshed.
	var keep []AltTitle
	for _, a := range AltTitles(sr) {
		if a.Season >= 0 {
			keep = append(keep, a)
		}
	}
	tvdb := int64(t.ExternalIDs.TVDbID)
	if tvdb == 0 {
		tvdb = sr.TvdbID
	}
	if err := s.DB.Q.UpdateSeriesMetadata(ctx, dbgen.UpdateSeriesMetadataParams{
		ID: id, TvdbID: tvdb, ImdbID: t.ExternalIDs.IMDbID, Title: t.Name, OriginalTitle: t.OriginalName, SortTitle: SortTitle(t.Name),
		CleanTitle: parser.CleanTitle(t.Name), Year: int64(t.Year()), Overview: t.Overview, TmdbStatus: t.Status,
		Network: t.Network(), Certification: t.Certification(g.Metadata.CertificationCountry), GenresJson: string(genres),
		OriginalLanguage: decision.LanguageFromISO(t.OriginalLanguage), SpokenLanguagesJson: spokenJSON(t.SpokenLanguages),
		AltTitlesJson: altTitlesJSON(t, keep), PosterPath: t.PosterPath, BackdropPath: t.BackdropPath, Rating: t.VoteAverage, Popularity: t.Popularity,
		Runtime: int64(t.Runtime()), RefreshedAt: s.Clock.Now().UnixMilli(),
	}); err != nil {
		return sr, fmt.Errorf("save refreshed series: %w", err)
	}
	if sr, err = s.Get(ctx, id); err != nil {
		return sr, err
	}
	return sr, s.syncEpisodes(ctx, sr, t)
}

// --- matching releases to series and episodes ---

// MatchSeries finds the library series a release is for: by TVDB or TMDB
// id when the indexer gives one, else by title (or alternative title),
// with or without the year.
func (s *Series) MatchSeries(ctx context.Context, p parser.Release, tvdbID, tmdbID int) (dbgen.Series, bool) {
	if tvdbID > 0 {
		if sr, err := s.DB.Q.GetSeriesByTVDB(ctx, int64(tvdbID)); err == nil {
			return sr, true
		}
	}
	if tmdbID > 0 {
		if sr, err := s.DB.Q.GetSeriesByTMDB(ctx, int64(tmdbID)); err == nil {
			return sr, true
		}
	}
	if p.Title == "" {
		return dbgen.Series{}, false
	}
	if rows, err := s.DB.Q.FindSeriesByCleanTitle(ctx, parser.CleanTitle(p.Title)); err == nil && len(rows) > 0 {
		return rows[0], true
	}
	all, err := s.DB.Q.ListAllSeries(ctx)
	if err != nil {
		return dbgen.Series{}, false
	}
	for _, sr := range all {
		if decision.SeriesTitleMatches(p.Title, sr.Title, int(sr.Year), AltTitleNames(sr)) {
			return sr, true
		}
	}
	return dbgen.Series{}, false
}

// Resolve maps a parsed release to the series' episodes. unmapped names
// numbering the series lacks ("S09E01", "episode 140").
func (s *Series) Resolve(ctx context.Context, sr dbgen.Series, p parser.Release) (eps []dbgen.Episode, unmapped string, err error) {
	all, err := s.DB.Q.ListEpisodes(ctx, sr.ID)
	if err != nil {
		return nil, "", err
	}
	byNum := map[[2]int64]dbgen.Episode{}
	byAbs := map[int64][]dbgen.Episode{}
	for _, e := range all {
		byNum[[2]int64{e.SeasonNumber, e.EpisodeNumber}] = e
		if e.AbsoluteNumber > 0 {
			byAbs[e.AbsoluteNumber] = append(byAbs[e.AbsoluteNumber], e)
		}
	}
	scene, _ := s.DB.Q.ListSceneMappings(ctx, sr.ID)
	switch {
	case p.AirDate != "" && (sr.SeriesType == "daily" || len(p.Episodes) == 0):
		for _, e := range all {
			if e.AirDate == p.AirDate {
				eps = append(eps, e)
			}
		}
		if len(eps) == 0 {
			return nil, "episode on " + p.AirDate, nil
		}
		return eps, "", nil
	case len(p.AbsoluteEpisodes) > 0 && (sr.SeriesType == "anime" || len(p.Episodes) == 0):
		for _, a := range p.AbsoluteEpisodes {
			found := false
			for _, m := range scene {
				if m.SceneAbsolute == int64(a) {
					if e, ok := byNum[[2]int64{m.SeasonNumber, m.EpisodeNumber}]; ok {
						eps = append(eps, e)
						found = true
					}
				}
			}
			if !found {
				if es, ok := byAbs[int64(a)]; ok {
					eps = append(eps, es...)
					found = true
				}
			}
			if !found {
				return nil, fmt.Sprintf("episode %d", a), nil
			}
		}
		return uniqueEpisodes(eps), "", nil
	case p.IsMultiSeason && len(p.Seasons) > 0:
		for _, e := range all {
			if slices.Contains(p.Seasons, int(e.SeasonNumber)) {
				eps = append(eps, e)
			}
		}
		if len(eps) == 0 {
			return nil, decision.EpisodeLabel(0, p.Seasons, nil, true), nil
		}
		return eps, "", nil
	case p.IsSeasonPack:
		for _, e := range all {
			if e.SeasonNumber == int64(p.Season) {
				eps = append(eps, e)
			}
		}
		if len(eps) == 0 {
			return nil, fmt.Sprintf("season %d", p.Season), nil
		}
		return eps, "", nil
	}
	if len(p.Episodes) == 0 {
		return nil, "", nil
	}
	for _, n := range p.Episodes {
		season, ep := int64(p.Season), int64(n)
		// Scene numbering (anime seasons as release groups count them).
		for _, m := range scene {
			if m.SceneSeason == season && m.SceneEpisode == ep && m.SceneSeason >= 0 {
				season, ep = m.SeasonNumber, m.EpisodeNumber
				break
			}
		}
		e, ok := byNum[[2]int64{season, ep}]
		if !ok {
			return nil, fmt.Sprintf("S%02dE%02d", p.Season, n), nil
		}
		eps = append(eps, e)
	}
	return uniqueEpisodes(eps), "", nil
}

func uniqueEpisodes(in []dbgen.Episode) []dbgen.Episode {
	seen := map[int64]bool{}
	out := in[:0:0]
	for _, e := range in {
		if !seen[e.ID] {
			seen[e.ID] = true
			out = append(out, e)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].SeasonNumber != out[j].SeasonNumber {
			return out[i].SeasonNumber < out[j].SeasonNumber
		}
		return out[i].EpisodeNumber < out[j].EpisodeNumber
	})
	return out
}

// ParseFor parses a release or file name the way a series reads it.
func ParseFor(title string) parser.Release { return parser.ParseEpisode(title) }

// ExistingFor returns the best file among episodes (the one a release must
// beat to be an upgrade), or nil when none has a file.
func (s *Series) ExistingFor(ctx context.Context, pr decision.Profile, eps []dbgen.Episode) (*decision.ExistingFile, error) {
	var best *decision.ExistingFile
	bestRank := -2
	seen := map[int64]bool{}
	for _, e := range eps {
		if e.FileID == nil || seen[*e.FileID] {
			continue
		}
		seen[*e.FileID] = true
		mf, err := s.DB.Q.GetMediaFile(ctx, *e.FileID)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return nil, err
		}
		ef := ExistingFromRow(mf)
		r, _ := pr.Rank(ef.QualityID)
		if best == nil || r > bestRank || (r == bestRank && ef.CFScore > best.CFScore) {
			best, bestRank = &ef, r
		}
	}
	return best, nil
}

// EpisodeNumbers splits episodes into season, seasons and numbers.
func EpisodeNumbers(eps []dbgen.Episode) (season int, seasons []int, numbers []int, ids []int64) {
	for i, e := range eps {
		if i == 0 {
			season = int(e.SeasonNumber)
		}
		if !slices.Contains(seasons, int(e.SeasonNumber)) {
			seasons = append(seasons, int(e.SeasonNumber))
		}
		numbers = append(numbers, int(e.EpisodeNumber))
		ids = append(ids, e.ID)
	}
	return season, seasons, numbers, ids
}
