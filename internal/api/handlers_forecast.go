package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/found"

	apigen "github.com/stayarrwhile/stayarrwhile/internal/api/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/auth"
	"github.com/stayarrwhile/stayarrwhile/internal/autopilot"
	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/decision"
	"github.com/stayarrwhile/stayarrwhile/internal/downloads"
	"github.com/stayarrwhile/stayarrwhile/internal/forecast"
	"github.com/stayarrwhile/stayarrwhile/internal/library"
	"github.com/stayarrwhile/stayarrwhile/internal/quality"
	"github.com/stayarrwhile/stayarrwhile/internal/requests"
	"github.com/stayarrwhile/stayarrwhile/internal/subtitles"
	"github.com/stayarrwhile/stayarrwhile/internal/users"
)

// GetForecast implements GET /forecast.
func (s *Server) GetForecast(w http.ResponseWriter, r *http.Request, params apigen.GetForecastParams) {
	if _, ok := s.requirePage(w, r, users.PageForecast); !ok {
		return
	}
	from := s.Forecast.Today()
	if params.From != nil && *params.From != "" {
		t, err := s.Forecast.ParseDay(*params.From)
		if err != nil {
			problem(w, http.StatusUnprocessableEntity, "Date not understood", fmt.Sprintf("%q isn't a date.", *params.From), "Use a date such as 2026-11-20.")
			return
		}
		from = t
	}
	days := 7
	if params.Days != nil {
		days = min(max(*params.Days, 1), 31)
	}
	fc, err := s.Forecast.Week(r.Context(), from, days)
	if err != nil {
		s.fail(w, r, "build the forecast", err)
		return
	}
	if p, _ := principal(r); !p.IsAdmin() {
		s.viewerForecast(r.Context(), p, &fc)
	}
	writeJSON(w, http.StatusOK, fc)
}

func (s *Server) stormChoice(w http.ResponseWriter, r *http.Request, err error, what string) bool {
	switch {
	case errors.Is(err, forecast.ErrNotOpen):
		problem(w, http.StatusConflict, "Already handled", "This storm warning has already been fixed or kept as it is.",
			"Refresh the Forecast to see its current state.")
		return false
	case err != nil:
		s.fail(w, r, what, err)
		return false
	}
	return true
}

// FixStormWarning implements POST /forecast/warnings/{id}/fix.
func (s *Server) FixStormWarning(w http.ResponseWriter, r *http.Request, id int64) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	var in apigen.FixStormWarningJSONBody
	if !decode(w, r, &in) {
		return
	}
	if in.Choice != "primary" && in.Choice != "secondary" {
		problem(w, http.StatusUnprocessableEntity, "Pick a fix", "The choice is primary (the fix) or secondary (keep it as it is).", "Use one of the two buttons.")
		return
	}
	warn, err := s.Forecast.Fix(r.Context(), id, string(in.Choice))
	if errors.Is(err, forecast.ErrLinkFix) {
		problem(w, http.StatusConflict, "Nothing to apply", "This warning's fix is a place to go: open it, change what's needed, and the warning clears on its own.",
			"Use the warning's link.")
		return
	}
	if !s.stormChoice(w, r, err, "apply the fix") {
		return
	}
	writeJSON(w, http.StatusOK, warn)
}

// UndoStormWarning implements POST /forecast/warnings/{id}/undo.
func (s *Server) UndoStormWarning(w http.ResponseWriter, r *http.Request, id int64) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	warn, err := s.Forecast.Undo(r.Context(), id)
	if errors.Is(err, forecast.ErrNotOpen) {
		problem(w, http.StatusConflict, "Nothing to undo", "This storm warning hasn't been fixed.", "Refresh the Forecast to see its current state.")
		return
	}
	if err != nil {
		s.fail(w, r, "undo the fix", err)
		return
	}
	writeJSON(w, http.StatusOK, warn)
}

// DismissStormWarning implements POST /forecast/warnings/{id}/dismiss.
func (s *Server) DismissStormWarning(w http.ResponseWriter, r *http.Request, id int64) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	warn, err := s.Forecast.Dismiss(r.Context(), id)
	if !s.stormChoice(w, r, err, "dismiss the warning") {
		return
	}
	writeJSON(w, http.StatusOK, warn)
}

// SnoozeStormWarning implements POST /forecast/warnings/{id}/snooze.
func (s *Server) SnoozeStormWarning(w http.ResponseWriter, r *http.Request, id int64) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	var in apigen.SnoozeStormWarningJSONBody
	if !decode(w, r, &in) {
		return
	}
	warn, err := s.Forecast.Snooze(r.Context(), id, int(in.Days))
	if errors.Is(err, forecast.ErrBadSnooze) {
		problem(w, http.StatusUnprocessableEntity, "Pick how long", "A warning can be snoozed for 1, 3 or 7 days.", "Use one of the snooze buttons.")
		return
	}
	if !s.stormChoice(w, r, err, "snooze the warning") {
		return
	}
	writeJSON(w, http.StatusOK, warn)
}

// GetCalendarFeed implements GET /forecast/feed.
func (s *Server) GetCalendarFeed(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	key, err := s.Auth.RevealAPIKey(r.Context())
	if err != nil {
		s.fail(w, r, "read the API key", err)
		return
	}
	p := s.cfg.URLBase + "/feeds/calendar.ics"
	base := strings.TrimRight(s.publicBase(r), "/")
	writeJSON(w, http.StatusOK, map[string]string{"url": base + p + "?apikey=" + url.QueryEscape(key), "path": p})
}

func (s *Server) publicBase(r *http.Request) string {
	if g, err := s.Settings.General(r.Context()); err == nil && g.Server.PublicURL != "" {
		return g.Server.PublicURL
	}
	scheme := "http"
	if s.isHTTPS(r) {
		scheme = "https"
	}
	return scheme + "://" + r.Host
}

// serveCalendar serves /feeds/calendar.ics (iCal, RFC 5545). Calendar apps
// can't sign in, so it takes the API key as ?apikey= (or X-Api-Key).
func (s *Server) serveCalendar(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "Only GET is supported", http.StatusMethodNotAllowed)
		return
	}
	p, ok := principal(r)
	if !ok {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte("Add ?apikey= with the API key from Settings · General."))
		return
	}
	// The feed is everything, unfiltered: the API key's (calendar apps) and
	// admins' only. A member's or kid's session cookie reached it too, past
	// Coming up's page access and the kids limit (item 131, R7-2).
	if !p.IsAdmin() {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte("The calendar feed is for the owner and admins. Coming up shows what's on its way."))
		return
	}
	q := r.URL.Query()
	past, _ := strconv.Atoi(q.Get("pastDays"))
	future, _ := strconv.Atoi(q.Get("futureDays"))
	g, _ := s.Settings.General(r.Context())
	body, err := s.Forecast.ICal(r.Context(), forecast.ICalOptions{PastDays: min(past, 90), FutureDays: min(future, 365),
		Name: g.Server.InstanceName + " Forecast"})
	if err != nil {
		s.serverError(w, r, "build the calendar", err)
		return
	}
	w.Header().Set("Content-Type", "text/calendar; charset=utf-8")
	w.Header().Set("Content-Disposition", `inline; filename="stayarrwhile.ics"`)
	w.Header().Set("Cache-Control", "private, max-age=300")
	_, _ = w.Write(body)
}

// --- Overview ---

func pct(p float64) string { return fmt.Sprintf("%d%%", int(p*100+0.5)) }

func etaClock(s int64) string {
	if s <= 0 {
		return "--:--:--"
	}
	return fmt.Sprintf("%02d:%02d:%02d", s/3600, (s%3600)/60, s%60)
}

// ownerHome lets only the owner and admins through. Since v0.3.0 (F25)
// the household has its own Home (GET /home), built apart from this one,
// so the Overview and its week carry nothing a member should see and are
// simply closed to them.
func ownerHome(w http.ResponseWriter, r *http.Request) (auth.Principal, bool) {
	p, ok := requireUser(w, r)
	if !ok {
		return p, false
	}
	if !p.IsAdmin() {
		problem(w, http.StatusForbidden, "Not available to your account",
			"This is the owner's Home, with the downloads and the instruments.", "Your own Home is the Home page.")
		return p, false
	}
	return p, true
}

// GetOverview implements GET /overview: the owner's Home.
func (s *Server) GetOverview(w http.ResponseWriter, r *http.Request) {
	p, ok := ownerHome(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	out, err := s.overview(ctx, p)
	if err != nil {
		s.fail(w, r, "build the overview", err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) overview(ctx context.Context, p auth.Principal) (apigen.Overview, error) {
	admin := p.IsAdmin()
	vf := s.viewFilter(ctx, p)
	now := s.Clock.Now()
	out := apigen.Overview{Downloading: []apigen.RailCard{}, Recent: []apigen.RailCard{}, Wanted: []apigen.RailCard{}, Days: []apigen.OverviewDay{},
		Requests: []apigen.RailCard{}}
	nFilms, _ := s.DB.Q.CountFilms(ctx)
	nSeries, _ := s.DB.Q.CountSeries(ctx)
	nArtists, _ := s.DB.Q.CountArtists(ctx)
	out.Empty = nFilms+nSeries+nArtists == 0
	names := map[string]dbgen.Series{}
	seriesOf := func(id int64) (dbgen.Series, bool) {
		k := strconv.FormatInt(id, 10)
		if sr, ok := names[k]; ok {
			return sr, true
		}
		sr, err := s.DB.Q.GetSeries(ctx, id)
		if err != nil {
			return sr, false
		}
		names[k] = sr
		return sr, true
	}
	// A title's name, poster and page (v0.3.3: its one page by TMDB id).
	info := func(kind string, id int64) flightTitle {
		if !s.itemAllowed(ctx, vf, kind, id) {
			return flightTitle{}
		}
		switch kind {
		case "film":
			if f, err := s.DB.Q.GetFilm(ctx, id); err == nil {
				return flightTitle{f.Title, f.PosterPath, libraryTitleHref("film", id, f.TmdbID), f.TmdbID}
			}
		case "series":
			if sr, ok := seriesOf(id); ok {
				return flightTitle{sr.Title, sr.PosterPath, libraryTitleHref("series", id, sr.TmdbID), sr.TmdbID}
			}
		case "album":
			if al, err := s.DB.Q.GetAlbum(ctx, id); err == nil {
				return flightTitle{al.Title, "", "/music/" + strconv.FormatInt(al.ArtistID, 10) + "?album=" + strconv.FormatInt(id, 10), 0}
			}
		}
		return flightTitle{}
	}
	card := func(kind string, id int64) (title, poster, href string) {
		t := info(kind, id)
		return t.title, t.poster, t.href
	}

	// Downloading rail (and the hero: the download landing soonest).
	queue, _ := s.Downloads.Queue(ctx)
	for _, q := range queue {
		title, poster, href := card(q.ItemKind, q.ItemID)
		if title == "" {
			continue
		}
		c := apigen.RailCard{Kind: apigen.RailCardKind(q.ItemKind), Id: q.ItemID, Title: title, PosterPath: poster, Href: href, Tone: "teal"}
		pr := float32(q.Progress)
		c.Progress = &pr
		what := q.Quality
		if q.Label != "" {
			what = q.Label
		}
		switch q.Status {
		case "queued":
			c.Tag, c.Tone, c.Status = "… QUEUED", "muted", what+" · waiting for a slot"
		case "blocked":
			c.Tag, c.Tone, c.Status = "✕ NEEDS YOU", "error", what+" · "+q.Error
		case "paused":
			c.Tag, c.Tone, c.Status = "◐ PAUSED", "muted", what+" · paused"
		default:
			c.Tag = "◐ " + pct(q.Progress)
			c.Status = fmt.Sprintf("%s · eta %s · %s", what, etaClock(q.EtaS)[:5], q.Client)
		}
		out.Downloading = append(out.Downloading, c)
	}

	// Recently imported (one card per title).
	recent, _ := s.Downloads.Recent(ctx, 40)
	seen := map[string]bool{}
	for _, q := range recent {
		if q.Status != "imported" || len(out.Recent) >= 8 {
			continue
		}
		k := q.ItemKind + strconv.FormatInt(q.ItemID, 10)
		if seen[k] {
			continue
		}
		seen[k] = true
		title, poster, href := card(q.ItemKind, q.ItemID)
		if title == "" {
			continue
		}
		short := q.Quality
		if qq, ok := quality.ByName(q.Quality); ok && qq.Source == quality.SourceAudio {
			short = strings.ToUpper(strings.SplitN(decision.MusicFormatLabel(qq, 0, 0), " ", 2)[0])
		} else if ok && qq.Resolution > 0 {
			short = fmt.Sprintf("%dp", qq.Resolution)
			if qq.Modifier == quality.ModRemux {
				short = "REMUX"
			}
		}
		status := q.Quality + " · " + decision.FormatBytes(q.Size)
		if q.Label != "" {
			status = q.Label + " · " + status
		}
		out.Recent = append(out.Recent, apigen.RailCard{Kind: apigen.RailCardKind(q.ItemKind), Id: q.ItemID, Title: title, PosterPath: poster,
			Href: href, Tone: "ok", Tag: "● " + short, Status: status})
	}

	// Wanted: films, then series (by series).
	if admin {
		films, _ := s.DB.Q.ListWantedFilms(ctx, dbgen.ListWantedFilmsParams{Now: now.UnixMilli(), Lim: 6})
		for _, f := range films {
			st := "monitored · searched on schedule"
			if f.LastSearchAt > 0 {
				st = "searched " + ago(now, time.UnixMilli(f.LastSearchAt)) + " · retries on schedule"
			}
			out.Wanted = append(out.Wanted, apigen.RailCard{Kind: "film", Id: f.ID, Title: f.Title, PosterPath: f.PosterPath,
				Href: "/films/" + strconv.FormatInt(f.ID, 10), Tone: "warn", Tag: "▲ WANTED", Status: st})
		}
		eps, _ := s.DB.Q.ListWantedEpisodes(ctx, dbgen.ListWantedEpisodesParams{Now: now.UnixMilli(), Lim: 200})
		bySeries := map[int64][]dbgen.Episode{}
		var order []int64
		for _, e := range eps {
			if _, ok := bySeries[e.SeriesID]; !ok {
				order = append(order, e.SeriesID)
			}
			bySeries[e.SeriesID] = append(bySeries[e.SeriesID], e)
		}
		for _, id := range order {
			if len(out.Wanted) >= 10 {
				break
			}
			sr, ok := seriesOf(id)
			if !ok {
				continue
			}
			list := bySeries[id]
			tag := "▲ " + fmt.Sprintf("S%dE%d", list[0].SeasonNumber, list[0].EpisodeNumber)
			status := fmt.Sprintf("%d episode%s wanted", len(list), map[bool]string{true: "", false: "s"}[len(list) == 1])
			out.Wanted = append(out.Wanted, apigen.RailCard{Kind: "series", Id: id, Title: sr.Title, PosterPath: sr.PosterPath,
				Href: "/series/" + strconv.FormatInt(id, 10), Tone: "warn", Tag: tag, Status: status})
		}
	}

	// Forecast strip.
	fc, err := s.Forecast.Week(ctx, s.Forecast.Today(), 7)
	if err != nil {
		return out, err
	}
	out.Arrivals = fc.Arrivals
	for _, w := range fc.Warnings {
		if w.Status == "open" {
			out.Warnings++
		}
	}
	for _, d := range fc.Days {
		day := apigen.OverviewDay{Date: d.Date, Items: []apigen.OverviewDayItem{}}
		for _, lane := range [][]forecast.Item{d.Series, d.Films, d.Music} {
			for _, it := range lane {
				kind := it.Kind
				if kind == "episode" {
					kind = "series"
				}
				if !s.itemAllowed(ctx, vf, kind, it.ItemID) {
					continue
				}
				title := it.Title
				if it.Kind == "episode" {
					title += " " + strings.SplitN(it.Subtitle, " · ", 2)[0]
				}
				note := it.Time
				switch it.State {
				case "armed":
					note += " · auto-grab"
				case "downloading":
					note = it.Tag
				case "warning":
					note = strings.TrimPrefix(it.Tag, "▲ ")
				}
				day.Items = append(day.Items, apigen.OverviewDayItem{Title: title, Note: note, Warn: it.State == "warning", Href: it.Href})
			}
		}
		out.Days = append(out.Days, day)
	}

	// Hero: the arriving download, or tonight's next episode.
	var nextArmed *forecast.Item
	for _, d := range fc.Days {
		for i := range d.Series {
			if d.Series[i].State == "armed" && nextArmed == nil && s.itemAllowed(ctx, vf, "series", d.Series[i].ItemID) {
				nextArmed = &d.Series[i]
			}
		}
	}
	// v0.3.3: the owner's Home leads with the latest arrival (landed); a
	// download heads the harbour board instead. Tonight's episode is the
	// hero only when nothing has docked.
	if nextArmed != nil {
		at := time.UnixMilli(nextArmed.At)
		backdrop := ""
		if sr, ok := seriesOf(nextArmed.ItemID); ok {
			backdrop = sr.BackdropPath
		}
		out.Hero = &apigen.OverviewHero{Kind: "series", Id: nextArmed.ItemID, Title: nextArmed.Title,
			Eyebrow: fmt.Sprintf("○ %s · %s · %s", dayWordAt(now, at, s.Forecast), nextArmed.Time, strings.SplitN(nextArmed.Subtitle, " · ", 2)[0]),
			Body:    fmt.Sprintf("%s airs at %s and will be grabbed automatically once a release passes your profile.", episodeName(nextArmed.Subtitle), nextArmed.Time),
			Href:    nextArmed.Href, Stats: []apigen.OverviewStat{}, BackdropPath: backdrop}
	}

	s.arrivals(ctx, admin, queue, info, &out)
	out.Pressure = s.pressure(ctx, now)
	if !admin {
		out.Warnings = 0
	}
	s.requestRail(ctx, p, &out)
	if admin {
		n := s.needsYou(ctx, queue, out.PendingRequests, func(kind string, id int64) string {
			t, _, _ := card(kind, id)
			return t
		})
		out.Needs = &n
	}
	return out, nil
}

// needsYou gathers what waits on a person (phase 9): blocked imports,
// subtitles kept unsynced, open storm warnings, System checks that need a
// look and requests waiting for approval, each with where it's handled.
func (s *Server) needsYou(ctx context.Context, queue []downloads.QueueItem, pending int, titleOf func(kind string, id int64) string) apigen.NeedsSummary {
	out := apigen.NeedsSummary{Items: []apigen.NeedsItem{}}
	// Each waits on someone, so each is ▲ (v0.3.3: a held-up import too).
	add := func(kind apigen.NeedsItemKind, n int, title, detail, href string) {
		if n <= 0 {
			return
		}
		out.Total += n
		out.Items = append(out.Items, apigen.NeedsItem{Kind: kind, Count: n, Title: title, Detail: detail, Href: href, Tone: apigen.NeedsItemToneWarn})
	}
	var blocked []downloads.QueueItem
	for _, q := range queue {
		// v0.4.0 (F13): one the autopilot is trying again isn't waiting on
		// anyone yet.
		if q.Status == "blocked" && !autopilot.Healing(q) {
			blocked = append(blocked, q)
		}
	}
	if len(blocked) > 0 {
		first := blocked[0].Title
		if t := titleOf(blocked[0].ItemKind, blocked[0].ItemID); t != "" {
			first = t
		}
		// The flight's own reason ("Sample only"), as the board says it, not
		// the import's "Import blocked: …" title (v0.3.3).
		why := strings.TrimSuffix(blocked[0].Reason, ".")
		if why == "" {
			why = strings.TrimSuffix(blocked[0].Error, ".")
		}
		if why == "" {
			why = "waiting for a decision"
		} else {
			why = strings.ToLower(why[:1]) + why[1:]
		}
		detail := first + ": " + why
		if len(blocked) > 1 {
			detail += fmt.Sprintf(" · and %d more", len(blocked)-1)
		}
		// ▲, as its flight is ▲ Delayed: it waits on the owner (v0.3.3).
		add(apigen.NeedsItemKindBlocked, len(blocked), plural(len(blocked), "import is held up", "imports are held up"), detail, "/activity")
	}
	if s.Autopilot != nil {
		// v0.4.0: what the autopilot couldn't fix, or asks about (Ask me).
		if cs, err := s.Autopilot.Cards(ctx); err == nil && len(cs) > 0 {
			detail := cs[0].Title
			if len(cs) > 1 {
				detail += fmt.Sprintf(" · and %d more", len(cs)-1)
			}
			add(apigen.NeedsItemKindAutopilot, len(cs), plural(len(cs), "decision from the autopilot", "decisions from the autopilot"), detail, "/activity")
		}
		if v := s.Autopilot.VPN(); v.Down {
			title := "VPN down: torrents paused"
			if v.Paused == 0 {
				title = "VPN down: torrents still running"
			}
			add(apigen.NeedsItemKindVpn, 1, title, v.Reason, "/system")
		}
	}
	if s.Subtitles != nil {
		if probs, err := s.Subtitles.Problems(ctx, 50); err == nil && len(probs) > 0 {
			title := plural(len(probs), "subtitle kept unsynced", "subtitles kept unsynced")
			for _, p := range probs {
				if p.Kind == subtitles.ProblemShift { // a large sync shift to look at (item 115)
					title = plural(len(probs), "subtitle to look at", "subtitles to look at")
					break
				}
			}
			add(apigen.NeedsItemKindSubtitles, len(probs), title,
				probs[0].ItemTitle+" · "+probs[0].LangName+": "+strings.TrimSuffix(probs[0].Problem, "."), "/activity")
		}
	}
	if s.Forecast != nil {
		if ws, err := s.Forecast.Warnings(ctx); err == nil {
			var open []forecast.Warning
			for _, w := range ws {
				if w.Status == "open" {
					open = append(open, w)
				}
			}
			if len(open) > 0 {
				add(apigen.NeedsItemKindStorms, len(open), plural(len(open), "storm warning", "storm warnings"),
					open[0].Title+" · "+open[0].When, "/forecast")
			}
		}
	}
	if s.Health != nil {
		var probs []string
		for _, c := range s.Health.Cached(ctx) {
			// A resting indexer comes back by itself: it doesn't wait on
			// anyone (v0.3.3), though System still lists it.
			// The VPN guard has its own line below (v0.4.0).
			if c.Tone != "ok" && !c.Resting && c.ID != "vpn" {
				probs = append(probs, c.Title)
			}
		}
		if len(probs) > 0 {
			detail := probs[0]
			if len(probs) > 1 {
				detail += fmt.Sprintf(" · and %d more", len(probs)-1)
			}
			add(apigen.NeedsItemKindSystem, len(probs), plural(len(probs), "System check needs a look", "System checks need a look"), detail, "/system")
		}
	}
	if s.Found != nil && s.Found.Mode(ctx) != found.Off {
		// v0.4.1 (item 97): what the disk scan found that no title owns.
		if n := s.Found.CountNew(ctx); n > 0 {
			detail := "In your root folders, not in the library · add, match or ignore"
			if items, err := s.Found.List(ctx); err == nil && len(items) > 0 {
				detail = items[0].Name
				if n > 1 {
					detail += fmt.Sprintf(" · and %d more", n-1)
				}
			}
			add(apigen.NeedsItemKindFound, n, plural(n, "title found on disk", "titles found on disk"), detail, "/library/found")
		}
	}
	if s.Inbox != nil {
		// The music inbox: albums to pick a match for, file, or ignore.
		if n, first := s.Inbox.NeedsYou(ctx); n > 0 {
			detail := first
			if n > 1 {
				detail += fmt.Sprintf(" · and %d more", n-1)
			}
			add(apigen.NeedsItemKindInbox, n, plural(n, "album in the music inbox needs you", "albums in the music inbox need you"), detail, "/music/inbox")
		}
	}
	add(apigen.NeedsItemKindRequests, pending, plural(pending, "request waits for approval", "requests wait for approval"),
		"From the household · approve or decline", "/requests")
	return out
}

func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return strconv.Itoa(n) + " " + many
}

// requestRail fills the Overview's Requests rail: everyone's open ones
// for admins (pending first), the viewer's own for members.
func (s *Server) requestRail(ctx context.Context, p auth.Principal, out *apigen.Overview) {
	if s.Requests == nil {
		return
	}
	u, err := s.actor(ctx, p)
	if err != nil {
		return
	}
	f := requests.Filter{Limit: 60}
	if !u.IsAdmin() {
		f.UserID = u.ID
	}
	list, err := s.Requests.List(ctx, u, f)
	if err != nil {
		return
	}
	rank := map[string]int{requests.Pending: 0, requests.Searching: 1, requests.Approved: 2, requests.Failed: 3, requests.Available: 4, requests.Declined: 5}
	sort.SliceStable(list, func(i, j int) bool { return rank[list[i].Status] < rank[list[j].Status] })
	for _, v := range list {
		if v.Status == requests.Pending {
			out.PendingRequests++
		}
		if len(out.Requests) >= 8 || v.Status == requests.Declined {
			continue
		}
		who := strings.ToUpper(v.User.Name)
		c := apigen.RailCard{Kind: apigen.RailCardKind(map[string]string{"series": "series"}[v.Kind]), Id: v.ID, Title: v.Title,
			PosterPath: v.PosterPath, Href: "/requests"}
		if c.Kind == "" {
			c.Kind = "film"
		}
		if v.ItemID != nil && v.Status == requests.Available {
			c.Href = map[string]string{"film": "/films/", "series": "/series/"}[v.Kind] + strconv.FormatInt(*v.ItemID, 10)
		}
		switch v.Status {
		case requests.Pending:
			c.Tag, c.Tone, c.Status = "? PENDING · "+who, "warn", "needs approval"
			if !u.IsAdmin() {
				c.Tag, c.Status = "? WAITING", "waiting for approval"
			}
		case requests.Available:
			c.Tag, c.Tone, c.Status = "● "+who, "ok", "available"
		case requests.Failed:
			c.Tag, c.Tone, c.Status = "✕ FAILED", "error", v.Reason
		default:
			c.Tag, c.Tone = "REQ · "+who, "brass"
			c.Status = "approved · searching"
			if v.Waiting {
				c.Status = "approved · waiting for release"
			}
		}
		out.Requests = append(out.Requests, c)
	}
}

func episodeName(sub string) string {
	parts := strings.Split(sub, " · ")
	last := parts[len(parts)-1]
	if len(parts) > 1 && last != "premiere" && last != "finale" && last != "series premiere" {
		return "“" + last + "”"
	}
	return parts[0]
}

func dayWordAt(now, at time.Time, f *forecast.Service) string {
	z := f.Today().Location()
	n, a := now.In(z), at.In(z)
	if n.Format("2006-01-02") == a.Format("2006-01-02") {
		if a.Hour() >= 18 {
			return "Tonight"
		}
		return "Today"
	}
	if n.AddDate(0, 0, 1).Format("2006-01-02") == a.Format("2006-01-02") {
		return "Tomorrow"
	}
	return a.Format("Mon 2")
}

func ago(now, t time.Time) string {
	d := now.Sub(t)
	switch {
	case d < time.Hour:
		return fmt.Sprintf("%dm ago", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%dh ago", int(d.Hours()))
	}
	return fmt.Sprintf("%dd ago", int(d.Hours()/24))
}

// pressure is the Overview's barometer: monitored titles on disk against
// those wanted (films available now, episodes that have aired).
func (s *Server) pressure(ctx context.Context, now time.Time) apigen.Pressure {
	var p apigen.Pressure
	profiles := map[int64]decision.Profile{}
	prof := func(id int64) (decision.Profile, bool) {
		if pr, ok := profiles[id]; ok {
			return pr, true
		}
		pr, err := s.Profiles.Get(ctx, id)
		if err != nil {
			return pr, false
		}
		profiles[id] = pr
		return pr, true
	}
	// Films: the state counts (one grouped query), then the files below
	// their profile's cutoff (one joined query).
	var wantedFilms, wantedEpisodes, wantedAlbums int
	if counts, err := s.Films.StateCounts(ctx, now.UnixMilli()); err == nil {
		p.OnDisk += counts["ondisk"]
		p.Wanted += counts["wanted"] + counts["downloading"]
		wantedFilms = counts["wanted"] + counts["downloading"]
		p.Monitored += counts["ondisk"] + counts["wanted"] + counts["downloading"]
	}
	if withFiles, err := s.DB.Q.ListFilmsWithFiles(ctx); err == nil {
		for _, f := range withFiles {
			pr, ok := prof(f.ProfileID)
			if ok && pr.UpgradeAllowed && !decision.CutoffMet(pr, &decision.ExistingFile{QualityID: int(f.FileQualityID), CFScore: int(f.FileCfScore),
				SourceGuessed: library.CutoffSourceGuessed("film", f.FileSceneName, f.FilePath, f.FileQualityID)}) {
				p.CutoffUnmet++
			}
		}
	}
	if ep, err := s.DB.Q.EpisodePressure(ctx, now.UnixMilli()); err == nil {
		p.Monitored += int(ep.Monitored)
		p.OnDisk += int(ep.OnDisk)
		p.Wanted += int(ep.Monitored - ep.OnDisk)
		wantedEpisodes = int(ep.Monitored - ep.OnDisk)
	}
	// Per kind, for the Wanted rail's subtitle (field notes item 5).
	if n, err := s.DB.Q.CountWantedAlbums(ctx, now.UnixMilli()); err == nil {
		wantedAlbums = int(n)
	}
	p.WantedFilms, p.WantedEpisodes, p.WantedAlbums = &wantedFilms, &wantedEpisodes, &wantedAlbums
	recent, _ := s.Downloads.Recent(ctx, 100)
	for _, q := range recent {
		if q.Status == "failed" && q.FinishedAt > now.Add(-7*24*time.Hour).UnixMilli() {
			p.Failed++
		}
	}
	if p.Monitored == 0 {
		p.Word = "Idle"
		return p
	}
	p.Reading = float32(p.OnDisk) / float32(p.Monitored) * 100
	switch {
	case p.Reading >= 95:
		p.Word = "Fair"
	case p.Reading >= 80:
		p.Word = "Change"
	default:
		p.Word = "Stormy"
	}
	return p
}
