package autopilot

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/decision"
	"github.com/stayarrwhile/stayarrwhile/internal/library"
)

// fallbackWorld adds the default profiles and a few titles to newWorld:
// what Lower the bar (F16) looks at.
type fallbackWorld struct {
	*world
	prof     *library.Profiles
	searched []string
	hd, tv   int64
}

func newFallbackWorld(t *testing.T) *fallbackWorld {
	t.Helper()
	w := &fallbackWorld{world: newWorld(t)}
	ctx := context.Background()
	w.prof = &library.Profiles{DB: w.db, Clock: w.clk, Settings: w.ap.Settings}
	if err := w.prof.EnsureDefaults(ctx); err != nil {
		t.Fatal(err)
	}
	for name, id := range map[string]*int64{decision.ProfileHD1080p: &w.hd, decision.ProfileTVHD1080p: &w.tv} {
		p, err := w.db.Q.GetQualityProfileByName(ctx, name)
		if err != nil {
			t.Fatal(err)
		}
		*id = p.ID
	}
	w.ap.Profiles = w.prof
	w.ap.Search = func(_ context.Context, kind string, id int64) error {
		w.searched = append(w.searched, fmt.Sprintf("%s:%d", kind, id))
		return nil
	}
	return w
}

func (w *fallbackWorld) exec(t *testing.T, q string, args ...any) int64 {
	t.Helper()
	res, err := w.db.SQL.Exec(q, args...)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := res.LastInsertId()
	return id
}

// film adds a monitored film added days ago, with a file of quality q (0:
// none).
func (w *fallbackWorld) film(t *testing.T, title string, days int, q int, monitored bool) int64 {
	t.Helper()
	at := w.clk.Now().AddDate(0, 0, -days).UnixMilli()
	id := w.exec(t, `INSERT INTO films (tmdb_id, title, sort_title, clean_title, year, profile_id, path, added_at, available_at, monitored)
		VALUES (?, ?, ?, ?, 2024, ?, ?, ?, 0, ?)`, 812000+len(title)*7+days, title, strings.ToLower(title), strings.ToLower(title), w.hd,
		"/media/films/"+title, at, map[bool]int{true: 1, false: 0}[monitored])
	if q != 0 {
		w.fileFor(t, id, q)
	}
	return id
}

func (w *fallbackWorld) fileFor(t *testing.T, film int64, q int) {
	t.Helper()
	fid := w.exec(t, `INSERT INTO media_files (kind, item_id, path, size, quality_id, date_added) VALUES ('film', ?, ?, ?, ?, 1)`,
		film, fmt.Sprintf("/media/films/%d/f.mkv", film), int64(6)<<30, q)
	w.exec(t, `UPDATE films SET file_id = ? WHERE id = ?`, fid, film)
}

func (w *fallbackWorld) state(t *testing.T, kind string, id int64) library.TitleFallback {
	t.Helper()
	f, err := w.prof.TitleFallback(context.Background(), kind, id)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func (w *fallbackWorld) fallbackOn(t *testing.T, id int64) bool {
	t.Helper()
	dctx, err := w.prof.ItemContext(context.Background(), w.hd, "film", id, "auto")
	if err != nil {
		t.Fatal(err)
	}
	return dctx.FallbackOn
}

// TestLowerTheBarAutomatic: a film and a series that waited 14 days with
// nothing HD-1080p takes get the fallback, a line in the log each and a
// search; the rest don't. Once the film has a file, its fallback ends.
func TestLowerTheBarAutomatic(t *testing.T) {
	w := newFallbackWorld(t)
	ctx := context.Background()
	north := w.film(t, "Northlight", 20, 0, true)
	kestrel := w.film(t, "Kestrel", 3, 0, true)         // not waited long enough
	glass := w.film(t, "Glass Harbour", 20, 7, true)    // has its file
	copper := w.film(t, "Copper Road", 20, 0, false)    // not monitored
	added := w.clk.Now().AddDate(0, 0, -30).UnixMilli() // a series with an episode missing for 20 days
	under := w.exec(t, `INSERT INTO series (tmdb_id, title, sort_title, clean_title, year, profile_id, path, added_at) VALUES (200, 'Undertow', 'undertow', 'undertow', 2025, ?, '/media/tv/Undertow', ?)`, w.tv, added)
	w.exec(t, `INSERT INTO episodes (series_id, season_number, episode_number, air_date_utc, monitored) VALUES (?, 1, 1, ?, 1)`, under, w.clk.Now().AddDate(0, 0, -20).UnixMilli())

	w.ap.LowerTheBar(ctx)
	if f := w.state(t, "film", north); f.State != library.FallbackOn || f.By != library.ByAutopilot {
		t.Errorf("Northlight: %+v, want on by the autopilot", f)
	}
	if f := w.state(t, "series", under); f.State != library.FallbackOn {
		t.Errorf("Undertow: %+v, want on", f)
	}
	for _, id := range []int64{kestrel, glass, copper} {
		if f := w.state(t, "film", id); f.State != "" {
			t.Errorf("film %d: %+v, want no fallback", id, f)
		}
	}
	if want := []string{fmt.Sprintf("film:%d", north), fmt.Sprintf("series:%d", under)}; !slices.Equal(w.searched, want) {
		t.Errorf("searched %v, want %v", w.searched, want)
	}
	es := w.entries(t)
	if len(es) != 2 {
		t.Fatalf("%d log lines, want 2: %+v", len(es), es)
	}
	for _, e := range es {
		if e.Area != AreaFallback || e.Action != ActLowered {
			t.Errorf("log line %+v", e)
		}
		if e.ItemKind == "film" && (e.Reason != "Nothing HD-1080p takes turned up in 14 days" ||
			e.Detail != "Takes 720p, or 5+ seeders now, and upgrades when a release HD-1080p wants turns up.") {
			t.Errorf("film's log line: %q / %q", e.Reason, e.Detail)
		}
	}
	if !w.fallbackOn(t, north) || w.fallbackOn(t, kestrel) {
		t.Error("the engine should apply the fallback to Northlight only")
	}

	// Again: nothing new.
	w.ap.LowerTheBar(ctx)
	if len(w.entries(t)) != 2 || len(w.searched) != 2 {
		t.Error("a second round lowered the bar again")
	}

	// Northlight's 720p came in: the fallback ends, and the title page says
	// it upgrades.
	w.fileFor(t, north, 5) // WEBDL-720p
	w.ap.LowerTheBar(ctx)
	if f := w.state(t, "film", north); f.State != "" {
		t.Errorf("Northlight has its file: %+v, want the fallback gone", f)
	}
	if w.fallbackOn(t, north) {
		t.Error("the fallback still applies to a film with a file")
	}
}

// TestLowerTheBarAskMe: one card per profile; Keep waiting asks again after
// another wait, Lower the bar does it; Off drops the card. The owner's no on
// the title page holds for good.
func TestLowerTheBarAskMe(t *testing.T) {
	w := newFallbackWorld(t)
	ctx := context.Background()
	w.settings(t, func(s *Settings) { s.Fallback.Mode = Ask })
	north := w.film(t, "Northlight", 20, 0, true)
	kestrel := w.film(t, "Kestrel", 16, 0, true)

	w.ap.LowerTheBar(ctx)
	cs := w.cards(t)
	if len(cs) != 1 {
		t.Fatalf("%d cards, want 1", len(cs))
	}
	c := cs[0]
	if c.Key != fmt.Sprintf("fallback:%d", w.hd) || c.Title != "2 titles have waited 14 days for HD-1080p" ||
		c.Detail != "Nothing profile HD-1080p takes turned up for Northlight (2024) and Kestrel (2024)." ||
		c.NextStep != "Lower the bar: take 720p, or 5+ seeders for them until a release HD-1080p wants turns up, then upgrade." ||
		len(c.Choices) != 2 || c.Choices[0].Label != "Lower the bar for 2" || c.Choices[1].Label != "Keep waiting" {
		t.Errorf("card %+v", c)
	}
	if f := w.state(t, "film", north); f.State != "" || len(w.searched) != 0 {
		t.Error("Ask me must not lower the bar before the answer")
	}

	if err := w.ap.Resolve(ctx, c.ID, "wait"); err != nil {
		t.Fatal(err)
	}
	if f := w.state(t, "film", kestrel); f.State != library.FallbackOff || f.By != library.ByCard {
		t.Errorf("Kestrel after Keep waiting: %+v", f)
	}
	w.ap.LowerTheBar(ctx)
	if len(w.cards(t)) != 0 {
		t.Error("asked again straight after Keep waiting")
	}

	// Another wait later, it asks again; this time, yes.
	w.clk.Advance(15 * 24 * time.Hour)
	w.ap.LowerTheBar(ctx)
	cs = w.cards(t)
	if len(cs) != 1 {
		t.Fatalf("%d cards after another wait, want 1", len(cs))
	}
	if err := w.ap.Resolve(ctx, cs[0].ID, "lower"); err != nil {
		t.Fatal(err)
	}
	for _, id := range []int64{north, kestrel} {
		if f := w.state(t, "film", id); f.State != library.FallbackOn || f.By != library.ByCard {
			t.Errorf("film %d after Lower the bar: %+v", id, f)
		}
	}
	if len(w.searched) != 2 || len(w.cards(t)) != 0 {
		t.Errorf("searched %v, cards %d", w.searched, len(w.cards(t)))
	}
	if es := w.entries(t); es[0].Reason != "You chose Lower the bar" {
		t.Errorf("log: %+v", es[0])
	}

	// The owner keeps Kestrel to the profile's own, on the title page: it
	// isn't asked about again, however long it waits.
	if err := w.ap.SetTitleFallback(ctx, "film", kestrel, false); err != nil {
		t.Fatal(err)
	}
	w.clk.Advance(60 * 24 * time.Hour)
	due, err := w.prof.DueFallbacks(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range due {
		if d.ID == kestrel {
			t.Error("Kestrel is due again after the owner said no")
		}
	}

	// Off: a new waiting film gets no card, and an open one goes.
	w.film(t, "Copper Road", 20, 0, true)
	w.ap.LowerTheBar(ctx)
	if len(w.cards(t)) != 1 {
		t.Fatal("Ask me should ask about Copper Road")
	}
	w.settings(t, func(s *Settings) { s.Fallback.Mode = Off })
	w.ap.LowerTheBar(ctx)
	if len(w.cards(t)) != 0 {
		t.Error("Off left the card")
	}
}

// TestLowerTheBarByHand: the title page lowers the bar whatever the mode,
// searches, and writes it to the log.
func TestLowerTheBarByHand(t *testing.T) {
	w := newFallbackWorld(t)
	ctx := context.Background()
	w.settings(t, func(s *Settings) { s.Fallback.Mode = Off })
	north := w.film(t, "Northlight", 2, 0, true)
	if err := w.ap.SetTitleFallback(ctx, "film", north, true); err != nil {
		t.Fatal(err)
	}
	if f := w.state(t, "film", north); f.State != library.FallbackOn || f.By != library.ByOwner {
		t.Errorf("%+v", f)
	}
	if !w.fallbackOn(t, north) || len(w.searched) != 1 {
		t.Error("lowered by hand: the engine should apply it, and a search should be queued")
	}
	if es := w.entries(t); len(es) != 1 || es[0].Action != ActLowered || es[0].Reason != "You lowered the bar on the title page" {
		t.Errorf("log %+v", es)
	}
}

// TestFallbackSettings: old saves keep Lower the bar's and Save disk space's
// modes, and the disk thresholds are checked.
func TestFallbackSettings(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	st := Defaults()
	st.Fallback, st.Disk = Fallback{}, Disk{}
	got, err := w.ap.Save(ctx, st)
	if err != nil {
		t.Fatal(err)
	}
	if got.Fallback.Mode != Auto || got.Disk.Mode != Auto {
		t.Errorf("a save without them: %+v %+v, want Automatic", got.Fallback, got.Disk)
	}
	st = Defaults()
	st.Disk.SmallerBelowGB, st.Disk.UpgradesBelowGB = 150, 200
	if _, err := w.ap.Save(ctx, st); err == nil || !strings.Contains(err.Error(), "disk.smallerBelowGb") {
		t.Errorf("smaller below the pause: %v, want an error on disk.smallerBelowGb", err)
	}
}

// TestLowerTheBarInBatches: 25 films waiting at once are lowered and
// searched 20 a round, the longest waiting first, so the indexers don't get
// 25 searches at once; the other 5 go in the next round. A card's "Lower the
// bar for 25" turns it on for all 25 and searches 20.
func TestLowerTheBarInBatches(t *testing.T) {
	w := newFallbackWorld(t)
	ctx := context.Background()
	ids := map[int]int64{}
	for i := range 25 {
		ids[20+i] = w.film(t, fmt.Sprintf("Film %02d", i), 20+i, 0, true)
	}
	w.ap.LowerTheBar(ctx)
	if len(w.searched) != fallbackBatch {
		t.Fatalf("%d searched in the first round, want %d", len(w.searched), fallbackBatch)
	}
	for days, id := range ids {
		if on, want := w.state(t, "film", id).State == library.FallbackOn, days >= 25; on != want {
			t.Errorf("waited %d days: on = %v after the first round, want %v", days, on, want)
		}
	}
	w.ap.LowerTheBar(ctx)
	if len(w.searched) != 25 {
		t.Errorf("%d searched after two rounds, want 25", len(w.searched))
	}

	// Ask me: one card for the 25, and its answer searches 20.
	w2 := newFallbackWorld(t)
	w2.settings(t, func(s *Settings) { s.Fallback.Mode = Ask })
	for i := range 25 {
		w2.film(t, fmt.Sprintf("Film %02d", i), 20+i, 0, true)
	}
	w2.ap.LowerTheBar(ctx)
	cs := w2.cards(t)
	if len(cs) != 1 || cs[0].Choices[0].Label != "Lower the bar for 25" {
		t.Fatalf("cards %+v", cs)
	}
	if err := w2.ap.Resolve(ctx, cs[0].ID, "lower"); err != nil {
		t.Fatal(err)
	}
	if len(w2.searched) != fallbackBatch {
		t.Errorf("%d searched after the card, want %d", len(w2.searched), fallbackBatch)
	}
	if es := w2.entries(t); len(es) != 25 {
		t.Errorf("%d log lines, want one per title", len(es))
	}
}

// A profile with upgrades off has no fallback (item 157 D-6): what the
// fallback took would be kept for good, though the fallback says it
// upgrades. Its titles are never lowered, by the autopilot or a card.
func TestLowerTheBarLeavesProfilesWithUpgradesOff(t *testing.T) {
	w := newFallbackWorld(t)
	ctx := context.Background()
	w.exec(t, `UPDATE quality_profiles SET upgrade_allowed = 0 WHERE id = ?`, w.hd)
	north := w.film(t, "Northlight", 20, 0, true)
	due, err := w.prof.DueFallbacks(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range due {
		if d.Kind == "film" && d.ID == north {
			t.Fatalf("Northlight is due a fallback in a profile with upgrades off: %+v", d)
		}
	}
	w.ap.LowerTheBar(ctx)
	if f := w.state(t, "film", north); f.State != "" {
		t.Errorf("Northlight: %+v, want no fallback", f)
	}
	if len(w.searched) != 0 {
		t.Errorf("searched %v", w.searched)
	}
}

// A title's wait counts from when it lost its file (item 157 D-7): a film
// added two years ago that loses its file (deleted to fetch a better copy,
// or gone from disk) has waited no time, so the next round leaves it; once
// it has been without a file for the profile's days, it is due.
func TestLowerTheBarWaitsFromWhenTheFileWent(t *testing.T) {
	w := newFallbackWorld(t)
	ctx := context.Background()
	old := w.film(t, "Northlight", 730, 7, true) // added two years ago, with its file
	w.ap.LowerTheBar(ctx)
	if f := w.state(t, "film", old); f.State != "" {
		t.Fatalf("with its file: %+v", f)
	}
	w.exec(t, `UPDATE films SET file_id = NULL WHERE id = ?`, old)
	var since int64
	if err := w.db.SQL.QueryRow(`SELECT missing_since FROM films WHERE id = ?`, old).Scan(&since); err != nil || since == 0 {
		t.Fatalf("losing the file didn't say when: %d, %v", since, err)
	}
	// The box's clock says when; this world's clock is its own, so the test
	// says it, a moment ago.
	w.exec(t, `UPDATE films SET missing_since = ? WHERE id = ?`, w.clk.Now().Add(-time.Minute).UnixMilli(), old)
	w.ap.LowerTheBar(ctx)
	if f := w.state(t, "film", old); f.State != "" {
		es := w.entries(t)
		t.Fatalf("a film that lost its file a moment ago was lowered at once (%+v), searched %v, log %+v", f, w.searched, es[len(es)-1])
	}
	w.exec(t, `UPDATE films SET missing_since = ? WHERE id = ?`, w.clk.Now().AddDate(0, 0, -15).UnixMilli(), old)
	w.ap.LowerTheBar(ctx)
	if f := w.state(t, "film", old); f.State != library.FallbackOn {
		t.Errorf("without a file for 15 days: %+v, want on", f)
	}
}

// An album's wait counts from when its last track lost its file too (D-7).
func TestAnAlbumThatJustLostItsFilesIsntDue(t *testing.T) {
	w := newFallbackWorld(t)
	ctx := context.Background()
	mp, err := w.db.Q.GetQualityProfileByName(ctx, decision.ProfileLossless)
	if err != nil {
		t.Fatal(err)
	}
	long := w.clk.Now().AddDate(-2, 0, 0).UnixMilli()
	artist := w.exec(t, `INSERT INTO artists (mbid, name, sort_name, clean_name, profile_id, metadata_profile_id, path, added_at) VALUES ('a-1', 'The Northern Arc', 'northern arc', 'northernarc', ?, 1, '/media/music/The Northern Arc', ?)`, mp.ID, long)
	album := w.exec(t, `INSERT INTO albums (artist_id, mbid, title, clean_title, release_at, added_at, monitored) VALUES (?, 'rg-1', 'Glass Weather', 'glassweather', ?, ?, 1)`, artist, long, long)
	rel := w.exec(t, `INSERT INTO album_releases (album_id, mbid, title) VALUES (?, 'r-1', 'Glass Weather')`, album)
	w.exec(t, `UPDATE albums SET selected_release_id = ? WHERE id = ?`, rel, album)
	fid := w.exec(t, `INSERT INTO media_files (kind, item_id, path, size, quality_id, date_added) VALUES ('track', ?, '/media/music/a.flac', 1, 21, 1)`, album)
	track := w.exec(t, `INSERT INTO tracks (album_id, release_id, mbid, title, number, position, file_id) VALUES (?, ?, 't-1', 'Lantern', 1, 1, ?)`, album, rel, fid)
	due := func() bool {
		t.Helper()
		ds, err := w.prof.DueFallbacks(ctx)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range ds {
			if d.Kind == "album" && d.ID == album {
				return true
			}
		}
		return false
	}
	if due() {
		t.Fatal("an album with its files is due")
	}
	w.exec(t, `DELETE FROM media_files WHERE id = ?`, fid) // its row goes, and the track's link with it
	w.exec(t, `UPDATE tracks SET missing_since = ? WHERE id = ?`, w.clk.Now().Add(-time.Minute).UnixMilli(), track)
	if due() {
		t.Error("an album that lost its files a moment ago is due")
	}
	w.exec(t, `UPDATE tracks SET missing_since = ? WHERE id = ?`, w.clk.Now().AddDate(0, 0, -30).UnixMilli(), track)
	if !due() {
		t.Error("an album without its files for 30 days isn't due")
	}
}

// A series' fallback takes only episodes that have waited themselves (item
// 157 D-7): the autopilot lowers the bar for a series once one episode has
// waited, which says nothing about one that aired today or lost its file
// yesterday; those would be taken at the fallback's quality from the first
// RSS sync, then replaced. When the owner lowers the bar, what was missing
// then is taken too.
func TestASeriesFallbackTakesOnlyEpisodesThatWaited(t *testing.T) {
	w := newFallbackWorld(t)
	ctx := context.Background()
	now := w.clk.Now()
	ago := func(days int) int64 { return now.AddDate(0, 0, -days).UnixMilli() }
	under := w.exec(t, `INSERT INTO series (tmdb_id, title, sort_title, clean_title, year, profile_id, path, added_at) VALUES (200, 'Undertow', 'undertow', 'undertow', 2025, ?, '/media/tv/Undertow', ?)`, w.tv, ago(400))
	ep := func(n int, aired int64) int64 {
		return w.exec(t, `INSERT INTO episodes (series_id, season_number, episode_number, air_date_utc, monitored) VALUES (?, 1, ?, ?, 1)`, under, n, aired)
	}
	waited := ep(1, ago(20))      // missing 20 days
	today := ep(2, ago(0)-60_000) // aired a minute ago
	lost := ep(3, ago(300))       // aired long ago, lost its file yesterday
	fid := w.exec(t, `INSERT INTO media_files (kind, item_id, path, size, quality_id, date_added) VALUES ('episode', ?, '/media/tv/Undertow/S01E03.mkv', 1, 7, 1)`, under)
	w.exec(t, `UPDATE episodes SET file_id = ? WHERE id = ?`, fid, lost)
	w.exec(t, `DELETE FROM media_files WHERE id = ?`, fid)
	w.exec(t, `UPDATE episodes SET missing_since = ? WHERE id = ?`, ago(1), lost)

	takes := func() []int64 {
		t.Helper()
		dctx, err := w.prof.SeriesContext(ctx, w.tv, under, "auto")
		if err != nil {
			t.Fatal(err)
		}
		if !dctx.FallbackOn {
			t.Fatal("the series' fallback isn't on")
		}
		out := []int64{}
		for _, id := range []int64{waited, today, lost} {
			if dctx.FallbackEpisodes[id] {
				out = append(out, id)
			}
		}
		return out
	}
	w.ap.LowerTheBar(ctx)
	if f := w.state(t, "series", under); f.State != library.FallbackOn || f.By != library.ByAutopilot {
		t.Fatalf("Undertow: %+v, want on by the autopilot", f)
	}
	if got := takes(); !slices.Equal(got, []int64{waited}) {
		t.Errorf("lowered by the autopilot, the fallback takes episodes %v, want only %d (the one that waited)", got, waited)
	}
	// The owner lowers it by hand: what is missing now is taken too, but an
	// episode that airs later still waits.
	if err := w.prof.SetTitleFallback(ctx, "series", under, true, library.ByOwner); err != nil {
		t.Fatal(err)
	}
	later := ep(4, now.Add(time.Hour).UnixMilli())
	w.clk.Advance(2 * time.Hour)
	if got := takes(); !slices.Equal(got, []int64{waited, today, lost}) {
		t.Errorf("lowered by the owner, the fallback takes episodes %v, want %v", got, []int64{waited, today, lost})
	}
	dctx, err := w.prof.SeriesContext(ctx, w.tv, under, "auto")
	if err != nil {
		t.Fatal(err)
	}
	if dctx.FallbackEpisodes[later] {
		t.Error("an episode that aired after the owner lowered the bar is taken at the fallback's quality")
	}
}
