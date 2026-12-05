package app_test

import (
	"context"
	"slices"
	"testing"

	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
)

// TestSpokenLanguagesComeFromTMDB is item 174's ground: a title's spoken
// languages come from TMDB with its details, on add and on every refresh,
// beside its original language, and reach the decision engine's view of
// it. A title from the Radarr or Sonarr import, which don't carry them,
// has none known (an empty column) until its next refresh fills them in.
func TestSpokenLanguagesComeFromTMDB(t *testing.T) {
	ctx := context.Background()
	w := newFilmWorld(t, nil, nil)
	id := w.addFilm(t, testfakes.IronwakeID)
	spoken := func() string {
		t.Helper()
		var js string
		if err := w.h.app.DB.SQL.QueryRowContext(ctx, `SELECT spoken_languages_json FROM films WHERE id = ?`, id).Scan(&js); err != nil {
			t.Fatal(err)
		}
		return js
	}
	if got := spoken(); got != `["english","korean","japanese","french"]` {
		t.Fatalf("after the add: %s", got)
	}
	item := func() []string {
		t.Helper()
		f, err := w.h.app.Films.Get(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		it, err := w.h.app.Films.Item(ctx, f)
		if err != nil {
			t.Fatal(err)
		}
		if it.OriginalLanguage != "korean" {
			t.Fatalf("original language %q", it.OriginalLanguage)
		}
		return it.SpokenLanguages
	}

	// As the *arr import leaves it: not known, which the engine sees as nil.
	if _, err := w.h.app.DB.SQL.ExecContext(ctx, `UPDATE films SET spoken_languages_json = '' WHERE id = ?`, id); err != nil {
		t.Fatal(err)
	}
	if got := item(); got != nil {
		t.Fatalf("not known yet, the engine sees %#v", got)
	}
	if _, err := w.h.app.Films.Refresh(ctx, id); err != nil {
		t.Fatal(err)
	}
	if got := item(); !slices.Equal(got, []string{"english", "korean", "japanese", "french"}) {
		t.Fatalf("after a refresh, the engine sees %#v (stored %s)", got, spoken())
	}
}

// TestASeriesSpokenLanguagesComeFromTMDB: the same for a series, whose
// TMDB list is most often its original language alone.
func TestASeriesSpokenLanguagesComeFromTMDB(t *testing.T) {
	w := newSeriesWorld(t, nil)
	sr := w.addSeries(t, map[string]any{"tmdbId": testfakes.Shows[0].ID})
	var js string
	if err := w.h.app.DB.SQL.QueryRowContext(context.Background(), `SELECT spoken_languages_json FROM series WHERE id = ?`, sr["id"]).Scan(&js); err != nil {
		t.Fatal(err)
	}
	if js != `["english"]` {
		t.Fatalf("after the add: %s", js)
	}
}
