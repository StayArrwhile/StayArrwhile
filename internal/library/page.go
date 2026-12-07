package library

import (
	"context"
	"fmt"
	"strings"

	"github.com/stayarrwhile/stayarrwhile/internal/parser"
	"github.com/stayarrwhile/stayarrwhile/internal/quality"
)

// FilmRow is one film in the Films grid.
type FilmRow struct {
	ID             int64   `json:"id"`
	TMDbID         int64   `json:"tmdbId"`
	Title          string  `json:"title"`
	Year           int64   `json:"year"`
	PosterPath     string  `json:"posterPath"`
	Monitored      bool    `json:"monitored"`
	ProfileID      int64   `json:"profileId"`
	HasFile        bool    `json:"hasFile"`
	AddedAt        int64   `json:"addedAt"`
	Runtime        int64   `json:"runtime"`
	Rating         float64 `json:"rating"`
	AvailableAt    int64   `json:"availableAt"`
	DigitalRelease string  `json:"digitalRelease"`
	Certification  string  `json:"certification"`
	FileQualityID  int64   `json:"fileQualityId"`
	FileSize       int64   `json:"fileSize"`
	// FileScore is the file's custom-format score: 0 unless PageQuery.Admin.
	FileScore      int64   `json:"fileScore"`
	Progress       float64 `json:"progress"`
	DownloadStatus string  `json:"downloadStatus"`
	// State is downloading | ondisk | unmonitored | wanted | upcoming.
	State string `json:"state"`
	// Misfit: its file doesn't fit its profile (misfit_files). Always false
	// unless PageQuery.Admin.
	Misfit bool `json:"misfit"`
	// LastSearchAt is when it was last searched for (0 = never; v0.1.4).
	LastSearchAt int64 `json:"lastSearchAt"`
}

// PageQuery filters and sorts the Films grid.
type PageQuery struct {
	Search    string
	State     string
	ProfileID int64
	// Phase 9: the file's quality and a TMDB genre.
	QualityID int64
	Genre     string
	// Fit "misfit": only films whose file doesn't fit its profile.
	Fit    string
	Sort   string // title | added | year | rating | size | status | quality | profile
	Dir    string // asc | desc | "" (the column's own default; v0.1.4)
	Offset int
	Limit  int
	Now    int64
	// CertFilter limits the page to films certified one of Certs (the
	// kids filter; an empty list shows nothing).
	CertFilter bool
	Certs      []string
	// IDs limits the page to these films (the library's rows, v0.3.0). Set
	// but empty, it matches nothing.
	IDs []int64
	// NoCount skips counting the matches: a row only needs its first few.
	NoCount bool
	// Admin says the rows are for an owner or admin, the only people told
	// whether a file fits its profile (FilmRow.Misfit) and its score
	// (FilmRow.FileScore). Left false, as for a household member, no row
	// says either: whoever builds a page for someone else gets the safe
	// answer without having to remember to clear it.
	Admin bool
}

// States a film can be in.
var States = []string{"downloading", "ondisk", "wanted", "upcoming", "unmonitored"}

// filmSort is one sortable column: its ORDER BY expression and the
// direction it starts in (v0.1.4, field-notes item 19).
type filmSort struct {
	expr    string
	descend bool
}

// sorts maps a sort key to a fixed expression (never user text in SQL).
// Ties fall back to the title, then the id, so pages never overlap.
var sorts = map[string]filmSort{
	"title":   {"f.sort_title", false},
	"added":   {"f.added_at", true},
	"year":    {"f.year", true},
	"rating":  {"f.rating", true},
	"size":    {"coalesce(mf.size, 0)", true},
	"status":  {"CASE (" + stateExpr + ") WHEN 'downloading' THEN 0 WHEN 'wanted' THEN 1 WHEN 'upcoming' THEN 2 WHEN 'ondisk' THEN 3 ELSE 4 END", false},
	"quality": {qualityRankExpr(), true},
	"profile": {"coalesce(qp.name, '')", false},
}

// qualityRankExpr ranks a film's file quality as the default ladder does
// (worst first); films without a file sort below every quality.
func qualityRankExpr() string {
	var b strings.Builder
	b.WriteString("CASE coalesce(mf.quality_id, -1)")
	for i, q := range quality.All {
		fmt.Fprintf(&b, " WHEN %d THEN %d", q.ID, i+1)
	}
	b.WriteString(" ELSE 0 END")
	return b.String()
}

// orderBy is the ORDER BY for a sort key and direction ("asc", "desc", or
// "" for the column's own default).
func orderBy(key, dir string) (string, bool) {
	s, ok := sorts[key]
	if !ok {
		key, s = "title", sorts["title"]
	}
	desc := s.descend
	switch dir {
	case "asc":
		desc = false
	case "desc":
		desc = true
	}
	d := map[bool]string{false: " ASC", true: " DESC"}[desc]
	if key == "title" {
		return s.expr + d + ", f.id" + d, ok
	}
	return s.expr + d + ", f.sort_title ASC, f.id ASC", ok
}

const stateExpr = `CASE
  WHEN d.id IS NOT NULL THEN 'downloading'
  WHEN f.file_id IS NOT NULL THEN 'ondisk'
  WHEN f.monitored = 0 THEN 'unmonitored'
  WHEN f.available_at <= ? THEN 'wanted'
  ELSE 'upcoming' END`

// misfitExpr is whether a film's file doesn't fit its profile.
const misfitExpr = `EXISTS (SELECT 1 FROM misfit_files mi WHERE mi.file_id = f.file_id AND mi.reasons_json <> '[]')`

// MisfitCount counts the films whose file doesn't fit its profile, that a
// certification filter lets through (certFilter false: every film).
func (f *Films) MisfitCount(ctx context.Context, certFilter bool, certs []string) (int, error) {
	where, args := "1=1", []any{}
	if certFilter {
		where, args = certClause("f.certification", certs)
	}
	var n int
	//nolint:gosec // fixed fragments; values are bound
	if err := f.DB.SQL.QueryRowContext(ctx, "SELECT count(*) FROM films f WHERE "+misfitExpr+" AND "+where, args...).Scan(&n); err != nil {
		return 0, fmt.Errorf("count films that don't fit: %w", err)
	}
	return n, nil
}

// filmFrom is the FROM … WHERE of the Films grid for a query's filters,
// with its arguments.
func filmFrom(q PageQuery) (string, []any) {
	where := []string{"1=1"}
	var wargs []any
	if s := parser.CleanTitle(q.Search); s != "" {
		where = append(where, "f.clean_title LIKE ?")
		wargs = append(wargs, "%"+s+"%")
	}
	if q.State != "" {
		where = append(where, "("+stateExpr+") = ?")
		wargs = append(wargs, q.Now, q.State)
	}
	if q.ProfileID != 0 {
		where = append(where, "f.profile_id = ?")
		wargs = append(wargs, q.ProfileID)
	}
	if q.QualityID != 0 {
		where = append(where, "mf.quality_id = ?")
		wargs = append(wargs, q.QualityID)
	}
	if q.Fit == "misfit" {
		where = append(where, misfitExpr)
	}
	if g := strings.TrimSpace(q.Genre); g != "" {
		where = append(where, "EXISTS (SELECT 1 FROM json_each(f.genres_json) WHERE json_each.value = ?)")
		wargs = append(wargs, g)
	}
	if q.CertFilter {
		c, a := certClause("f.certification", q.Certs)
		where = append(where, c)
		wargs = append(wargs, a...)
	}
	if q.IDs != nil {
		if len(q.IDs) == 0 {
			where = append(where, "1=0")
		} else {
			where = append(where, "f.id IN (?"+strings.Repeat(", ?", len(q.IDs)-1)+")")
			for _, id := range q.IDs {
				wargs = append(wargs, id)
			}
		}
	}
	return `FROM films f
LEFT JOIN media_files mf ON mf.id = f.file_id
LEFT JOIN quality_profiles qp ON qp.id = f.profile_id
LEFT JOIN downloads d ON d.id = (
  SELECT x.id FROM downloads x WHERE x.item_kind = 'film' AND x.item_id = f.id
    AND x.status IN ('queued', 'downloading', 'paused', 'completed', 'importing', 'blocked')
  ORDER BY x.grabbed_at DESC LIMIT 1)
WHERE ` + strings.Join(where, " AND "), wargs
}

// Page returns one page of the Films grid and the total matching. This
// query is written by hand because sqlc's SQLite engine can't bind the
// sort; the ORDER BY comes from a fixed whitelist.
func (f *Films) Page(ctx context.Context, q PageQuery) ([]FilmRow, int, error) {
	order, _ := orderBy(q.Sort, q.Dir)
	if q.Limit <= 0 || q.Limit > 500 {
		q.Limit = 100
	}
	from, wargs := filmFrom(q)
	var total int
	if !q.NoCount {
		if err := f.DB.SQL.QueryRowContext(ctx, "SELECT count(*) "+from, wargs...).Scan(&total); err != nil {
			return nil, 0, fmt.Errorf("count films: %w", err)
		}
	}
	// The status sort repeats stateExpr, which takes the clock too.
	var oargs []any
	if q.Sort == "status" {
		oargs = append(oargs, q.Now)
	}
	score, misfit := "0", "0"
	if q.Admin {
		score, misfit = "coalesce(mf.cf_score, 0)", misfitExpr
	}
	//nolint:gosec // only fixed fragments are joined; values are bound parameters
	query := `SELECT f.id, f.tmdb_id, f.title, f.year, f.poster_path, f.monitored, f.profile_id, f.file_id IS NOT NULL,
  f.added_at, f.runtime, f.rating, f.available_at, f.digital_release, f.certification,
  coalesce(mf.quality_id, 0), coalesce(mf.size, 0), ` + score + `,
  coalesce(d.progress, 0), coalesce(d.status, ''), ` + stateExpr + `, f.last_search_at, ` + misfit + `
` + from + `
ORDER BY ` + order + ` LIMIT ? OFFSET ?`
	all := append(append(append([]any{q.Now}, wargs...), oargs...), q.Limit, q.Offset)
	rows, err := f.DB.SQL.QueryContext(ctx, query, all...)
	if err != nil {
		return nil, 0, fmt.Errorf("list films: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := make([]FilmRow, 0, q.Limit)
	for rows.Next() {
		var r FilmRow
		var mon int64
		if err := rows.Scan(&r.ID, &r.TMDbID, &r.Title, &r.Year, &r.PosterPath, &mon, &r.ProfileID, &r.HasFile,
			&r.AddedAt, &r.Runtime, &r.Rating, &r.AvailableAt, &r.DigitalRelease, &r.Certification,
			&r.FileQualityID, &r.FileSize, &r.FileScore, &r.Progress, &r.DownloadStatus, &r.State, &r.LastSearchAt, &r.Misfit); err != nil {
			return nil, 0, fmt.Errorf("read film row: %w", err)
		}
		r.Monitored = mon != 0
		out = append(out, r)
	}
	return out, total, rows.Err()
}

// WantedIDs lists every wanted film matching a query's filters, in title
// order ("Search all wanted" on the Films page; v0.1.4, item 17).
func (f *Films) WantedIDs(ctx context.Context, q PageQuery) ([]int64, error) {
	q.State = "wanted"
	from, wargs := filmFrom(q)
	//nolint:gosec // only fixed fragments are joined; values are bound parameters
	rows, err := f.DB.SQL.QueryContext(ctx, "SELECT f.id "+from+" ORDER BY f.sort_title, f.id", wargs...)
	if err != nil {
		return nil, fmt.Errorf("list wanted films: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("list wanted films: %w", err)
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// MatchingIDs lists every film the grid's filters match, in title order
// (F29's "Select all N": every match, not only those on screen).
func (f *Films) MatchingIDs(ctx context.Context, q PageQuery) ([]int64, error) {
	from, wargs := filmFrom(q)
	//nolint:gosec // only fixed fragments are joined; values are bound parameters
	rows, err := f.DB.SQL.QueryContext(ctx, "SELECT f.id "+from+" ORDER BY f.sort_title, f.id", wargs...)
	if err != nil {
		return nil, fmt.Errorf("list matching films: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("list matching films: %w", err)
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// Genre is one TMDB genre and how many films have it.
type Genre struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

// Genres lists the genres in the library, most common first (the Films
// filter, phase 9).
func (f *Films) Genres(ctx context.Context) ([]Genre, error) {
	rows, err := f.DB.SQL.QueryContext(ctx, `SELECT g.value, count(*) AS n FROM films, json_each(films.genres_json) AS g
		WHERE g.type = 'text' GROUP BY g.value ORDER BY n DESC, g.value`)
	if err != nil {
		return nil, fmt.Errorf("list genres: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []Genre{}
	for rows.Next() {
		var g Genre
		if err := rows.Scan(&g.Name, &g.Count); err != nil {
			return nil, fmt.Errorf("list genres: %w", err)
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

// certClause is "col IN (?, …)" (upper-cased), or a clause matching nothing.
func certClause(col string, certs []string) (string, []any) {
	if len(certs) == 0 {
		return "1=0", nil
	}
	args := make([]any, len(certs))
	for i, c := range certs {
		args[i] = strings.ToUpper(c)
	}
	return "upper(" + col + ") IN (?" + strings.Repeat(", ?", len(certs)-1) + ")", args
}

// StateCountsFor counts the films a certification filter lets through.
func (f *Films) StateCountsFor(ctx context.Context, now int64, certs []string) (map[string]int, error) {
	c, a := certClause("f.certification", certs)
	//nolint:gosec // fixed fragments; values are bound
	q := `SELECT state, count(*) FROM (SELECT CASE
  WHEN EXISTS (SELECT 1 FROM downloads x WHERE x.item_kind = 'film' AND x.item_id = f.id
      AND x.status IN ('queued', 'downloading', 'paused', 'completed', 'importing', 'blocked')) THEN 'downloading'
  WHEN f.file_id IS NOT NULL THEN 'ondisk'
  WHEN f.monitored = 0 THEN 'unmonitored'
  WHEN f.available_at <= ? THEN 'wanted'
  ELSE 'upcoming' END AS state FROM films f WHERE ` + c + `) GROUP BY state`
	rows, err := f.DB.SQL.QueryContext(ctx, q, append([]any{now}, a...)...)
	if err != nil {
		return nil, fmt.Errorf("count film states: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string]int{}
	for _, st := range States {
		out[st] = 0
	}
	for rows.Next() {
		var st string
		var n int
		if err := rows.Scan(&st, &n); err != nil {
			return nil, err
		}
		out[st] = n
	}
	return out, rows.Err()
}

// StateCounts counts films per state.
func (f *Films) StateCounts(ctx context.Context, now int64) (map[string]int, error) {
	rows, err := f.DB.Q.FilmStateCounts(ctx, now)
	if err != nil {
		return nil, fmt.Errorf("count film states: %w", err)
	}
	out := map[string]int{}
	for _, s := range States {
		out[s] = 0
	}
	for _, r := range rows {
		out[r.State] = int(r.N)
	}
	return out, nil
}
