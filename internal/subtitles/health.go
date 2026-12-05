package subtitles

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
)

// ToolStatus says whether ffprobe and the sync tool are installed.
type ToolStatus struct {
	FFprobe    string `json:"ffprobe"` // "ffprobe 6.1.2", "" if missing
	FFprobeErr string `json:"ffprobeError"`
	Sync       string `json:"sync"` // "alass 2.0.0"
	SyncErr    string `json:"syncError"`
	checked    time.Time
}

// Tools checks the tools: found ones are cached for ten minutes, a
// missing one for fifteen seconds, so a tool installed after the start
// (or the health check that runs at start) shows up soon.
func (s *Service) Tools(ctx context.Context) ToolStatus {
	s.mu.Lock()
	ttl := 10 * time.Minute
	if s.tools != nil && (s.tools.FFprobeErr != "" || s.tools.SyncErr != "") {
		ttl = 15 * time.Second
	}
	if s.tools != nil && time.Since(s.tools.checked) < ttl {
		t := *s.tools
		s.mu.Unlock()
		return t
	}
	s.mu.Unlock()
	var t ToolStatus
	if s.Prober != nil {
		v, err := s.Prober.Version(ctx)
		t.FFprobe = v
		if err != nil {
			t.FFprobeErr = toolErr(err, "ffprobe")
		}
	} else {
		t.FFprobeErr = "ffprobe isn't set up"
	}
	if s.Syncer != nil {
		v, err := s.Syncer.Version(ctx)
		t.Sync = v
		if err != nil {
			t.SyncErr = toolErr(err, "alass")
		}
	} else {
		t.SyncErr = "no sync tool is set up"
	}
	t.checked = time.Now()
	s.mu.Lock()
	s.tools = &t
	s.mu.Unlock()
	return t
}

func toolErr(err error, name string) string {
	if errors.Is(err, ErrToolMissing) {
		return name + " isn't installed"
	}
	return err.Error()
}

// NeedsFFprobe reports whether subtitles use ffprobe as they are set up: a
// subtitle profile is in use and tracks inside video files count. Health
// then says what a missing ffprobe costs them.
func (s *Service) NeedsFFprobe(ctx context.Context) bool {
	st, _ := s.LoadSettings(ctx)
	if !st.Embedded {
		return false
	}
	profiles, _ := s.ListProfiles(ctx)
	return len(profiles) > 0 && (st.DefaultProfileID != 0 || s.anyAssigned(ctx))
}

// HealthCheck is one System · Health row (the API's shape).
type HealthCheck struct {
	ID, Kind, Title, Detail, State, Tone, Fix, Href string
}

// Health lists the subtitle checks: a provider out of downloads (with its
// reset time), a refused sign-in, missing tools, and a summary row.
func (s *Service) Health(ctx context.Context) []HealthCheck {
	var out []HealthCheck
	st, _ := s.LoadSettings(ctx)
	profiles, _ := s.ListProfiles(ctx)
	vs, _ := s.Providers(ctx)
	now := s.now().UnixMilli()
	ready := []string{}
	for _, v := range vs {
		if !v.Enabled || v.APIKeyLast4 == "" {
			continue
		}
		hc := HealthCheck{ID: "subtitles-" + v.Name, Kind: "subtitles", Tone: "warn", Fix: "Open connections", Href: "/settings/connections"}
		switch {
		case v.Status == "quota" && v.QuotaResetAt > now:
			at := time.UnixMilli(v.QuotaResetAt)
			hc.Title = v.Label + " download quota used up"
			used := ""
			if v.QuotaTotal > 0 {
				used = fmt.Sprintf("All %d of today's downloads are used. ", v.QuotaTotal)
			}
			hc.Detail = used + "Searches go on; subtitle downloads resume at " + s.resumeAt(at) + "."
			hc.State = "▲ Quota used until " + s.clock(at)
		case v.Status == "login" && (v.Username == "" || !v.PasswordSet):
			hc.Title, hc.State = v.Label+" needs your account", "▲ Needs sign-in"
			hc.Detail = "Searches work with the API key alone; downloading subtitles needs your OpenSubtitles.com username and password too."
		case v.Status == "login":
			hc.Tone, hc.Title, hc.State = "error", v.Label+" sign-in refused", "✕ Sign-in refused"
			hc.Detail = firstOr(v.LastError, "The API key, username or password was refused") + "."
		case v.Status == "error":
			hc.Title, hc.State = v.Label+" isn't answering", "▲ Failing"
			hc.Detail = firstOr(v.LastError, "Its last request failed") + ". Searches try again later."
		default:
			left := ""
			if v.QuotaRemaining >= 0 && v.QuotaTotal > 0 {
				left = fmt.Sprintf(" · %d of %d downloads left today", v.QuotaRemaining, v.QuotaTotal)
			}
			ready = append(ready, v.Label+left)
			continue
		}
		out = append(out, hc)
	}
	wanted := len(profiles) > 0 && (st.DefaultProfileID != 0 || s.anyAssigned(ctx))
	t := s.Tools(ctx)
	// A missing ffprobe is one Health line for both of its uses, the file
	// details and the embedded subtitles (v0.3.2): see NeedsFFprobe and the
	// app's ffprobe check.
	if wanted && st.Sync && t.SyncErr != "" {
		out = append(out, HealthCheck{ID: "subtitles-sync", Kind: "subtitles", Tone: "warn", State: "▲ Missing",
			Title:  "The subtitle sync tool isn't available",
			Detail: t.SyncErr + ": downloaded subtitles are kept as they come, without lining them up to the audio.",
			Fix:    "Open media management", Href: "/settings/media"})
	}
	if n, _ := s.DB.Q.CountSubtitleProblems(ctx); n > 0 {
		out = append(out, HealthCheck{ID: "subtitles-problems", Kind: "subtitles", Tone: "warn", State: fmt.Sprintf("▲ %d unsynced", n),
			Title:  fmt.Sprintf("%d subtitle%s kept unsynced", n, plural(int(n))),
			Detail: "Their sync failed, so the unsynced files are in place. Choose what to do in Activity · Needs you.",
			Fix:    "Open activity", Href: "/activity"})
	}
	if !wanted {
		return out
	}
	detail := []string{}
	if len(ready) > 0 {
		detail = append(detail, strings.Join(ready, ", "))
	} else if len(out) == 0 {
		out = append(out, HealthCheck{ID: "subtitles", Kind: "subtitles", Tone: "warn", State: "○ Not set up", Title: "Subtitles",
			Detail: "No subtitle provider is set up, so wanted subtitles can't be fetched. Add OpenSubtitles.com under Connections.",
			Fix:    "Open connections", Href: "/settings/connections"})
		return out
	}
	if t.FFprobe != "" {
		detail = append(detail, t.FFprobe)
	}
	if t.Sync != "" && st.Sync {
		detail = append(detail, t.Sync)
	}
	if len(ready) > 0 {
		out = append(out, HealthCheck{ID: "subtitles", Kind: "subtitles", Tone: "ok", State: "● Ready", Title: "Subtitles",
			Detail: strings.Join(detail, " · "), Fix: "Open connections", Href: "/settings/connections"})
	}
	return out
}

func (s *Service) anyAssigned(ctx context.Context) bool {
	for _, k := range []string{"quality_profile", "film", "series"} {
		rows, _ := s.DB.Q.ListSubtitleAssignments(ctx, k)
		for _, r := range rows {
			if r.ProfileID != nil {
				return true
			}
		}
	}
	return false
}

func firstOr(a, b string) string {
	if strings.TrimSpace(a) != "" {
		return strings.TrimSuffix(strings.TrimSpace(a), ".")
	}
	return b
}

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}

// --- Activity ---

// ActivityItem is one file being worked on.
type ActivityItem struct {
	MediaFileID int64  `json:"mediaFileId"`
	Step        string `json:"step"`
}

// Activity is the Subtitles stage of the Activity pipeline.
type Activity struct {
	Active    []ActivityItem `json:"active"`
	Queued    int            `json:"queued"`
	DoneToday int            `json:"doneToday"`
	Problems  []Problem      `json:"problems"`
}

// ActivityNow reads the stage: what's being fetched or synced now, how many
// searches wait, what was fetched today, and the problems for Needs you.
func (s *Service) ActivityNow(ctx context.Context, since time.Time) (Activity, error) {
	a := Activity{Active: []ActivityItem{}}
	for id, step := range s.Active() {
		a.Active = append(a.Active, ActivityItem{MediaFileID: id, Step: step})
	}
	if s.Jobs != nil {
		if vs, err := s.Jobs.Active(ctx); err == nil {
			for _, v := range vs {
				if (v.Kind == JobSearch || v.Kind == JobResync) && v.Status == "queued" {
					a.Queued++
				}
			}
		}
	}
	var n int64
	err := s.DB.SQL.QueryRowContext(ctx, `SELECT count(*) FROM history WHERE event = 'subtitle' AND at >= ?`, since.UnixMilli()).Scan(&n)
	if err != nil {
		return a, fmt.Errorf("count today's subtitles: %w", err)
	}
	a.DoneToday = int(n)
	a.Problems, err = s.Problems(ctx, 20)
	return a, err
}

// --- manual search from the item page ---

// Candidates searches every provider for one wanted subtitle of a file and
// returns everything found, scored, best first (nothing is downloaded).
func (s *Service) Candidates(ctx context.Context, mediaFileID int64, lang string, forced bool) ([]Candidate, Profile, error) {
	r, err := s.Ref(ctx, mediaFileID)
	if err != nil {
		return nil, Profile{}, err
	}
	a := s.ProfileOf(ctx, r)
	p := Profile{Languages: []string{lang}, Forced: "no", HearingImpaired: "avoid", MinScore: 0}
	if a.Profile != nil {
		p = *a.Profile
	}
	lang = Normalize(lang)
	if lang == "" {
		return nil, p, errors.New("pick a language")
	}
	providers := s.live(ctx)
	if len(providers) == 0 {
		if labels, until, all := s.Resting(ctx); all {
			return nil, p, s.restingError(labels, until)
		}
		return nil, p, errors.New("no subtitle provider is set up: add OpenSubtitles.com under Settings · Connections")
	}
	hash, _ := MovieHash(r.Path)
	target := r.target()
	out := []Candidate{}
	var lastErr error
	for _, lp := range providers {
		cs, err := lp.p.Search(ctx, r.query([]string{lang}, forced, p.HearingImpaired, hash))
		if err != nil {
			lastErr = err
			continue
		}
		for i := range cs {
			if cs[i].Lang != lang || cs[i].Forced != forced {
				continue
			}
			if hash == "" {
				cs[i].HashMatch = false
			}
			Score(&cs[i], target)
			out = append(out, cs[i])
		}
	}
	if len(out) == 0 && lastErr != nil {
		return nil, p, lastErr
	}
	Rank(out, p.HearingImpaired)
	return out, p, nil
}

// DownloadCandidate fetches one chosen candidate (manual pick), syncs and
// places it, replacing any download for the same language.
func (s *Service) DownloadCandidate(ctx context.Context, mediaFileID int64, c Candidate) (TrackState, error) {
	unlock, err := s.lockFile(ctx, mediaFileID)
	if err != nil {
		return TrackState{}, err
	}
	defer unlock()
	r, err := s.Ref(ctx, mediaFileID)
	if err != nil {
		return TrackState{}, err
	}
	st, _ := s.LoadSettings(ctx)
	c.Lang = Normalize(c.Lang)
	var lp *liveProvider
	for _, x := range s.live(ctx) {
		if x.row.Name == c.Provider {
			lp = x
		}
	}
	if lp == nil {
		if labels, until, _ := s.Resting(ctx); slices.Contains(labels, ProviderLabels[c.Provider]) {
			return TrackState{}, s.restingError([]string{ProviderLabels[c.Provider]}, until)
		}
		return TrackState{}, errors.New("that subtitle provider isn't set up or is turned off")
	}
	if !lp.quotaUntil.IsZero() && s.now().Before(lp.quotaUntil) {
		return TrackState{}, &QuotaError{Provider: ProviderLabels[c.Provider], ResetAt: lp.quotaUntil}
	}
	Score(&c, r.target())
	w := Want{Lang: c.Lang, Forced: c.Forced}
	rows, _ := s.DB.Q.ListSubtitleFiles(ctx, mediaFileID)
	var old dbgen.SubtitleFile
	for _, row := range rows {
		if row.Source == "download" && row.Lang == w.Lang && (row.Forced == 1) == w.Forced {
			old = row
		}
	}
	s.setActive(mediaFileID, r.Label()+" · fetching "+c.Lang)
	defer s.setActive(mediaFileID, "")
	row, err := s.downloadAndPlace(ctx, r, lp, c, w, st, old.ID != 0, old, processOpts{reason: "manual",
		step: func(m string) { s.setActive(mediaFileID, m) }})
	if err != nil {
		return TrackState{}, err
	}
	return s.trackOf(row), nil
}

// carriedProfile is what a Bazarr import left for phase 7: language
// profiles and which films and series used them.
type carriedProfile struct {
	Profile struct {
		ProfileID int    `json:"profileId"`
		Name      string `json:"name"`
		Items     []struct {
			Language string `json:"language"`
			Forced   any    `json:"forced"`
			HI       any    `json:"hi"`
		} `json:"items"`
	} `json:"profile"`
	Choice string `json:"choice"` // map | first
}

func truthy(v any) string {
	switch x := v.(type) {
	case bool:
		if x {
			return "true"
		}
		return "false"
	case string:
		return strings.ToLower(strings.TrimSpace(x))
	}
	return "false"
}

// ConsumeCarried turns the Bazarr language profiles a phase 3 import
// carried into subtitle profiles, and applies them: to everything (as the
// default) when every film and series used the same one, otherwise to each
// film and series that used it. Idempotent. Assignments wait while Sonarr
// series are still being brought in.
func (s *Service) ConsumeCarried(ctx context.Context, seriesPending bool) ([]string, error) {
	items, err := s.DB.Q.ListCarriedItems(ctx, "subtitle_profile")
	if err != nil {
		return nil, fmt.Errorf("list carried subtitle profiles: %w", err)
	}
	var notes []string
	made := map[int]int64{} // Bazarr profile id → ours
	for _, it := range items {
		var cp carriedProfile
		reason := ""
		var target *int64
		if err := json.Unmarshal([]byte(it.PayloadJson), &cp); err != nil {
			reason = "skipped: the carried record couldn't be read"
		} else {
			p := Profile{Name: cp.Profile.Name, Forced: "no", HearingImpaired: "avoid", MinScore: 40}
			forcedN, hiN, n := 0, 0, 0
			for _, item := range cp.Profile.Items {
				if c := Normalize(item.Language); c != "" {
					p.Languages = append(p.Languages, c)
					n++
					switch truthy(item.Forced) {
					case "true":
						forcedN += 2
					case "both":
						forcedN++
					}
					if truthy(item.HI) == "true" {
						hiN++
					}
				}
			}
			if cp.Choice == "first" && len(p.Languages) > 1 {
				p.Languages = p.Languages[:1]
				p.Name = LanguageName(p.Languages[0])
			}
			switch {
			case n > 0 && forcedN == 2*n:
				// The owner's rule for a forced-only profile (item 115):
				// forced parts in a film you understand, full subtitles in
				// one you don't, where Bazarr gave such a film nothing.
				p.Forced = ForcedByAudio
			case forcedN > 0:
				p.Forced = "also"
			}
			switch {
			case n > 0 && hiN == n:
				p.HearingImpaired = "only"
			case hiN > 0:
				p.HearingImpaired = "prefer"
			}
			if existing, err := s.DB.Q.GetSubtitleProfileByName(ctx, p.Name); err == nil {
				made[cp.Profile.ProfileID] = existing.ID
				id := existing.ID
				target = &id
				reason = fmt.Sprintf("matched the existing subtitle profile “%s”", p.Name)
			} else if created, err := s.CreateProfile(ctx, p); err != nil {
				reason = "skipped: " + err.Error()
			} else {
				made[cp.Profile.ProfileID] = created.ID
				id := created.ID
				target = &id
				reason = fmt.Sprintf("became subtitle profile “%s” (%s)", created.Name, strings.Join(created.Languages, ", "))
				notes = append(notes, fmt.Sprintf("Bazarr's “%s” is now the subtitle profile “%s”.", cp.Profile.Name, created.Name))
			}
		}
		if err := s.DB.Q.ConsumeCarriedItem(ctx, dbgen.ConsumeCarriedItemParams{Now: s.now().UnixMilli(), TargetID: target, Reason: reason,
			Source: it.Source, Kind: it.Kind, SourceID: it.SourceID}); err != nil {
			return notes, err
		}
		s.Log.Info("carried subtitle profile consumed", "name", it.Title, "outcome", reason)
	}
	// Profiles consumed in an earlier run.
	if len(made) == 0 {
		// A short map would leave assignments unmapped and then consumed
		// (item 175): a read that fails stops here, and they wait.
		if err := s.consumedProfiles(ctx, made); err != nil {
			return notes, err
		}
	}
	assigns, err := s.DB.Q.ListCarriedItems(ctx, "subtitle_assignments")
	if err != nil || len(assigns) == 0 {
		return notes, err
	}
	if seriesPending {
		return notes, nil // series ids aren't known yet; next time
	}
	type use struct {
		kind  string
		app   string
		field string
		ids   map[int]int // old id → Bazarr profile (0 = none)
	}
	uses := map[string]*use{}
	for _, it := range assigns {
		var raw struct {
			Data []map[string]any `json:"data"`
		}
		_ = json.Unmarshal([]byte(it.PayloadJson), &raw)
		u := &use{kind: "film", app: "radarr", field: "radarrId", ids: map[int]int{}}
		if it.SourceID == "series" {
			u = &use{kind: "series", app: "sonarr", field: "sonarrSeriesId", ids: map[int]int{}}
		}
		for _, d := range raw.Data {
			oid, _ := d[u.field].(float64)
			pid, _ := d["profileId"].(float64)
			if oid > 0 {
				u.ids[int(oid)] = int(pid)
			}
		}
		uses[it.SourceID] = u
	}
	// Everything on one profile: make it the default.
	distinct := map[int]bool{}
	for _, u := range uses {
		for _, pid := range u.ids {
			distinct[pid] = true
		}
	}
	applied := 0
	if len(distinct) == 1 {
		for pid := range distinct {
			if ours, ok := made[pid]; ok {
				st, _ := s.LoadSettings(ctx)
				st.DefaultProfileID = ours
				if err := s.Settings.SaveJSON(ctx, SettingsKey, st); err != nil {
					return notes, err
				}
				p, _ := s.GetProfile(ctx, ours)
				notes = append(notes, fmt.Sprintf("Subtitle profile “%s” is the default for every film and series.", p.Name))
				applied = -1
			}
		}
	}
	if applied == 0 {
		for _, u := range uses {
			for oid, pid := range u.ids {
				id, err := s.DB.Q.FindMigratedTarget(ctx, dbgen.FindMigratedTargetParams{App: u.app, Kind: u.kind, SourceID: fmt.Sprint(oid)})
				if err != nil {
					continue
				}
				if ours, ok := made[pid]; ok && pid != 0 {
					_ = s.Assign(ctx, u.kind, id, ModeProfile, ours)
				} else {
					_ = s.Assign(ctx, u.kind, id, ModeNone, 0)
				}
				applied++
			}
		}
		if applied > 0 {
			notes = append(notes, fmt.Sprintf("Bazarr's subtitle profiles were applied to %d films and series.", applied))
		}
	}
	for _, it := range assigns {
		if err := s.DB.Q.ConsumeCarriedItem(ctx, dbgen.ConsumeCarriedItemParams{Now: s.now().UnixMilli(), Reason: "applied to " + filepath.Base(it.SourceID),
			Source: it.Source, Kind: it.Kind, SourceID: it.SourceID}); err != nil {
			return notes, err // applied again next run, which changes nothing
		}
	}
	return notes, nil
}

// consumedProfiles fills made with the Bazarr profiles an earlier run
// already turned into subtitle profiles. A read that fails part-way is an
// error, never a shorter map (item 175).
func (s *Service) consumedProfiles(ctx context.Context, made map[int]int64) error {
	rows, err := s.DB.SQL.QueryContext(ctx, `SELECT source_id, target_id FROM migrate_items
WHERE kind = 'subtitle_profile' AND app = 'bazarr' AND target_id IS NOT NULL`)
	if err != nil {
		return fmt.Errorf("read the subtitle profiles carried earlier: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var sid string
		var tid int64
		if err := rows.Scan(&sid, &tid); err != nil {
			return fmt.Errorf("read a subtitle profile carried earlier: %w", err)
		}
		var n int
		_, _ = fmt.Sscan(sid, &n)
		made[n] = tid
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("read the subtitle profiles carried earlier: %w", err)
	}
	return nil
}

// resumeAt is "16:17" today, or "06:10 on Sat 21 Nov".
// restingError says the providers rest after a refused sign-in, until
// when: not "not set up" (field notes item 129, R5-8). It's an ErrAuth, so
// the API's next step is to check the account.
func (s *Service) restingError(labels []string, until time.Time) error {
	return &AuthError{Message: fmt.Sprintf("%s is resting after a refused sign-in until %s", strings.Join(labels, " and "), s.resumeAt(until))}
}

func (s *Service) resumeAt(t time.Time) string {
	t = t.In(s.zone())
	now := s.now().In(s.zone())
	if t.Year() == now.Year() && t.YearDay() == now.YearDay() {
		return t.Format("15:04")
	}
	return t.Format("15:04 on Mon 2 Jan")
}
