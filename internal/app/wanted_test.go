package app_test

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

// waitJob waits for a queued job to finish and returns it.
func waitJob(t *testing.T, c *client, job map[string]any) map[string]any {
	t.Helper()
	id := jsonNum(job["id"].(float64))
	waitFor(t, "job "+id, 30*time.Second, func() bool {
		c.do("GET", "/api/v1/system/jobs/"+id, nil, &job)
		return job["status"] == "done" || job["status"] == "failed"
	})
	if job["status"] != "done" {
		t.Fatalf("job: %v", job)
	}
	return job
}

// TestSearchAllWantedFilms is field-notes item 17: "Search all wanted (N)"
// on the Films page searches exactly the wanted films it shows, filters
// included, and each row says when it was last searched and when the
// scheduled search runs next.
func TestSearchAllWantedFilms(t *testing.T) {
	w := newFilmWorld(t, nil, nil)
	// 12 films, a third on disk: 3 wanted dramas. Each search keeps the
	// indexer's rate limit, so few keep the package fast under -race.
	seedFilms(t, w.h, 12)
	ctx := context.Background()

	var page map[string]any
	expect(t, w.c.do("GET", "/api/v1/films?state=wanted&genre=Drama&limit=500", nil, &page), http.StatusOK)
	drama := int(page["total"].(float64))
	if drama == 0 || drama >= 20 {
		t.Fatalf("%d wanted dramas; the seed should give some, not all", drama)
	}
	if page["nextSearchAt"].(float64) <= 0 {
		t.Errorf("nextSearchAt %v (the missing search is on by default)", page["nextSearchAt"])
	}
	for _, it := range page["items"].([]any) {
		if it.(map[string]any)["lastSearchAt"] != float64(0) {
			t.Fatalf("searched before anything ran: %v", it)
		}
	}

	var job map[string]any
	expect(t, w.c.do("POST", "/api/v1/search/wanted", map[string]any{"kind": "film", "filter": map[string]any{"genre": "Drama"}}, &job), http.StatusAccepted)
	job = waitJob(t, w.c, job)
	if msg, _ := job["message"].(string); !strings.Contains(msg, fmt.Sprintf("Searched %d wanted films", drama)) {
		t.Errorf("job message %q", msg)
	}
	var searched, others int
	_ = w.h.app.DB.SQL.QueryRowContext(ctx, `SELECT count(*) FROM films WHERE last_search_at > 0
		AND EXISTS (SELECT 1 FROM json_each(genres_json) WHERE value = 'Drama')`).Scan(&searched)
	_ = w.h.app.DB.SQL.QueryRowContext(ctx, `SELECT count(*) FROM films WHERE last_search_at > 0
		AND NOT EXISTS (SELECT 1 FROM json_each(genres_json) WHERE value = 'Drama')`).Scan(&others)
	if searched != drama || others != 0 {
		t.Errorf("searched %d dramas (want %d) and %d others (want 0)", searched, drama, others)
	}
	expect(t, w.c.do("GET", "/api/v1/films?state=wanted&genre=Drama&limit=500", nil, &page), http.StatusOK)
	for _, it := range page["items"].([]any) {
		if it.(map[string]any)["lastSearchAt"].(float64) <= 0 {
			t.Errorf("no last search on %v", it)
		}
	}

	// One film by id, as the row's Search button does.
	var one int64
	_ = w.h.app.DB.SQL.QueryRowContext(ctx, `SELECT id FROM films WHERE file_id IS NULL AND last_search_at = 0 LIMIT 1`).Scan(&one)
	expect(t, w.c.do("POST", "/api/v1/search/wanted", map[string]any{"kind": "film", "ids": []int64{one}}, &job), http.StatusAccepted)
	waitJob(t, w.c, job)
	var at int64
	_ = w.h.app.DB.SQL.QueryRowContext(ctx, `SELECT last_search_at FROM films WHERE id = ?`, one).Scan(&at)
	if at == 0 {
		t.Error("the one film wasn't searched")
	}

	// Nothing wanted in the list: said in plain words.
	var p map[string]any
	expect(t, w.c.do("POST", "/api/v1/search/wanted", map[string]any{"kind": "film", "filter": map[string]any{"search": "nothing like this"}}, &p), http.StatusUnprocessableEntity)
	if p["detail"] != "Nothing in this list is wanted right now." {
		t.Errorf("empty: %v", p)
	}
	expect(t, w.c.do("POST", "/api/v1/search/wanted", map[string]any{"kind": "book", "ids": []int64{1}}, nil), http.StatusUnprocessableEntity)
}

// TestFilmsSortByColumn is field-notes item 19 (server side): Films sorts
// on the server by every column heading, either way.
func TestFilmsSortByColumn(t *testing.T) {
	h := boot(t, t.TempDir())
	c := h.client()
	createOwner(t, c)
	expect(t, c.do("POST", "/api/v1/root-folders", map[string]any{"path": t.TempDir(), "kind": "film"}, nil), http.StatusCreated)
	seedFilms(t, h, 40)
	list := func(q string) []map[string]any {
		var page map[string]any
		expect(t, c.do("GET", "/api/v1/films?limit=500&"+q, nil, &page), http.StatusOK)
		var out []map[string]any
		for _, it := range page["items"].([]any) {
			out = append(out, it.(map[string]any))
		}
		if len(out) != 40 {
			t.Fatalf("%s: %d rows", q, len(out))
		}
		return out
	}
	asc, desc := list("sort=title"), list("sort=title&dir=desc")
	if asc[0]["title"] != desc[39]["title"] || asc[39]["title"] != desc[0]["title"] {
		t.Errorf("title asc %v…%v, desc %v…%v", asc[0]["title"], asc[39]["title"], desc[0]["title"], desc[39]["title"])
	}
	years := list("sort=year&dir=asc")
	if years[0]["year"].(float64) > years[39]["year"].(float64) {
		t.Errorf("year asc: %v then %v", years[0]["year"], years[39]["year"])
	}
	status := list("sort=status")
	if status[0]["state"] != "wanted" || status[39]["state"] != "ondisk" {
		t.Errorf("status: first %v, last %v", status[0]["state"], status[39]["state"])
	}
	q := list("sort=quality")
	if q[0]["fileQualityId"] == float64(0) || q[39]["fileQualityId"] != float64(0) {
		t.Errorf("quality: first %v, last %v (films with a file first)", q[0]["fileQualityId"], q[39]["fileQualityId"])
	}
	size := list("sort=size&dir=asc")
	if size[0]["fileSize"].(float64) > size[39]["fileSize"].(float64) {
		t.Errorf("size asc: %v then %v", size[0]["fileSize"], size[39]["fileSize"])
	}
	list("sort=profile&dir=desc")
	// An unknown key falls back to the title; it never reaches the SQL.
	expect(t, c.do("GET", "/api/v1/films?sort="+url.QueryEscape("title;drop"), nil, nil), http.StatusOK)
}

// TestSearchWantedSeries: "Search all missing episodes" on Series sends
// the series shown; each searches its missing monitored episodes, and the
// list then says when.
func TestSearchWantedSeries(t *testing.T) {
	w := newSeriesWorld(t, nil)
	sr := w.addSeries(t, map[string]any{"tmdbId": 91001, "monitor": "all"})
	id := int64(sr["id"].(float64))
	var job map[string]any
	expect(t, w.c.do("POST", "/api/v1/search/wanted", map[string]any{"kind": "series", "ids": []int64{id}}, &job), http.StatusAccepted)
	job = waitJob(t, w.c, job)
	if msg, _ := job["message"].(string); !strings.HasPrefix(msg, "Searched 1 wanted series") {
		t.Errorf("job message %q", msg)
	}
	var list map[string]any
	expect(t, w.c.do("GET", "/api/v1/series", nil, &list), http.StatusOK)
	row := list["items"].([]any)[0].(map[string]any)
	if row["lastSearchAt"].(float64) <= 0 {
		t.Errorf("series row %v", row)
	}
	if _, ok := list["nextSearchAt"]; !ok {
		t.Errorf("no nextSearchAt: %v", list)
	}
}
