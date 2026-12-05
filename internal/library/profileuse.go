package library

import (
	"context"
	"fmt"
	"strings"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
)

// ProfileUse is everything that holds a quality profile (field notes item
// 95): titles, open requests, the people allowed to request with it, and
// the defaults that name it. A profile in use can't be deleted until they
// move to another one.
type ProfileUse struct {
	ID       int64    `json:"id"`
	Name     string   `json:"name"`
	Kind     string   `json:"kind"`
	Films    int      `json:"films"`
	Series   int      `json:"series"`
	Artists  int      `json:"artists"`
	Requests int      `json:"requests"`
	People   []string `json:"people"`
	Defaults []string `json:"defaults"`
	// Last: the only film and series profile (or the only music profile)
	// left. New titles need one, so it stays.
	Last bool `json:"last"`
}

// InUse reports whether anything holds the profile.
func (u ProfileUse) InUse() bool {
	return u.Films+u.Series+u.Artists+u.Requests > 0 || len(u.People) > 0 || len(u.Defaults) > 0
}

// Words says what holds the profile: "3 series and the films default use
// this profile", "1 film uses this profile, and Sam may request with it".
func (u ProfileUse) Words() string {
	var uses []string
	counted := 0
	for _, c := range []struct {
		n          int
		one, other string
	}{{u.Films, "film", "films"}, {u.Series, "series", "series"}, {u.Artists, "artist", "artists"}, {u.Requests, "open request", "open requests"}} {
		if c.n > 0 {
			uses = append(uses, plural(c.n, c.one, c.other))
			counted += c.n
		}
	}
	uses = append(uses, u.Defaults...)
	var out string
	if len(uses) > 0 {
		verb := "use"
		if len(uses) == 1 && counted <= 1 {
			verb = "uses"
		}
		out = andList(uses) + " " + verb + " this profile"
	}
	if len(u.People) > 0 {
		who := andList(u.People)
		if len(u.People) > 3 {
			who = fmt.Sprintf("%d people", len(u.People))
		}
		if out != "" {
			out += ", and "
		}
		out += who + " may request with it"
	}
	return out
}

func plural(n int, one, other string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, other)
}

// andList joins "a", "b" and "c" as "a, b and c".
func andList(xs []string) string {
	switch len(xs) {
	case 0:
		return ""
	case 1:
		return xs[0]
	}
	return strings.Join(xs[:len(xs)-1], ", ") + " and " + xs[len(xs)-1]
}

// videoKind: film and series profiles serve either; music ones only music.
func videoKind(kind string) bool { return kind != "music" }

// Usage gathers what holds a profile.
func (p *Profiles) Usage(ctx context.Context, id int64) (ProfileUse, error) {
	row, err := p.DB.Q.GetQualityProfile(ctx, id)
	if err != nil {
		return ProfileUse{}, notFound(err)
	}
	u := ProfileUse{ID: id, Name: row.Name, Kind: row.Kind, People: []string{}, Defaults: []string{}}
	count := func(f func(context.Context, int64) (int64, error), what string) (int, error) {
		n, err := f(ctx, id)
		if err != nil {
			return 0, fmt.Errorf("count %s with the profile: %w", what, err)
		}
		return int(n), nil
	}
	if u.Films, err = count(p.DB.Q.CountFilmsWithProfile, "films"); err != nil {
		return u, err
	}
	if u.Series, err = count(p.DB.Q.CountSeriesWithProfile, "series"); err != nil {
		return u, err
	}
	if u.Artists, err = count(p.DB.Q.CountArtistsWithProfile, "artists"); err != nil {
		return u, err
	}
	if u.Requests, err = count(func(ctx context.Context, id int64) (int64, error) {
		return p.DB.Q.CountOpenRequestsWithProfile(ctx, &id)
	}, "requests"); err != nil {
		return u, err
	}
	people, err := p.DB.Q.ListUsersAllowedProfile(ctx, id)
	if err != nil {
		return u, fmt.Errorf("people allowed the profile: %w", err)
	}
	for _, pp := range people {
		u.People = append(u.People, pp.DisplayName)
	}
	if d, err := p.Defaults(ctx); err == nil {
		if d.FilmProfileID == id {
			u.Defaults = append(u.Defaults, "the films default")
		}
		if d.SeriesProfileID == id {
			u.Defaults = append(u.Defaults, "the series default")
		}
	}
	roots, err := p.DB.Q.ListRootFoldersWithDefaultProfile(ctx, &id)
	if err != nil {
		return u, fmt.Errorf("root folders with the profile: %w", err)
	}
	for _, r := range roots {
		u.Defaults = append(u.Defaults, "the default for "+r.Path)
	}
	all, err := p.DB.Q.ListQualityProfiles(ctx)
	if err != nil {
		return u, err
	}
	same := 0
	for _, r := range all {
		if videoKind(r.Kind) == videoKind(row.Kind) {
			same++
		}
	}
	u.Last = same <= 1
	return u, nil
}

// Delete removes a profile nothing holds. One in use is refused with what
// holds it, in words, and the next step.
func (p *Profiles) Delete(ctx context.Context, id int64) (err error) {
	defer func() {
		if err == nil {
			p.scoresChanged(ctx)
		}
	}()
	u, err := p.Usage(ctx, id)
	if err != nil {
		return err
	}
	if u.InUse() {
		return problem(409, "Profile in use", u.Words()+".",
			"Move them to another profile first (Move titles… on the profile), then delete it.")
	}
	if u.Last {
		what := "film and series"
		if !videoKind(u.Kind) {
			what = "music"
		}
		return problem(409, "The last "+what+" profile", "It's the only "+what+" quality profile left, and new titles need one.",
			"Add another profile first.")
	}
	err = p.DB.Tx(ctx, func(q *dbgen.Queries) error {
		if err := q.DeleteQualityProfileAssignment(ctx, id); err != nil {
			return err
		}
		return q.DeleteQualityProfile(ctx, id)
	})
	if err != nil {
		return fmt.Errorf("delete profile %s: %w", u.Name, err)
	}
	return nil
}

// ProfileMove is what a move from one profile to another changed.
type ProfileMove struct {
	From     ProfileUse `json:"from"`
	ToID     int64      `json:"toId"`
	ToName   string     `json:"toName"`
	Films    int64      `json:"films"`
	Series   int64      `json:"series"`
	Artists  int64      `json:"artists"`
	Requests int64      `json:"requests"`
	People   int64      `json:"people"`
	Defaults int64      `json:"defaults"`
}

// MoveAll moves everything that holds profile from onto profile to, in one
// transaction: its titles, open requests, the people allowed it (who keep
// their place in their list) and the defaults that name it. Afterwards
// from can be deleted (field notes item 95, F29's "Move titles…").
func (p *Profiles) MoveAll(ctx context.Context, from, to int64) (_ ProfileMove, err error) {
	defer func() {
		if err == nil {
			p.scoresChanged(ctx)
		}
	}()
	if from == to {
		return ProfileMove{}, &Problem{Status: 422, Title: "Same profile", Detail: "That's the profile they're on already.", Fix: "Pick another profile.", Field: "toId"}
	}
	u, err := p.Usage(ctx, from)
	if err != nil {
		return ProfileMove{}, err
	}
	dest, err := p.DB.Q.GetQualityProfile(ctx, to)
	if err != nil {
		return ProfileMove{}, &Problem{Status: 422, Title: "Unknown profile", Detail: "That profile doesn't exist any more.", Fix: "Pick a profile from the list.", Field: "toId"}
	}
	if videoKind(dest.Kind) != videoKind(u.Kind) {
		return ProfileMove{}, &Problem{Status: 422, Title: "Not the same kind", Detail: "Music titles need a music profile, and films and series a film or series one.",
			Fix: "Pick a profile of the same kind.", Field: "toId"}
	}
	m := ProfileMove{From: u, ToID: to, ToName: dest.Name}
	ids := dbgen.MoveFilmsProfileParams{FromID: from, ToID: to}
	err = p.DB.Tx(ctx, func(q *dbgen.Queries) error {
		var err error
		if m.Films, err = q.MoveFilmsProfile(ctx, ids); err != nil {
			return err
		}
		if m.Series, err = q.MoveSeriesProfile(ctx, dbgen.MoveSeriesProfileParams(ids)); err != nil {
			return err
		}
		if m.Artists, err = q.MoveArtistsProfile(ctx, dbgen.MoveArtistsProfileParams(ids)); err != nil {
			return err
		}
		if m.Requests, err = q.MoveOpenRequestsProfile(ctx, dbgen.MoveOpenRequestsProfileParams{FromID: &from, ToID: &to}); err != nil {
			return err
		}
		if m.Defaults, err = q.MoveRootFolderDefaultProfile(ctx, dbgen.MoveRootFolderDefaultProfileParams{FromID: &from, ToID: &to}); err != nil {
			return err
		}
		if _, err = q.MoveUserProfiles(ctx, dbgen.MoveUserProfilesParams(ids)); err != nil {
			return err
		}
		m.People = int64(len(u.People))
		// Rows left are people allowed both: they keep their row for to.
		return q.DeleteUserProfilesFor(ctx, from)
	})
	if err != nil {
		return m, fmt.Errorf("move profile %s to %s: %w", u.Name, dest.Name, err)
	}
	if d, err := p.Defaults(ctx); err == nil && (d.FilmProfileID == from || d.SeriesProfileID == from) {
		film, series := d.FilmProfileID, d.SeriesProfileID
		if film == from {
			film = to
			m.Defaults++
		}
		if series == from {
			series = to
			m.Defaults++
		}
		if _, err := p.SaveDefaults(ctx, film, series); err != nil {
			return m, fmt.Errorf("move the defaults: %w", err)
		}
	}
	return m, nil
}
