package library

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/events"
)

// TestRemovedFilmsIDIsNeverReused is field notes item 136, audit D1-1:
// removing the newest film and adding another gave the new film the old
// one's id, so it read as downloading the old one's release, was skipped by
// the missing search, and the old download's import landed on it. Now the
// id is never used again, and the removed film's leftover rows go with it
// (all but history and a download still in flight).
func TestRemovedFilmsIDIsNeverReused(t *testing.T) {
	ctx := context.Background()
	p := testProfiles(t)
	if err := p.EnsureDefaults(ctx); err != nil {
		t.Fatal(err)
	}
	prof, _ := p.DefaultFor(ctx, "film")
	f := &Films{DB: p.DB, Clock: p.Clock, Settings: p.Settings, Profiles: p, Bus: events.New(time.Now), Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	mk := func(tmdb int64, title string) dbgen.Film {
		film, err := p.DB.Q.CreateFilm(ctx, dbgen.CreateFilmParams{TmdbID: tmdb, Title: title, SortTitle: title, CleanTitle: title, Monitored: 1, ProfileID: prof, Path: "/films/" + title, MinimumAvailability: "released", GenresJson: "[]", AltTitlesJson: "[]", AddedAt: 1})
		if err != nil {
			t.Fatal(err)
		}
		return film
	}
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := p.DB.SQL.ExecContext(ctx, q, args...); err != nil {
			t.Fatal(err)
		}
	}
	mk(1, "Older")
	a := mk(2, "FilmA")
	exec(`INSERT INTO download_clients (kind, name, host, port, created_at) VALUES ('qbittorrent', 'q', 'h', 1, 1)`)
	if _, err := p.DB.Q.CreateDownload(ctx, dbgen.CreateDownloadParams{ClientID: 1, DownloadID: "abc", Protocol: "torrent", ItemKind: "film", ItemID: a.ID, ItemIdsJson: "[]", Title: "FilmA.2020.1080p.WEB-DL", ReleaseJson: "{}", Now: 1}); err != nil {
		t.Fatal(err)
	}
	// A finished download, a blocklist line, an override, a subtitle
	// choice, a Play link and a history line: all film A's.
	exec(`INSERT INTO downloads (client_id, download_id, protocol, item_kind, item_id, title, status, grabbed_at, updated_at) VALUES (1, 'old', 'torrent', 'film', ?, 'FilmA.2020.720p', 'imported', 1, 1)`, a.ID)
	exec(`INSERT INTO blocklist (item_kind, item_id, source_title, added_at) VALUES ('film', ?, 'FilmA.2020.CAM', 1)`, a.ID)
	exec(`INSERT INTO profile_overrides (item_kind, item_id, reason, created_at) VALUES ('film', ?, 'storm fix', 1)`, a.ID)
	exec(`INSERT INTO history (at, item_kind, item_id, event, source_title) VALUES (1, 'film', ?, 'imported', 'FilmA.2020.720p')`, a.ID)

	if _, err := f.Delete(ctx, a.ID); err != nil {
		t.Fatal(err)
	}
	b := mk(3, "FilmB")
	if b.ID == a.ID {
		t.Fatalf("film B was given removed film A's id %d", a.ID)
	}
	if got, err := f.Get(ctx, a.ID); err == nil {
		t.Errorf("film A's download (item_id %d) finds %q, not 'Film no longer in the library'", a.ID, got.Title)
	}
	if d, err := p.DB.Q.ActiveDownloadForItem(ctx, dbgen.ActiveDownloadForItemParams{ItemKind: "film", ItemID: b.ID}); err == nil {
		t.Errorf("film B (id %d) has film A's active download %q", b.ID, d.Title)
	}
	wanted, _ := p.DB.Q.ListWantedFilms(ctx, dbgen.ListWantedFilmsParams{Now: time.Now().UnixMilli(), Lim: 20})
	in := false
	for _, w := range wanted {
		in = in || w.ID == b.ID
	}
	if !in {
		t.Errorf("film B is missing from the wanted films (%d wanted)", len(wanted))
	}

	count := func(q string) int {
		t.Helper()
		var n int
		if err := p.DB.SQL.QueryRowContext(ctx, q, a.ID).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	for _, c := range []struct {
		q    string
		want int
	}{
		{"SELECT count(*) FROM downloads WHERE item_kind = 'film' AND item_id = ? AND status = 'queued'", 1}, // in flight: kept
		{"SELECT count(*) FROM downloads WHERE item_kind = 'film' AND item_id = ? AND status = 'imported'", 0},
		{"SELECT count(*) FROM blocklist WHERE item_kind = 'film' AND item_id = ?", 0},
		{"SELECT count(*) FROM profile_overrides WHERE item_kind = 'film' AND item_id = ?", 0},
		{"SELECT count(*) FROM history WHERE item_kind = 'film' AND item_id = ?", 1}, // the record stays
	} {
		if got := count(c.q); got != c.want {
			t.Errorf("%s: %d, want %d", c.q, got, c.want)
		}
	}
}

// TestRemovedSeriesIDsAreNeverReused: the same for a series and its
// episodes.
func TestRemovedSeriesIDsAreNeverReused(t *testing.T) {
	ctx := context.Background()
	p := testProfiles(t)
	if err := p.EnsureDefaults(ctx); err != nil {
		t.Fatal(err)
	}
	prof, _ := p.DefaultFor(ctx, "series")
	s := &Series{DB: p.DB, Clock: p.Clock, Settings: p.Settings, Profiles: p, Bus: events.New(time.Now), Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	mk := func(tmdb int64, title string) (dbgen.Series, int64) {
		sr, err := p.DB.Q.CreateSeries(ctx, dbgen.CreateSeriesParams{TmdbID: tmdb, Title: title, SortTitle: title, CleanTitle: title, GenresJson: "[]", AltTitlesJson: "[]",
			SeriesType: "standard", Monitored: 1, MonitorNew: "all", ProfileID: prof, Path: "/tv/" + title, SeasonFolder: 1, SeasonPack: "auto", AddedAt: 1})
		if err != nil {
			t.Fatal(err)
		}
		var ep int64
		if err := p.DB.SQL.QueryRowContext(ctx, `INSERT INTO episodes (series_id, season_number, episode_number) VALUES (?, 1, 1) RETURNING id`, sr.ID).Scan(&ep); err != nil {
			t.Fatal(err)
		}
		return sr, ep
	}
	a, epA := mk(10, "Undertow")
	if _, err := p.DB.SQL.ExecContext(ctx, `INSERT INTO download_clients (kind, name, host, port, created_at) VALUES ('qbittorrent', 'q', 'h', 1, 1)`); err != nil {
		t.Fatal(err)
	}
	if _, err := p.DB.SQL.ExecContext(ctx, `INSERT INTO downloads (client_id, download_id, protocol, item_kind, item_id, title, status, grabbed_at, updated_at) VALUES (1, 'old', 'torrent', 'episode', ?, 'Undertow.S01E01.720p', 'failed', 1, 1)`, epA); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Delete(ctx, a.ID); err != nil {
		t.Fatal(err)
	}
	b, epB := mk(11, "Northbound")
	if b.ID == a.ID || epB == epA {
		t.Fatalf("series %d / episode %d reused removed series %d / episode %d", b.ID, epB, a.ID, epA)
	}
	var n int
	if err := p.DB.SQL.QueryRowContext(ctx, `SELECT count(*) FROM downloads WHERE item_kind = 'episode' AND item_id = ?`, epA).Scan(&n); err != nil || n != 0 {
		t.Errorf("the removed episode's finished download is still there: %d (%v)", n, err)
	}
}

// TestRemovedFilmForgetsItsFile is audit R3-5 (field notes item 127):
// removing a film but keeping its files left the film's file record, so
// Found on disk never offered the file again.
func TestRemovedFilmForgetsItsFile(t *testing.T) {
	ctx := context.Background()
	p := testProfiles(t)
	if err := p.EnsureDefaults(ctx); err != nil {
		t.Fatal(err)
	}
	prof, _ := p.DefaultFor(ctx, "film")
	f := &Films{DB: p.DB, Clock: p.Clock, Settings: p.Settings, Profiles: p, Bus: events.New(time.Now), Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	film, err := p.DB.Q.CreateFilm(ctx, dbgen.CreateFilmParams{TmdbID: 1, Title: "Northlight", SortTitle: "Northlight", CleanTitle: "northlight", Monitored: 1,
		ProfileID: prof, Path: "/films/Northlight (2024)", MinimumAvailability: "released", GenresJson: "[]", AltTitlesJson: "[]", AddedAt: 1})
	if err != nil {
		t.Fatal(err)
	}
	mf, err := p.DB.Q.CreateMediaFile(ctx, dbgen.CreateMediaFileParams{Kind: "film", ItemID: film.ID, Path: "/films/Northlight (2024)/Northlight (2024).mkv",
		Size: 1, QualityID: 3, LanguagesJson: "[]", MediainfoJson: "{}", DateAdded: 1})
	if err != nil {
		t.Fatal(err)
	}
	if err := p.DB.Q.SetFilmFile(ctx, dbgen.SetFilmFileParams{ID: film.ID, FileID: &mf.ID}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Delete(ctx, film.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := p.DB.Q.GetMediaFile(ctx, mf.ID); err == nil {
		t.Fatal("the removed film's file record is still there, so Found on disk takes the file as owned")
	}
}
