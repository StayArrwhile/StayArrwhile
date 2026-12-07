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
	"strconv"
	"strings"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/clock"
	"github.com/stayarrwhile/stayarrwhile/internal/db"
	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/decision"
	"github.com/stayarrwhile/stayarrwhile/internal/events"
	"github.com/stayarrwhile/stayarrwhile/internal/itemlock"
	"github.com/stayarrwhile/stayarrwhile/internal/metadata/tmdb"
	"github.com/stayarrwhile/stayarrwhile/internal/naming"
	"github.com/stayarrwhile/stayarrwhile/internal/parser"
	"github.com/stayarrwhile/stayarrwhile/internal/quality"
	"github.com/stayarrwhile/stayarrwhile/internal/settings"
)

// Events published by the library.
const (
	EventItemAdded   = "item.added"
	EventItemUpdated = "item.updated"
	EventItemDeleted = "item.deleted"
)

// ItemEvent is the payload of item.* events.
type ItemEvent struct {
	Kind  string `json:"kind"`
	ID    int64  `json:"id"`
	Title string `json:"title"`
}

// Films manages the film library.
type Films struct {
	DB       *db.DB
	Clock    clock.Clock
	TMDB     *tmdb.Client
	Settings *settings.Store
	Profiles *Profiles
	Bus      *events.Bus
	Log      *slog.Logger
	// MoveFolder moves a film's folder to another root folder with its
	// files (item 104: the bulk service's job). It returns false when there
	// is nothing on disk to move; nil: the film is just pointed there.
	// dryRun checks it can (a folder of that name may be in the way).
	MoveFolder func(ctx context.Context, kind string, id, rootID int64, dryRun bool) (bool, error)
	// Items is the app's one turn per title (item 157 D-9); a removal
	// takes it (Removing, item 156 M-3).
	Items *itemlock.Locks
}

// Minimum availability values.
var MinimumAvailabilities = []string{"announced", "inCinemas", "released"}

// AvailableAt computes when a film counts as released for searching (unix
// ms; 0 means "already"). Radarr's rule: "released" is the earlier of the
// digital and physical dates, else 90 days after cinemas.
func AvailableAt(minAvail, tmdbStatus, cinema, digital, physical string) int64 {
	day := func(s string) int64 {
		t, err := time.Parse("2006-01-02", s)
		if err != nil {
			return 0
		}
		return t.UnixMilli()
	}
	switch minAvail {
	case "announced":
		return 0
	case "inCinemas":
		if c := day(cinema); c > 0 {
			return c
		}
		fallthrough
	default:
		d, p := day(digital), day(physical)
		switch {
		case d > 0 && p > 0:
			return min(d, p)
		case d > 0:
			return d
		case p > 0:
			return p
		}
		if c := day(cinema); c > 0 {
			return c + int64(90*24*time.Hour/time.Millisecond)
		}
		if tmdbStatus == "Released" {
			return 0
		}
		// Unknown dates and not released: far future until TMDB knows more.
		return day("2100-01-01")
	}
}

var leadingArticle = regexp.MustCompile(`(?i)^(the|a|an)\s+`)

// SortTitle drops a leading article: "The Quiet Year" → "quiet year".
func SortTitle(title string) string {
	return strings.ToLower(leadingArticle.ReplaceAllString(parser.Transliterate(title), ""))
}

// LookupResult is a film found on TMDB (or already in the library).
type LookupResult struct {
	TMDbID       int     `json:"tmdbId"`
	IMDbID       string  `json:"imdbId,omitempty"`
	Title        string  `json:"title"`
	Year         int     `json:"year"`
	Overview     string  `json:"overview"`
	PosterPath   string  `json:"posterPath"`
	BackdropPath string  `json:"backdropPath"`
	Rating       float64 `json:"rating"`
	Popularity   float64 `json:"popularity"`
	Language     string  `json:"originalLanguage"`
	FilmID       int64   `json:"filmId,omitempty"` // set when already in the library
}

var (
	tmdbTerm  = regexp.MustCompile(`(?i)^tmdb:\s*(\d+)$`)
	imdbTerm  = regexp.MustCompile(`(?i)^(?:imdb:\s*)?(tt\d{5,9})$`)
	yearAtEnd = regexp.MustCompile(`^(.*?)[\s(]+((?:19|20)\d{2})\)?$`)
)

// Lookup searches TMDB by title ("Northlight", "Northlight 2024"),
// TMDB id ("tmdb:812001") or IMDb id ("tt1234567").
func (f *Films) Lookup(ctx context.Context, term string) ([]LookupResult, error) {
	term = strings.TrimSpace(term)
	if term == "" {
		return []LookupResult{}, nil
	}
	var results []tmdb.SearchResult
	switch {
	case tmdbTerm.MatchString(term):
		id, _ := strconv.Atoi(tmdbTerm.FindStringSubmatch(term)[1])
		m, err := f.TMDB.Movie(ctx, id)
		if errors.Is(err, tmdb.ErrNotFound) {
			return []LookupResult{}, nil
		}
		if err != nil {
			return nil, err
		}
		results = []tmdb.SearchResult{{ID: m.ID, Title: m.Title, OriginalTitle: m.OriginalTitle, OriginalLanguage: m.OriginalLanguage,
			ReleaseDate: m.ReleaseDate, Overview: m.Overview, PosterPath: m.PosterPath, BackdropPath: m.BackdropPath,
			Popularity: m.Popularity, VoteAverage: m.VoteAverage}}
	case imdbTerm.MatchString(term):
		r, err := f.TMDB.FindByIMDb(ctx, strings.ToLower(imdbTerm.FindStringSubmatch(term)[1]))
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
		r, err := f.TMDB.Search(ctx, q, year)
		if err != nil {
			return nil, err
		}
		if len(r) == 0 && year > 0 {
			if r, err = f.TMDB.Search(ctx, term, 0); err != nil {
				return nil, err
			}
		}
		results = r
	}
	ids, err := f.DB.Q.ListFilmTMDBIDs(ctx)
	if err != nil {
		return nil, fmt.Errorf("list library ids: %w", err)
	}
	have := make(map[int64]int64, len(ids))
	for _, r := range ids {
		have[r.TmdbID] = r.ID
	}
	out := make([]LookupResult, 0, len(results))
	for _, r := range results {
		out = append(out, LookupResult{
			TMDbID: r.ID, Title: r.Title, Year: r.Year(), Overview: r.Overview, PosterPath: r.PosterPath,
			BackdropPath: r.BackdropPath, Rating: r.VoteAverage, Popularity: r.Popularity, Language: r.OriginalLanguage,
			FilmID: have[int64(r.ID)],
		})
	}
	return out, nil
}

// AddFilm is a request to add a film.
type AddFilm struct {
	TMDbID              int
	ProfileID           int64
	RootFolderID        int64
	Monitored           bool
	MinimumAvailability string
	Tags                []int64
	// Path overrides the folder: a film found on disk keeps its own
	// (v0.4.1, item 97).
	Path string
}

// Add fetches a film from TMDB and adds it to the library.
func (f *Films) Add(ctx context.Context, in AddFilm) (dbgen.Film, error) {
	if _, err := f.DB.Q.GetFilmByTMDB(ctx, int64(in.TMDbID)); err == nil {
		return dbgen.Film{}, problem(409, "Already in the library", "This film is already in your library.", "Open it from Films instead.")
	}
	if in.MinimumAvailability == "" {
		in.MinimumAvailability = "released"
	}
	if !contains(MinimumAvailabilities, in.MinimumAvailability) {
		return dbgen.Film{}, &Problem{Status: 422, Title: "Unknown availability", Detail: "Minimum availability must be announced, inCinemas or released.", Fix: "Pick one of the three.", Field: "minimumAvailability"}
	}
	root, err := f.rootFolder(ctx, in.RootFolderID)
	if err != nil {
		return dbgen.Film{}, err
	}
	if in.ProfileID == 0 && root.DefaultProfileID != nil {
		in.ProfileID = *root.DefaultProfileID
	}
	if in.ProfileID == 0 {
		id, err := f.Profiles.DefaultFor(ctx, "film")
		if err != nil {
			return dbgen.Film{}, err
		}
		in.ProfileID = id
	}
	if err := ProfileFor(ctx, f.DB.Q, in.ProfileID, "film"); err != nil {
		return dbgen.Film{}, err
	}
	m, err := f.TMDB.Movie(ctx, in.TMDbID)
	if errors.Is(err, tmdb.ErrNotFound) {
		return dbgen.Film{}, problem(404, "Not on TMDB", fmt.Sprintf("TMDB has no film with id %d.", in.TMDbID), "Search by title instead.")
	}
	if err != nil {
		return dbgen.Film{}, &Problem{Status: 502, Title: "TMDB didn't answer", Detail: err.Error(), Fix: "Check the TMDB API key in Settings · General, then try again."}
	}
	g, _ := f.Settings.General(ctx)
	mm, _ := f.Settings.MediaManagement(ctx)
	dates := m.Dates(g.Metadata.CertificationCountry)
	folder := naming.FilmFolder(mm.FilmPattern, naming.FilmValues(naming.Film{Title: m.Title, Year: m.Year(), TMDbID: m.ID, IMDbID: m.IMDbID}),
		naming.PathOptions{Colon: mm.ColonReplacement})
	full := path.Join(strings.ReplaceAll(root.Path, `\`, "/"), folder)
	if in.Path != "" {
		full = strings.ReplaceAll(in.Path, `\`, "/")
	}
	alt, _ := json.Marshal(nonNil(m.AltTitles()))
	genres, _ := json.Marshal(nonNil(m.GenreNames()))
	now := f.Clock.Now().UnixMilli()
	rootID := root.ID
	film, err := f.DB.Q.CreateFilm(ctx, dbgen.CreateFilmParams{
		TmdbID: int64(m.ID), ImdbID: m.IMDbID, Title: m.Title, OriginalTitle: m.OriginalTitle, SortTitle: SortTitle(m.Title),
		CleanTitle: parser.CleanTitle(m.Title), Year: int64(m.Year()), Overview: m.Overview, Runtime: int64(m.Runtime),
		TmdbStatus: m.Status, Studio: m.Studio(), Certification: dates.Certification, GenresJson: string(genres),
		OriginalLanguage: decision.LanguageFromISO(m.OriginalLanguage), SpokenLanguagesJson: spokenJSON(m.SpokenLanguages), AltTitlesJson: string(alt), PosterPath: m.PosterPath,
		BackdropPath: m.BackdropPath, Rating: m.VoteAverage, Popularity: m.Popularity, Monitored: b2i(in.Monitored),
		ProfileID: in.ProfileID, RootFolderID: &rootID, Path: full, MinimumAvailability: in.MinimumAvailability,
		CinemaRelease: dates.Cinema, DigitalRelease: dates.Digital, PhysicalRelease: dates.Physical,
		AvailableAt: AvailableAt(in.MinimumAvailability, m.Status, dates.Cinema, dates.Digital, dates.Physical),
		AddedAt:     now, RefreshedAt: now,
	})
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			return dbgen.Film{}, problem(409, "Already in the library", "A film with this TMDB id or folder already exists.", "Open it from Films instead.")
		}
		return dbgen.Film{}, fmt.Errorf("add film: %w", err)
	}
	if err := f.SetTags(ctx, film.ID, in.Tags); err != nil {
		return film, err
	}
	f.noteCollection(ctx, film.ID, m)
	f.Log.Info("film added", "film_id", film.ID, "title", film.Title, "year", film.Year, "tmdb_id", film.TmdbID)
	f.Bus.Publish(EventItemAdded, events.Everyone, ItemEvent{Kind: "film", ID: film.ID, Title: film.Title})
	return film, nil
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

func contains(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

func (f *Films) rootFolder(ctx context.Context, id int64) (dbgen.RootFolder, error) {
	roots, err := f.DB.Q.ListRootFolders(ctx)
	if err != nil {
		return dbgen.RootFolder{}, fmt.Errorf("list root folders: %w", err)
	}
	var films []dbgen.RootFolder
	for _, r := range roots {
		if r.Kind == "film" {
			films = append(films, r)
		}
	}
	if id == 0 {
		if len(films) == 0 {
			return dbgen.RootFolder{}, &Problem{Status: 422, Title: "No film folder", Detail: "There's no root folder for films yet.", Fix: "Add one under Settings · Media management.", Field: "rootFolderId"}
		}
		return films[0], nil
	}
	for _, r := range films {
		if r.ID == id {
			return r, nil
		}
	}
	return dbgen.RootFolder{}, &Problem{Status: 422, Title: "Unknown root folder", Detail: "That root folder doesn't exist or isn't for films.", Fix: "Pick a film root folder.", Field: "rootFolderId"}
}

// Get returns one film.
func (f *Films) Get(ctx context.Context, id int64) (dbgen.Film, error) {
	film, err := f.DB.Q.GetFilm(ctx, id)
	return film, notFound(err)
}

// UpdateFilm holds editable film settings.
type UpdateFilm struct {
	Monitored           bool
	ProfileID           int64
	MinimumAvailability string
	WantedEdition       string
	Tags                []int64
	RootFolderID        int64 // 0 keeps the current one
}

// Update changes a film's settings.
func (f *Films) Update(ctx context.Context, id int64, in UpdateFilm) (dbgen.Film, error) {
	film, err := f.Get(ctx, id)
	if err != nil {
		return film, err
	}
	if !contains(MinimumAvailabilities, in.MinimumAvailability) {
		return film, &Problem{Status: 422, Title: "Unknown availability", Detail: "Minimum availability must be announced, inCinemas or released.", Fix: "Pick one of the three.", Field: "minimumAvailability"}
	}
	if err := ProfileFor(ctx, f.DB.Q, in.ProfileID, "film"); err != nil {
		return film, err
	}
	// Another root folder: the film's files move there (item 104), and the
	// move points the film at its new folder once they're there. With
	// nothing on disk to move, it's pointed there now. Nil keeps the folder.
	var rootID *int64
	var p *string
	move := false
	if in.RootFolderID != 0 && (film.RootFolderID == nil || *film.RootFolderID != in.RootFolderID) {
		root, err := f.rootFolder(ctx, in.RootFolderID)
		if err != nil {
			return film, err
		}
		if f.MoveFolder != nil {
			if move, err = f.MoveFolder(ctx, "film", id, root.ID, true); err != nil {
				return film, err
			}
		}
		if !move {
			np := path.Join(strings.ReplaceAll(root.Path, `\`, "/"), path.Base(film.Path))
			rootID, p = &root.ID, &np
		}
	}
	err = f.DB.Q.UpdateFilmSettings(ctx, dbgen.UpdateFilmSettingsParams{
		ID: id, Monitored: b2i(in.Monitored), ProfileID: in.ProfileID, MinimumAvailability: in.MinimumAvailability,
		AvailableAt:   AvailableAt(in.MinimumAvailability, film.TmdbStatus, film.CinemaRelease, film.DigitalRelease, film.PhysicalRelease),
		WantedEdition: strings.TrimSpace(in.WantedEdition), RootFolderID: rootID, Path: p,
	})
	if err != nil {
		return film, fmt.Errorf("update film: %w", err)
	}
	if move {
		if _, err := f.MoveFolder(ctx, "film", id, in.RootFolderID, false); err != nil {
			return film, err
		}
	}
	if in.Tags != nil {
		if err := f.SetTags(ctx, id, in.Tags); err != nil {
			return film, err
		}
	}
	f.Bus.Publish(EventItemUpdated, events.Everyone, ItemEvent{Kind: "film", ID: id, Title: film.Title})
	return f.Get(ctx, id)
}

// SetTags replaces a film's tags.
func (f *Films) SetTags(ctx context.Context, id int64, tags []int64) error {
	if err := f.DB.Q.ClearItemTags(ctx, dbgen.ClearItemTagsParams{ItemKind: "film", ItemID: id}); err != nil {
		return fmt.Errorf("clear tags: %w", err)
	}
	for _, t := range tags {
		if err := f.DB.Q.AddItemTag(ctx, dbgen.AddItemTagParams{ItemKind: "film", ItemID: id, TagID: t}); err != nil {
			return &Problem{Status: 422, Title: "Unknown tag", Detail: fmt.Sprintf("Tag %d doesn't exist.", t), Fix: "Create the tag first.", Field: "tags"}
		}
	}
	return nil
}

// Tags returns a film's tag IDs.
func (f *Films) Tags(ctx context.Context, id int64) ([]int64, error) {
	t, err := f.DB.Q.ItemTags(ctx, dbgen.ItemTagsParams{ItemKind: "film", ItemID: id})
	if err != nil {
		return nil, fmt.Errorf("film tags: %w", err)
	}
	return t, nil
}

// Delete removes a film from the library. Files stay on disk unless the
// importer's recycle step is asked for by the caller.
func (f *Films) Delete(ctx context.Context, id int64) (dbgen.Film, error) {
	film, err := f.Get(ctx, id)
	if err != nil {
		return film, err
	}
	if err := f.DB.Q.ClearItemTags(ctx, dbgen.ClearItemTagsParams{ItemKind: "film", ItemID: id}); err != nil {
		return film, fmt.Errorf("clear tags: %w", err)
	}
	if err := f.DB.Q.ClearPendingForItem(ctx, dbgen.ClearPendingForItemParams{ItemKind: "film", ItemID: id}); err != nil {
		return film, fmt.Errorf("clear pending: %w", err)
	}
	if err := forgetTitle(ctx, f.DB, titleRows{"film", []int64{id}}); err != nil {
		return film, err
	}
	// The film's file record goes with it, the file itself staying on disk
	// unless the caller recycled it: kept, Found on disk took the file as
	// owned and never offered it again (audit R3-5). Series already do this.
	if _, err := f.DB.SQL.ExecContext(ctx, "DELETE FROM media_files WHERE kind = 'film' AND item_id = ?", id); err != nil {
		return film, fmt.Errorf("forget the film's file: %w", err)
	}
	if err := f.DB.Q.DeleteFilm(ctx, id); err != nil {
		return film, fmt.Errorf("delete film: %w", err)
	}
	f.Log.Info("film removed from library", "film_id", id, "title", film.Title)
	f.Bus.Publish(EventItemDeleted, events.Everyone, ItemEvent{Kind: "film", ID: id, Title: film.Title})
	return film, nil
}

// Refresh re-reads a film's metadata from TMDB.
func (f *Films) Refresh(ctx context.Context, id int64) (dbgen.Film, error) {
	film, err := f.Get(ctx, id)
	if err != nil {
		return film, err
	}
	m, err := f.TMDB.Movie(ctx, int(film.TmdbID))
	if err != nil {
		return film, fmt.Errorf("refresh %s from TMDB: %w", film.Title, err)
	}
	g, _ := f.Settings.General(ctx)
	dates := m.Dates(g.Metadata.CertificationCountry)
	alt, _ := json.Marshal(nonNil(m.AltTitles()))
	genres, _ := json.Marshal(nonNil(m.GenreNames()))
	err = f.DB.Q.UpdateFilmMetadata(ctx, dbgen.UpdateFilmMetadataParams{
		ID: id, ImdbID: m.IMDbID, Title: m.Title, OriginalTitle: m.OriginalTitle, SortTitle: SortTitle(m.Title),
		CleanTitle: parser.CleanTitle(m.Title), Year: int64(m.Year()), Overview: m.Overview, Runtime: int64(m.Runtime),
		TmdbStatus: m.Status, Studio: m.Studio(), Certification: dates.Certification, GenresJson: string(genres),
		OriginalLanguage: decision.LanguageFromISO(m.OriginalLanguage), SpokenLanguagesJson: spokenJSON(m.SpokenLanguages), AltTitlesJson: string(alt), PosterPath: m.PosterPath,
		BackdropPath: m.BackdropPath, Rating: m.VoteAverage, Popularity: m.Popularity, CinemaRelease: dates.Cinema,
		DigitalRelease: dates.Digital, PhysicalRelease: dates.Physical,
		AvailableAt: AvailableAt(film.MinimumAvailability, m.Status, dates.Cinema, dates.Digital, dates.Physical),
		RefreshedAt: f.Clock.Now().UnixMilli(),
	})
	if err != nil {
		return film, fmt.Errorf("save refreshed film: %w", err)
	}
	f.noteCollection(ctx, id, m)
	return f.Get(ctx, id)
}

// Item builds the decision-engine view of a film.
func (f *Films) Item(ctx context.Context, film dbgen.Film) (decision.Item, error) {
	it := decision.Item{
		Kind: "film", ID: film.ID, Title: film.Title, Year: int(film.Year), TMDbID: int(film.TmdbID), IMDbID: film.ImdbID,
		RuntimeMin: int(film.Runtime), OriginalLanguage: film.OriginalLanguage, SpokenLanguages: SpokenLanguages(film.SpokenLanguagesJson),
		WantedEdition: film.WantedEdition,
	}
	_ = json.Unmarshal([]byte(film.AltTitlesJson), &it.AltTitles)
	// Other films of the same title (a remake): a release's year must say
	// which (audit R1-10).
	if same, err := f.DB.Q.FindFilmsByCleanTitle(ctx, film.CleanTitle); err == nil {
		for _, o := range same {
			if o.ID != film.ID {
				it.SameTitleYears = append(it.SameTitleYears, int(o.Year))
			}
		}
	}
	// And the films TMDB knows by a title, asked only for a release name
	// with no year (item 149; the client keeps answers for six hours).
	// With no TMDB key there is no TMDB to ask: the library's own films,
	// above, are the whole check, as before TMDB was asked.
	if f.TMDB != nil {
		it.OtherFilms = func(title string) ([]int, error) {
			rs, err := f.TMDB.Search(ctx, title, 0)
			if errors.Is(err, tmdb.ErrNoKey) {
				return nil, nil
			}
			if err != nil {
				return nil, fmt.Errorf("search TMDB for %q: %w", title, err)
			}
			want := parser.CleanTitle(title)
			var years []int
			for _, r := range rs {
				if r.ID != int(film.TmdbID) && (parser.CleanTitle(r.Title) == want || parser.CleanTitle(r.OriginalTitle) == want) {
					years = append(years, r.Year())
				}
			}
			return years, nil
		}
	}
	if film.AvailableAt > 0 {
		it.AvailableFrom = time.UnixMilli(film.AvailableAt).UTC()
	}
	tags, err := f.Tags(ctx, film.ID)
	if err != nil {
		return it, err
	}
	for _, t := range tags {
		it.Tags = append(it.Tags, int(t))
	}
	if film.FileID != nil {
		mf, err := f.DB.Q.GetMediaFile(ctx, *film.FileID)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return it, fmt.Errorf("film file: %w", err)
		}
		if err == nil {
			ef := ExistingFromRow(mf)
			it.Existing = &ef
		}
	}
	return it, nil
}

// ExistingFromRow converts a media file to the engine's view.
func ExistingFromRow(mf dbgen.MediaFile) decision.ExistingFile {
	ef := decision.ExistingFile{
		QualityID: int(mf.QualityID), CFScore: int(mf.CfScore), Size: mf.Size, Edition: mf.Edition, ReleaseGroup: mf.ReleaseGroup,
	}
	ef.Revision.Version = int(mf.RevisionVersion)
	ef.Revision.Real = int(mf.RevisionReal)
	ef.Revision.IsRepack = mf.IsRepack != 0
	ef.Revision = titleWordRevision(mf, ef.Revision)
	_ = json.Unmarshal([]byte(mf.LanguagesJson), &ef.Languages)
	ef.SourceGuessed = FileSourceGuessed(mf.Kind, mf.SceneName, mf.Path, mf.QualityID)
	// Files imported before v0.4.5 kept the group their own name gave, none
	// for a video named without it; the release they came from names it.
	if ef.ReleaseGroup == "" && mf.SceneName != "" {
		if mf.Kind == "episode" {
			ef.ReleaseGroup = parser.ParseEpisodeReleaseGroup(mf.SceneName)
		} else {
			ef.ReleaseGroup = parser.ParseReleaseGroup(mf.SceneName)
		}
	}
	return ef
}

// Existing is ExistingFromRow as a pointer, for decision.CutoffMet.
func Existing(mf dbgen.MediaFile) *decision.ExistingFile {
	ef := ExistingFromRow(mf)
	return &ef
}

// FileSourceGuessed reports whether a library file's quality is only a
// guess: its release name (the scene name, else its own name) doesn't say
// where it came from (Blu-ray, WEB-DL, HDTV…), and its quality is the one
// that name would guess. With a release name, that alone decides: a file
// the app renamed "Northlight (2024) [HDTV-2160p].mkv" carries its guessed
// quality in its new name. A file whose quality came from elsewhere (its
// own name at import, Radarr or Sonarr, its folder) is known, even when it
// is called just "Northlight (2024).mkv". Wherever a file is judged
// against its profile's cutoff, it goes into
// decision.ExistingFile.SourceGuessed.
func FileSourceGuessed(kind, sceneName, path string, qualityID int64) bool {
	name := strings.TrimSpace(sceneName)
	if name == "" {
		name = path[strings.LastIndexAny(path, `/\`)+1:]
	}
	if name == "" {
		return false
	}
	q := parser.ParseQuality(name)
	if kind == "episode" {
		q = parser.ParseEpisodeQuality(name)
	}
	return !q.Named() && int64(q.Quality.ID) == qualityID
}

// CutoffSourceGuessed is FileSourceGuessed for a cutoff check alone: only a
// 2160p's guess changes where it ranks (decision's rankAt), so the names of
// other files aren't parsed (the upgrade search and the Overview check
// every film).
func CutoffSourceGuessed(kind, sceneName, path string, qualityID int64) bool {
	if q, ok := quality.ByID(int(qualityID)); !ok || q.Resolution < 2160 {
		return false
	}
	return FileSourceGuessed(kind, sceneName, path, qualityID)
}
