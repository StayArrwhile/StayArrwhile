package discover

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/users"
)

// Studios and networks (F25, v0.3.0): a row of plain type tiles on
// Discover, one for each of the library's biggest studios (films) and
// networks (series). A tile opens that studio's or network's titles from
// TMDB, as a genre does.
//
// The library keeps each title's studio or network by name. TMDB's lists
// need its id, which comes with the title's details: one cached details
// call per tile the first time, and the id is then remembered for a month,
// so a warm cache means no TMDB call at all.

const (
	// studiosShown is how many tiles each kind gets.
	studiosShown = 6
	// studioTTL is how long a studio's or network's id is remembered.
	studioTTL = 30 * 24 * time.Hour
)

// Studio is a studio (films) or network (series) the library has titles from.
type Studio struct {
	// ID is TMDB's company id (a studio) or network id.
	ID   int    `json:"id"`
	Name string `json:"name"`
	// Kind is film for a studio, series for a network.
	Kind string `json:"kind"`
	// Here is how many of its titles the library has that the viewer may see.
	Here int `json:"here"`
	// Row lists its titles: studio-film-<id> or network-series-<id>.
	Row string `json:"row"`
}

type studioCount struct {
	name   string
	here   int
	tmdbID int
}

// studios lists the library's top studios and networks for a tab.
func (s *Service) studios(ctx context.Context, viewer users.User, kind string) []Studio {
	out := []Studio{}
	for _, k := range []string{"film", "series"} {
		if kind != "all" && kind != k {
			continue
		}
		for _, c := range s.topStudios(ctx, viewer, k) {
			id := s.studioID(ctx, k, c)
			if id <= 0 {
				continue
			}
			prefix := map[string]string{"film": "studio", "series": "network"}[k]
			out = append(out, Studio{ID: id, Name: c.name, Kind: k, Here: c.here, Row: fmt.Sprintf("%s-%s-%d", prefix, k, id)})
		}
	}
	return out
}

// topStudios counts the library's titles by studio or network, biggest
// first, keeping only the titles a kids account may see. One query.
func (s *Service) topStudios(ctx context.Context, viewer users.User, kind string) []studioCount {
	table, col := "films", "studio"
	if kind == "series" {
		table, col = "series", "network"
	}
	where, args := col+" <> ''", []any{}
	if viewer.Role == users.RoleKids {
		certs := users.AllowedCerts(s.Users.Country(ctx), viewer.MaxCertification)
		if len(certs) == 0 {
			return nil
		}
		where += " AND upper(certification) IN (?" + strings.Repeat(", ?", len(certs)-1) + ")"
		for _, c := range certs {
			args = append(args, strings.ToUpper(c))
		}
	}
	args = append(args, studiosShown)
	//nolint:gosec // table and column are one of two fixed pairs; values are bound
	rows, err := s.DB.SQL.QueryContext(ctx, "SELECT "+col+", count(*) AS n, max(tmdb_id) FROM "+table+
		" WHERE "+where+" GROUP BY "+col+" ORDER BY n DESC, "+col+" LIMIT ?", args...)
	if err != nil {
		return nil
	}
	defer func() { _ = rows.Close() }()
	var out []studioCount
	for rows.Next() {
		var c studioCount
		if err := rows.Scan(&c.name, &c.here, &c.tmdbID); err != nil {
			return nil
		}
		out = append(out, c)
	}
	if rows.Err() != nil {
		return nil
	}
	return out
}

func studioKey(kind, name string) string {
	return "discover:studio:" + kind + ":" + strings.ToLower(strings.TrimSpace(name))
}

func studioNameKey(kind string, id int) string {
	return "discover:studio-name:" + kind + ":" + strconv.Itoa(id)
}

// studioID finds TMDB's id for a studio or network by name: remembered, or
// read from the details of one of its titles in the library.
func (s *Service) studioID(ctx context.Context, kind string, c studioCount) int {
	cache := s.TMDB.Cache
	if cache != nil {
		if b, ok := cache.Get(ctx, studioKey(kind, c.name)); ok {
			id, _ := strconv.Atoi(string(b))
			return id // 0: looked up before and not found
		}
	}
	id, known := 0, false
	if kind == "series" {
		if tv, err := s.TMDB.TV(ctx, c.tmdbID); err == nil {
			known = true
			for _, n := range tv.Networks {
				if strings.EqualFold(n.Name, c.name) {
					id = n.ID
					break
				}
			}
			if id == 0 && len(tv.Networks) > 0 {
				id = tv.Networks[0].ID
			}
		}
	} else if m, err := s.TMDB.Movie(ctx, c.tmdbID); err == nil {
		known = true
		for _, pc := range m.ProductionCompanies {
			if strings.EqualFold(pc.Name, c.name) {
				id = pc.ID
				break
			}
		}
		if id == 0 && len(m.ProductionCompanies) > 0 {
			id = m.ProductionCompanies[0].ID
		}
	}
	if known && cache != nil {
		// TMDB answered: remember the id (or that there is none) and the name.
		cache.Put(ctx, studioKey(kind, c.name), []byte(strconv.Itoa(id)), studioTTL)
		if id > 0 {
			cache.Put(ctx, studioNameKey(kind, id), []byte(c.name), studioTTL)
		}
	}
	return id
}

// studioName is the name to head a studio's or network's row with.
func (s *Service) studioName(ctx context.Context, kind string, id int) string {
	if s.TMDB.Cache != nil {
		if b, ok := s.TMDB.Cache.Get(ctx, studioNameKey(kind, id)); ok && len(b) > 0 {
			return string(b)
		}
	}
	if kind == "series" {
		return "From this network"
	}
	return "From this studio"
}
