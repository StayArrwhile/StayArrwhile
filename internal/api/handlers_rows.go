package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"

	apigen "github.com/stayarrwhile/stayarrwhile/internal/api/gen"
	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/library"
	"github.com/stayarrwhile/stayarrwhile/internal/quality"
	"github.com/stayarrwhile/stayarrwhile/internal/users"
)

// The library as rows (F25, v0.3.0): Films, Series and Music open on a few
// rows that answer "what's new?" and "what's stuck?" before "do I have X?".
// Each row is capped, so a page costs a handful of queries however big the
// library is, never one per poster. The harbour words (Docked, At sea,
// Wanted) are the server's, so every page says the same thing.

const (
	// rowCap is the most cards a row carries.
	rowCap = 20
	// genreRows is how many "top genre" rows a page gets, and thinRow the
	// fewest titles a genre needs to earn one.
	genreRows = 3
	thinRow   = 3
	// inTheLibrary names the one row a library gets when it has titles and
	// nothing for any other row.
	inTheLibrary = "In the library"
)

// GetLibraryRows implements GET /library/rows.
func (s *Server) GetLibraryRows(w http.ResponseWriter, r *http.Request, params apigen.GetLibraryRowsParams) {
	page := map[apigen.GetLibraryRowsParamsKind]string{"film": users.PageFilms, "series": users.PageSeries, "music": users.PageMusic}[params.Kind]
	if page == "" {
		problem(w, http.StatusUnprocessableEntity, "Films, series or music", "Pick films, series or music.", "")
		return
	}
	p, ok := s.requirePage(w, r, page)
	if !ok {
		return
	}
	ctx := r.Context()
	vf := s.viewFilter(ctx, p)
	var out apigen.LibraryRows
	var err error
	switch params.Kind {
	case "film":
		out, err = s.filmRows(ctx, vf)
	case "series":
		out, err = s.seriesRows(ctx, vf)
	default:
		if !s.musicReady(w) {
			return
		}
		out, err = s.musicRows(ctx)
	}
	if err != nil {
		s.fail(w, r, "build the library's rows", err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// newCard is a card with nothing said about it yet.
func newCard(kind string, id int64, title, href string) apigen.LibraryCard {
	return apigen.LibraryCard{Kind: apigen.LibraryCardKind(kind), Id: id, Title: title, Href: href,
		Tone: "idle", Progress: -1, AtWord: apigen.LibraryCardAtWordEmpty}
}

// atSea marks a card as downloading, with how far along it is.
func atSea(c *apigen.LibraryCard, progress float64) {
	c.Progress = float32(progress)
	say(c, badgeAtSea(progress))
}

// docked marks a card as arrived. That is an event, not a state (item
// 107): the card is "● Here" (quiet in the library's rows) and the line
// under it says "Docked 2 h ago", or "Upgraded 2 h ago" when it replaced a
// copy.
func docked(c *apigen.LibraryCard, event string, at int64) {
	say(c, badgeHere)
	c.At, c.AtWord = at, apigen.LibraryCardAtWordDocked
	if event == "upgraded" {
		c.AtWord = apigen.LibraryCardAtWordUpgraded
	}
}

func qualityName(id int64) string {
	if q, ok := quality.ByID(int(id)); ok {
		return q.Name
	}
	return ""
}

func count(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return strconv.Itoa(n) + " " + many
}

func addRow(out *apigen.LibraryRows, id, title, note, more, shape string, items []apigen.LibraryCard) {
	if len(items) == 0 {
		return
	}
	if len(items) > rowCap {
		items = items[:rowCap]
	}
	// The library's own rows: "● Here" is the usual case, so it is quiet.
	items = quiet(items)
	out.Rows = append(out.Rows, apigen.LibraryRow{Id: id, Title: title, Note: note, More: more,
		Shape: apigen.LibraryRowShape(shape), Items: items})
}

// --- films ---

// filmCard says where a film stands, from its row on the Films grid.
func (s *Server) filmCard(f library.FilmRow) apigen.LibraryCard {
	c := newCard("film", f.ID, f.Title, titleHref("film", f.TMDbID))
	c.PosterPath, c.Year, c.Playable, c.TmdbId = f.PosterPath, f.Year, f.HasFile, f.TMDbID
	switch f.State {
	case "downloading":
		atSea(&c, f.Progress)
	case "ondisk":
		say(&c, badgeHere)
		c.Meta = quality.Words(qualityName(f.FileQualityID))
	case "wanted":
		say(&c, badgeWanted)
		if f.HasFile {
			c.Meta = "upgrade wanted"
		}
		c.At, c.AtWord = f.LastSearchAt, apigen.LibraryCardAtWordSearched
	case "upcoming":
		say(&c, badgeOut(f.AvailableAt, s.zone()))
	default:
		say(&c, badgeNotFollowed)
	}
	return c
}

func (s *Server) filmRows(ctx context.Context, vf users.Filter) (apigen.LibraryRows, error) {
	now := s.Clock.Now().UnixMilli()
	out := apigen.LibraryRows{Kind: "film", Counts: map[string]int{}, Rows: []apigen.LibraryRow{}}
	base := library.PageQuery{Now: now, Limit: rowCap, NoCount: true, Sort: "added"}
	var counts map[string]int
	var err error
	if !vf.Unlimited() {
		base.CertFilter, base.Certs = true, users.AllowedCerts(vf.Country, vf.Limit)
		counts, err = s.Films.StateCountsFor(ctx, now, base.Certs)
	} else {
		counts, err = s.Films.StateCounts(ctx, now)
	}
	if err != nil {
		return out, err
	}
	for _, n := range counts {
		out.Counts["total"] += n
	}
	out.Counts["wanted"], out.Counts["atSea"], out.Counts["upcoming"] = counts["wanted"], counts["downloading"], counts["upcoming"]
	page := func(q library.PageQuery) []library.FilmRow {
		rows, _, err := s.Films.Page(ctx, q)
		if err != nil {
			s.log.Warn("library rows: read films", "err", err)
			return nil
		}
		return rows
	}

	// Just docked, and Recently upgraded: the newest arrivals, one card a film.
	hist, _ := s.DB.Q.RecentImportHistory(ctx, dbgen.RecentImportHistoryParams{ItemKind: "film", Lim: 200})
	latest := map[int64]dbgen.RecentImportHistoryRow{}
	var order, upgraded []int64
	for _, h := range hist {
		if _, seen := latest[h.ItemID]; seen {
			continue
		}
		latest[h.ItemID] = h
		if len(order) < rowCap {
			order = append(order, h.ItemID)
		}
		if h.Event == "upgraded" && len(upgraded) < rowCap {
			upgraded = append(upgraded, h.ItemID)
		}
	}
	ids := append(append([]int64{}, order...), upgraded...)
	byID := map[int64]library.FilmRow{}
	if len(ids) > 0 {
		q := base
		q.IDs, q.Limit = ids, len(ids)
		for _, f := range page(q) {
			byID[f.ID] = f
		}
	}
	arrivals := func(ids []int64) []apigen.LibraryCard {
		var cards []apigen.LibraryCard
		for _, id := range ids {
			f, ok := byID[id]
			if !ok {
				continue // deleted since, or above a kids account's limit
			}
			c := s.filmCard(f)
			h := latest[id]
			docked(&c, h.Event, h.At)
			c.Meta = quality.Words(qualityName(h.QualityID))
			cards = append(cards, c)
		}
		return cards
	}
	addRow(&out, "docked", "Just docked", "", "/films?sort=added", "poster", arrivals(order))

	// At sea and wanted: what is moving, then what is stuck, then what isn't out.
	var sea []apigen.LibraryCard
	for _, state := range []string{"downloading", "wanted", "upcoming"} {
		if counts[state] == 0 || len(sea) >= rowCap {
			continue
		}
		q := base
		q.State = state
		for _, f := range page(q) {
			sea = append(sea, s.filmCard(f))
		}
	}
	var notes []string
	if n := counts["downloading"]; n > 0 {
		notes = append(notes, fmt.Sprintf("%d at sea", n))
	}
	if n := counts["wanted"]; n > 0 {
		notes = append(notes, fmt.Sprintf("%d wanted", n))
	}
	if n := counts["upcoming"]; n > 0 {
		notes = append(notes, fmt.Sprintf("%d not out yet", n))
	}
	addRow(&out, "sea", "At sea and wanted", strings.Join(notes, " · "), "/films?state=wanted", "poster", sea)

	addRow(&out, "upgraded", "Recently upgraded", "", "", "poster", arrivals(upgraded))

	// Collections (v0.3.2): the ones the library has films of. A row of
	// collections alone doesn't make the page: see the fallback below.
	collections := s.collectionCards(ctx, vf)
	before := len(out.Rows)
	addRow(&out, "collections", "Collections", count(len(collections), "collection", "collections"), "", "poster", collections)
	ownRows := func() int {
		if len(out.Rows) > before {
			return len(out.Rows) - 1
		}
		return len(out.Rows)
	}

	// The top genres, newest first in each.
	genres, _ := s.Films.Genres(ctx)
	shown := 0
	for _, g := range genres {
		if shown >= genreRows || g.Count < thinRow {
			break
		}
		q := base
		q.Genre = g.Name
		var cards []apigen.LibraryCard
		for _, f := range page(q) {
			cards = append(cards, s.filmCard(f))
		}
		if len(cards) < thinRow {
			continue
		}
		note := ""
		if vf.Unlimited() {
			note = count(g.Count, "film", "films")
		}
		addRow(&out, "genre-"+g.Name, g.Name, note, "/films?genre="+url.QueryEscape(g.Name), "poster", cards)
		shown++
	}
	// A library with films and nothing for any row above (a few films, none
	// new, wanted or moving): the newest, so the page is never "no films".
	if ownRows() == 0 && out.Counts["total"] > 0 {
		var cards []apigen.LibraryCard
		for _, f := range page(base) {
			cards = append(cards, s.filmCard(f))
		}
		// Ahead of Collections, when that is the only other row.
		rest := out.Rows
		out.Rows = []apigen.LibraryRow{}
		addRow(&out, "all", inTheLibrary, "", "/films?sort=title", "poster", cards)
		out.Rows = append(out.Rows, rest...)
	}
	return out, nil
}

// collectionCards are the collections in the library, as the viewer may
// see them: the ones it has two or more films of, the fullest first. (One
// film of a collection is a film; its page says what else belongs with it.)
func (s *Server) collectionCards(ctx context.Context, vf users.Filter) []apigen.LibraryCard {
	films, err := s.DB.Q.ListFilmsInCollections(ctx)
	if err != nil || len(films) == 0 {
		return nil
	}
	type group struct {
		here   int
		poster string
	}
	groups := map[int64]*group{}
	for _, f := range films {
		if !vf.Unlimited() && !vf.Allows(f.Certification) {
			continue
		}
		g := groups[f.CollectionID]
		if g == nil {
			g = &group{poster: f.PosterPath} // the newest film's, for a collection without a poster
			groups[f.CollectionID] = g
		}
		g.here++
	}
	rows, err := s.DB.Q.ListCollections(ctx)
	if err != nil {
		return nil
	}
	type entry struct {
		card  apigen.LibraryCard
		here  int
		total int
	}
	var list []entry
	for _, c := range rows {
		g := groups[c.TmdbID]
		if g == nil {
			continue
		}
		total := len(library.CollectionParts(c))
		if total < g.here {
			total = g.here
		}
		if g.here < 2 {
			continue
		}
		card := newCard("collection", c.TmdbID, library.CollectionName(c.Name), "/collection/"+strconv.FormatInt(c.TmdbID, 10))
		card.PosterPath, card.BackdropPath = c.PosterPath, c.BackdropPath
		if card.PosterPath == "" {
			card.PosterPath = g.poster
		}
		// "In the library", not "here": a film counts when it is followed
		// or has a file, and "here" everywhere else means there is a file.
		if g.here >= total {
			sayCount(&card, "ok", fmt.Sprintf("All %d", total))
		} else {
			sayCount(&card, "idle", fmt.Sprintf("%d of %d", g.here, total))
		}
		card.Meta = "films in the library"
		list = append(list, entry{card, g.here, total})
	}
	sort.SliceStable(list, func(i, j int) bool {
		if list[i].here != list[j].here {
			return list[i].here > list[j].here
		}
		return list[i].card.Title < list[j].card.Title
	})
	cards := make([]apigen.LibraryCard, 0, len(list))
	for _, e := range list {
		cards = append(cards, e.card)
	}
	return cards
}

// --- series ---

// seriesCard says where a series stands, from its row on the Series grid.
func seriesCard(r apigen.SeriesRow, sr dbgen.Series) apigen.LibraryCard {
	c := newCard("series", r.Id, r.Title, titleHref("series", sr.TmdbID))
	c.PosterPath, c.BackdropPath, c.Year, c.Playable, c.TmdbId = r.PosterPath, sr.BackdropPath, r.Year, r.OnDisk > 0, sr.TmdbID
	switch r.State {
	case "downloading":
		atSea(&c, float64(r.Progress))
		c.Meta = count(r.Downloading, "episode", "episodes")
	case "wanted":
		say(&c, badgeWanted)
		c.Meta = count(r.Missing, "episode missing", "episodes missing")
		c.At, c.AtWord = r.LastSearchAt, apigen.LibraryCardAtWordSearched
	case "upcoming":
		say(&c, badgeNotOutYet)
	case "unmonitored":
		say(&c, badgeNotFollowed)
	default:
		say(&c, badgeHere)
		c.Meta = fmt.Sprintf("%d of %d episodes", r.OnDisk, r.Episodes)
	}
	return c
}

func (s *Server) seriesRows(ctx context.Context, vf users.Filter) (apigen.LibraryRows, error) {
	now := s.Clock.Now().UnixMilli()
	out := apigen.LibraryRows{Kind: "series", Counts: map[string]int{}, Rows: []apigen.LibraryRow{}}
	list, series, err := s.seriesList(ctx, vf)
	if err != nil {
		return out, err
	}
	rows := map[int64]apigen.SeriesRow{}
	for _, r := range list.Items {
		rows[r.Id] = r
		out.Counts["episodes"] += r.Episodes
		out.Counts["missing"] += r.Missing
	}
	out.Counts["total"] = len(list.Items)
	out.Counts["wanted"], out.Counts["atSea"], out.Counts["upcoming"] = list.Counts["wanted"], list.Counts["downloading"], list.Counts["upcoming"]

	// Just docked, and Recently upgraded: the newest episodes in, one card a series.
	hist, _ := s.DB.Q.RecentImportHistory(ctx, dbgen.RecentImportHistoryParams{ItemKind: "episode", Lim: 400})
	seen := map[int64]bool{}
	var justDocked, upgraded []apigen.LibraryCard
	for _, h := range hist {
		r, ok := rows[h.SeriesID]
		if !ok || seen[h.SeriesID] {
			continue
		}
		seen[h.SeriesID] = true
		c := seriesCard(r, series[r.Id])
		docked(&c, h.Event, h.At)
		var data struct {
			Label string `json:"label"`
		}
		_ = json.Unmarshal([]byte(h.DataJson), &data)
		c.Meta = data.Label
		if len(justDocked) < rowCap {
			justDocked = append(justDocked, c)
		}
		if h.Event == "upgraded" && len(upgraded) < rowCap {
			if q := qualityName(h.QualityID); q != "" {
				c.Meta = "Now " + q
			}
			upgraded = append(upgraded, c)
		}
	}
	addRow(&out, "docked", "Just docked", "", "/series?sort=title", "poster", justDocked)

	// At sea and wanted: what is moving, then the series with the most missing.
	var moving, wanted []apigen.LibraryCard
	for _, r := range list.Items {
		switch r.State {
		case "downloading":
			moving = append(moving, seriesCard(r, series[r.Id]))
		case "wanted":
			wanted = append(wanted, seriesCard(r, series[r.Id]))
		}
	}
	sort.SliceStable(wanted, func(i, j int) bool { return rows[wanted[i].Id].Missing > rows[wanted[j].Id].Missing })
	var notes []string
	if len(moving) > 0 {
		notes = append(notes, fmt.Sprintf("%d at sea", len(moving)))
	}
	if len(wanted) > 0 {
		notes = append(notes, fmt.Sprintf("%d with episodes missing", len(wanted)))
	}
	addRow(&out, "sea", "At sea and wanted", strings.Join(notes, " · "), "/series?state=wanted", "poster", append(moving, wanted...))

	// Next episodes: one still a series (its next episode), soonest first.
	next, _ := s.DB.Q.NextEpisodes(ctx, dbgen.NextEpisodesParams{Now: now, Lim: 400})
	seen = map[int64]bool{}
	var stills []apigen.LibraryCard
	for _, e := range next {
		r, ok := rows[e.SeriesID]
		if !ok || seen[e.SeriesID] || !r.Monitored || len(stills) >= rowCap {
			continue
		}
		seen[e.SeriesID] = true
		c := seriesCard(r, series[r.Id])
		c.Tone, c.Badge = "idle", "" // the episode's airing time is its badge
		c.Progress = -1
		c.Meta = fmt.Sprintf("S%dE%d", e.SeasonNumber, e.EpisodeNumber)
		if e.Title != "" {
			c.Meta += " · " + e.Title
		}
		c.At, c.AtWord = e.AirDateUtc, apigen.LibraryCardAtWordAirs
		stills = append(stills, c)
	}
	addRow(&out, "next", "Next episodes", "", "", "still", stills)

	addRow(&out, "upgraded", "Recently upgraded", "", "", "poster", upgraded)

	// The top genres, the newest series first in each.
	byGenre := map[string][]int64{}
	for _, r := range list.Items {
		var gs []string
		_ = json.Unmarshal([]byte(series[r.Id].GenresJson), &gs)
		for _, g := range gs {
			byGenre[g] = append(byGenre[g], r.Id)
		}
	}
	names := make([]string, 0, len(byGenre))
	for g := range byGenre {
		names = append(names, g)
	}
	sort.Slice(names, func(i, j int) bool {
		if len(byGenre[names[i]]) != len(byGenre[names[j]]) {
			return len(byGenre[names[i]]) > len(byGenre[names[j]])
		}
		return names[i] < names[j]
	})
	for i, g := range names {
		ids := byGenre[g]
		if i >= genreRows || len(ids) < thinRow {
			break
		}
		sort.SliceStable(ids, func(a, b int) bool { return series[ids[a]].AddedAt > series[ids[b]].AddedAt })
		var cards []apigen.LibraryCard
		for _, id := range ids {
			if len(cards) >= rowCap {
				break
			}
			cards = append(cards, seriesCard(rows[id], series[id]))
		}
		addRow(&out, "genre-"+g, g, strconv.Itoa(len(ids))+" series", "", "poster", cards)
	}
	if len(out.Rows) == 0 && len(list.Items) > 0 {
		ids := make([]int64, 0, len(list.Items))
		for _, r := range list.Items {
			ids = append(ids, r.Id)
		}
		sort.SliceStable(ids, func(a, b int) bool { return series[ids[a]].AddedAt > series[ids[b]].AddedAt })
		var cards []apigen.LibraryCard
		for _, id := range ids {
			if len(cards) >= rowCap {
				break
			}
			cards = append(cards, seriesCard(rows[id], series[id]))
		}
		addRow(&out, "all", inTheLibrary, "", "/series?sort=title", "poster", cards)
	}
	return out, nil
}

// --- music ---

func (s *Server) musicRows(ctx context.Context) (apigen.LibraryRows, error) {
	out := apigen.LibraryRows{Kind: "music", Counts: map[string]int{}, Rows: []apigen.LibraryRow{}}
	artists, err := s.Music.List(ctx)
	if err != nil {
		return out, err
	}
	out.Counts["total"] = len(artists)
	for _, a := range artists {
		out.Counts["albums"] += a.Albums
	}
	albumHref := func(artist, album int64) string {
		return "/music/" + strconv.FormatInt(artist, 10) + "?album=" + strconv.FormatInt(album, 10)
	}

	// Just docked: the newest albums in.
	arrived, _ := s.DB.Q.RecentAlbumArrivals(ctx, 120)
	seen := map[int64]bool{}
	var justDocked []apigen.LibraryCard
	for _, a := range arrived {
		if seen[a.AlbumID] || len(justDocked) >= rowCap {
			continue
		}
		seen[a.AlbumID] = true
		c := newCard("album", a.AlbumID, a.AlbumTitle, albumHref(a.ArtistID, a.AlbumID))
		c.CoverAlbumId, c.Meta, c.Playable = a.AlbumID, a.ArtistName, true
		docked(&c, a.Event, a.At)
		justDocked = append(justDocked, c)
	}
	addRow(&out, "docked", "Just docked", "", "", "square", justDocked)

	// At sea and wanted: albums on their way, then the ones still to find.
	// Only the first few get a card; the counts are of them all.
	wanted, atSeaN, wantedN, _ := s.Music.WantedTop(ctx, rowCap)
	out.Counts["atSea"], out.Counts["wanted"] = atSeaN, wantedN
	var moving, missing []apigen.LibraryCard
	for _, al := range wanted {
		c := newCard("album", al.ID, al.Title, albumHref(al.ArtistID, al.ID))
		c.Year, c.Meta = int64(al.Year), al.ArtistName
		if al.Cover {
			c.CoverAlbumId = al.ID
		}
		switch al.State {
		case "downloading":
			atSea(&c, al.Progress)
			moving = append(moving, c)
		case "blocked":
			say(&c, badgeNeedsYou)
			missing = append(missing, c)
		case "partial":
			say(&c, badgePartlyHere)
			c.At, c.AtWord = al.LastSearchAt, apigen.LibraryCardAtWordSearched
			missing = append(missing, c)
		default:
			say(&c, badgeWanted)
			c.At, c.AtWord = al.LastSearchAt, apigen.LibraryCardAtWordSearched
			missing = append(missing, c)
		}
	}
	var notes []string
	if n := out.Counts["atSea"]; n > 0 {
		notes = append(notes, fmt.Sprintf("%d at sea", n))
	}
	if n := out.Counts["wanted"]; n > 0 {
		notes = append(notes, fmt.Sprintf("%d wanted", n))
	}
	addRow(&out, "sea", "At sea and wanted", strings.Join(notes, " · "), "/music?missing=1", "square", append(moving, missing...))

	// The top genres, as rows of artists.
	rows := map[int64]library.ArtistRow{}
	for _, a := range artists {
		rows[a.ID] = a
	}
	all, _ := s.DB.Q.ListArtists(ctx)
	byGenre := map[string][]int64{}
	added := map[int64]int64{}
	for _, a := range all {
		added[a.ID] = a.AddedAt
		var gs []string
		_ = json.Unmarshal([]byte(a.GenresJson), &gs)
		for _, g := range gs {
			byGenre[g] = append(byGenre[g], a.ID)
		}
	}
	names := make([]string, 0, len(byGenre))
	for g := range byGenre {
		names = append(names, g)
	}
	sort.Slice(names, func(i, j int) bool {
		if len(byGenre[names[i]]) != len(byGenre[names[j]]) {
			return len(byGenre[names[i]]) > len(byGenre[names[j]])
		}
		return names[i] < names[j]
	})
	for i, g := range names {
		ids := byGenre[g]
		if i >= genreRows || len(ids) < thinRow {
			break
		}
		sort.SliceStable(ids, func(a, b int) bool { return added[ids[a]] > added[ids[b]] })
		var cards []apigen.LibraryCard
		for _, id := range ids {
			a, ok := rows[id]
			if !ok || len(cards) >= rowCap {
				continue
			}
			cards = append(cards, artistCard(a))
		}
		addRow(&out, "genre-"+g, strings.ToUpper(g[:1])+g[1:], count(len(ids), "artist", "artists"), "", "square", cards)
	}
	if len(out.Rows) == 0 && len(artists) > 0 {
		newest := append([]library.ArtistRow(nil), artists...)
		sort.SliceStable(newest, func(a, b int) bool { return added[newest[a].ID] > added[newest[b].ID] })
		var cards []apigen.LibraryCard
		for _, a := range newest {
			if len(cards) >= rowCap {
				break
			}
			cards = append(cards, artistCard(a))
		}
		addRow(&out, "all", inTheLibrary, "", "", "square", cards)
	}
	return out, nil
}

// artistCard says where an artist stands, from their row on the Music grid.
func artistCard(a library.ArtistRow) apigen.LibraryCard {
	c := newCard("artist", a.ID, a.Name, "/music/"+strconv.FormatInt(a.ID, 10))
	c.CoverAlbumId, c.Playable = a.CoverAlbum, a.TrackFiles > 0
	c.Meta = fmt.Sprintf("%d of %s", a.OnDisk, count(a.Albums, "album", "albums"))
	switch {
	case a.Tracks > 0 && a.TrackFiles == a.Tracks:
		say(&c, badgeHere)
	case a.TrackFiles > 0:
		say(&c, badgePartlyHere)
	case !a.Monitored:
		say(&c, badgeNotFollowed)
	default:
		say(&c, badgeWanted)
	}
	return c
}
