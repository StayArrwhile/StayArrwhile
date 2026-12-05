package migrate

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"strings"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/compat/sonarrfmt"
	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/decision"
	"github.com/stayarrwhile/stayarrwhile/internal/jobs"
	"github.com/stayarrwhile/stayarrwhile/internal/library"
	"github.com/stayarrwhile/stayarrwhile/internal/parser"
	"github.com/stayarrwhile/stayarrwhile/internal/quality"
)

// JobSeries brings the Sonarr data phase 3 carried into the series tables.
const JobSeries = "migrate_series"

// The Sonarr shapes phase 4 reads from carried payloads.
type sSeriesFull struct {
	sSeries
	AirTime         string `json:"airTime"`
	Network         string `json:"network"`
	Overview        string `json:"overview"`
	Status          string `json:"status"`
	Runtime         int    `json:"runtime"`
	ImdbID          string `json:"imdbId"`
	Certification   string `json:"certification"`
	SeasonFolder    *bool  `json:"seasonFolder"`
	MonitorNewItems string `json:"monitorNewItems"`
	Genres          []string
	Seasons         []struct {
		SeasonNumber int  `json:"seasonNumber"`
		Monitored    bool `json:"monitored"`
	} `json:"seasons"`
	AlternateTitles []struct {
		Title             string `json:"title"`
		SeasonNumber      *int   `json:"seasonNumber"`
		SceneSeasonNumber *int   `json:"sceneSeasonNumber"`
	} `json:"alternateTitles"`
	Added string `json:"added"`
}

type sEpisode struct {
	ID                         int    `json:"id"`
	SeasonNumber               int    `json:"seasonNumber"`
	EpisodeNumber              int    `json:"episodeNumber"`
	AbsoluteEpisodeNumber      int    `json:"absoluteEpisodeNumber"`
	SceneAbsoluteEpisodeNumber int    `json:"sceneAbsoluteEpisodeNumber"`
	SceneSeasonNumber          *int   `json:"sceneSeasonNumber"`
	SceneEpisodeNumber         *int   `json:"sceneEpisodeNumber"`
	Title                      string `json:"title"`
	Overview                   string `json:"overview"`
	AirDate                    string `json:"airDate"`
	AirDateUtc                 string `json:"airDateUtc"`
	Runtime                    int    `json:"runtime"`
	Monitored                  bool   `json:"monitored"`
	EpisodeFileID              int    `json:"episodeFileId"`
	FinaleType                 string `json:"finaleType"`
}

type sEpisodeFileFull struct {
	sEpisodeFile
	ReleaseGroup      string `json:"releaseGroup"`
	SceneName         string `json:"sceneName"`
	CustomFormatScore int    `json:"customFormatScore"`
	DateAdded         string `json:"dateAdded"`
	Languages         []struct {
		Name string `json:"name"`
	} `json:"languages"`
	// MediaInfo is Sonarr's own reading of the file, kept as it came since
	// v0.3.2 (as Radarr's is), so "your copy" has facts before StayArrwhile
	// has read the file itself. mediainfo.Decode reads it.
	MediaInfo json.RawMessage `json:"mediaInfo"`
}

// SeriesResult says what consuming the carried Sonarr data did.
type SeriesResult struct {
	Series        int      `json:"series"`
	Episodes      int      `json:"episodes"`
	FilesLinked   int      `json:"filesLinked"`
	FilesMissing  int      `json:"filesMissing"`
	Formats       int      `json:"formats"`
	Sizes         int      `json:"sizes"`
	DelayProfiles int      `json:"delayProfiles"`
	Naming        bool     `json:"naming"`
	Notes         []string `json:"notes"`
}

// PendingSeries counts carried Sonarr items not yet brought in.
func (s *Service) PendingSeries(ctx context.Context) int {
	n, err := s.DB.Q.CountCarriedPending(ctx)
	if err != nil {
		return 0
	}
	return int(n)
}

// RegisterSeries adds the job that brings carried Sonarr data in.
func (s *Service) RegisterSeries(q *jobs.Queue) {
	q.Register(jobs.Kind{Name: JobSeries, Label: "Bring in series from Sonarr", Pool: "migrate", Handler: s.seriesJob})
}

func (s *Service) seriesJob(ctx context.Context, r *jobs.Run) error {
	res, err := s.ConsumeSeries(ctx)
	if err != nil {
		return err
	}
	msg := fmt.Sprintf("%d series and %d episodes brought in from Sonarr · %d files linked in place", res.Series, res.Episodes, res.FilesLinked)
	if res.FilesMissing > 0 {
		msg += fmt.Sprintf(" · %d files not found (wanted)", res.FilesMissing)
	}
	if res.Series > 0 && s.AfterSeries != nil {
		if notes := s.AfterSeries(ctx); len(notes) > 0 {
			msg += " · " + strings.Join(notes, " ")
		}
	}
	r.Progress(ctx, 1, msg)
	return nil
}

func (s *Service) consume(ctx context.Context, it dbgen.MigrateItem, target *int64, reason string) error {
	return s.DB.Q.ConsumeCarriedItem(ctx, dbgen.ConsumeCarriedItemParams{Now: s.Clock.Now().UnixMilli(), TargetID: target,
		Reason: reason, Source: it.Source, Kind: it.Kind, SourceID: it.SourceID})
}

// ConsumeSeries turns the Sonarr data phase 3 carried into real rows:
// series with their seasons and episodes (files linked in place, never
// touched), scene numbering, naming for daily and anime series, series
// size limits, Sonarr-only custom formats and delay profiles. It is
// idempotent: consumed rows are marked and skipped next time.
func (s *Service) ConsumeSeries(ctx context.Context) (SeriesResult, error) {
	res := SeriesResult{Notes: []string{}}
	if err := s.consumeNaming(ctx, &res); err != nil {
		return res, err
	}
	if err := s.consumeSizes(ctx, &res); err != nil {
		return res, err
	}
	if err := s.consumeFormats(ctx, &res); err != nil {
		return res, err
	}
	if err := s.consumeDelays(ctx, &res); err != nil {
		return res, err
	}
	items, err := s.DB.Q.ListCarriedItems(ctx, "series")
	if err != nil {
		return res, err
	}
	for _, it := range items {
		if ctx.Err() != nil {
			return res, ctx.Err()
		}
		if err := s.consumeOneSeries(ctx, it, &res); err != nil {
			if ctx.Err() != nil {
				return res, ctx.Err()
			}
			if err := s.notBroughtIn(ctx, it, err, &res.Notes); err != nil {
				return res, err
			}
		}
	}
	if res.Series > 0 {
		s.Log.Info("series brought in from Sonarr", "series", res.Series, "episodes", res.Episodes, "files_linked", res.FilesLinked,
			"files_missing", res.FilesMissing)
	}
	return res, nil
}

var sonarrMultiStyles = map[int]string{0: "extend", 1: "duplicate", 2: "repeat", 3: "scene", 4: "range", 5: "prefixedRange"}

func (s *Service) consumeNaming(ctx context.Context, res *SeriesResult) error {
	items, err := s.DB.Q.ListCarriedItems(ctx, "naming")
	if err != nil {
		return err
	}
	for _, it := range items {
		var n struct {
			RenameEpisodes        *bool  `json:"renameEpisodes"`
			MultiEpisodeStyle     *int   `json:"multiEpisodeStyle"`
			StandardEpisodeFormat string `json:"standardEpisodeFormat"`
			DailyEpisodeFormat    string `json:"dailyEpisodeFormat"`
			AnimeEpisodeFormat    string `json:"animeEpisodeFormat"`
			SeriesFolderFormat    string `json:"seriesFolderFormat"`
			SeasonFolderFormat    string `json:"seasonFolderFormat"`
		}
		if err := json.Unmarshal([]byte(it.PayloadJson), &n); err != nil {
			return s.consume(ctx, it, nil, "Sonarr naming couldn't be read")
		}
		mm, err := s.Settings.MediaManagement(ctx)
		if err != nil {
			return err
		}
		join := func(file string) string {
			parts := []string{}
			for _, p := range []string{n.SeriesFolderFormat, n.SeasonFolderFormat, file} {
				if p != "" {
					parts = append(parts, p)
				}
			}
			return strings.Join(parts, "/")
		}
		if n.DailyEpisodeFormat != "" {
			mm.DailyPattern = join(n.DailyEpisodeFormat)
		}
		if n.AnimeEpisodeFormat != "" {
			mm.AnimePattern = join(n.AnimeEpisodeFormat)
		}
		if n.RenameEpisodes != nil {
			mm.RenameEpisodes = *n.RenameEpisodes
		}
		if n.MultiEpisodeStyle != nil {
			if st, ok := sonarrMultiStyles[*n.MultiEpisodeStyle]; ok {
				mm.MultiEpisodeStyle = st
			}
		}
		if err := mm.Validate(); err != nil {
			res.Notes = append(res.Notes, "Sonarr's daily or anime naming couldn't be used as it is; the defaults stay.")
			return s.consume(ctx, it, nil, "naming kept as defaults: "+err.Error())
		}
		if err := s.Settings.SaveMediaManagement(ctx, nil, mm); err != nil {
			return err
		}
		res.Naming = true
		if err := s.consume(ctx, it, nil, "daily and anime naming, multi-episode style and renaming"); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) consumeSizes(ctx context.Context, res *SeriesResult) error {
	items, err := s.DB.Q.ListCarriedItems(ctx, "quality_definitions")
	if err != nil {
		return err
	}
	for _, it := range items {
		if it.App != string(Sonarr) {
			continue
		}
		var defs []struct {
			Quality struct {
				Name string `json:"name"`
			} `json:"quality"`
			Title         string   `json:"title"`
			MinSize       float64  `json:"minSize"`
			MaxSize       *float64 `json:"maxSize"`
			PreferredSize *float64 `json:"preferredSize"`
		}
		_ = json.Unmarshal([]byte(it.PayloadJson), &defs)
		for _, d := range defs {
			q, ok := quality.ByName(d.Quality.Name)
			if !ok {
				continue
			}
			def := decision.QualityDefinition{QualityID: q.ID, Title: q.Name, MinSize: d.MinSize}
			if d.MaxSize != nil {
				def.MaxSize = *d.MaxSize
			}
			if d.PreferredSize != nil {
				def.PreferredSize = *d.PreferredSize
			}
			if err := s.Profiles.SaveTVDefinition(ctx, def); err == nil {
				res.Sizes++
			}
		}
		if err := s.consume(ctx, it, nil, fmt.Sprintf("%d series quality sizes", res.Sizes)); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) consumeFormats(ctx context.Context, res *SeriesResult) error {
	items, err := s.DB.Q.ListCarriedItems(ctx, "custom_format")
	if err != nil {
		return err
	}
	for _, it := range items {
		if it.App != string(Sonarr) {
			continue
		}
		var cf map[string]any
		if err := json.Unmarshal([]byte(it.PayloadJson), &cf); err != nil {
			if err := s.consume(ctx, it, nil, "couldn't be read"); err != nil {
				return err
			}
			continue
		}
		// Sonarr's sources, raw ones included, as the Sonarr API takes them
		// (item 133, R9-7).
		specs, _ := cf["specifications"].([]any)
		cf["specifications"] = sonarrfmt.SpecsToRadarr(specs)
		delete(cf, "id")
		raw, _ := json.Marshal(cf)
		created, err := s.Profiles.ImportFormats(ctx, raw)
		if err != nil {
			res.Notes = append(res.Notes, fmt.Sprintf("Sonarr custom format %q couldn't be brought in: %v", it.Title, err))
			if err := s.consume(ctx, it, nil, "couldn't be brought in: "+err.Error()); err != nil {
				return err
			}
			continue
		}
		var target *int64
		if len(created) > 0 {
			id := int64(created[0].ID)
			target = &id
		}
		res.Formats++
		if err := s.consume(ctx, it, target, "created with Sonarr's sources mapped"); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) consumeDelays(ctx context.Context, res *SeriesResult) error {
	items, err := s.DB.Q.ListCarriedItems(ctx, "delay_profile")
	if err != nil {
		return err
	}
	for _, it := range items {
		if it.App != string(Sonarr) {
			continue
		}
		var d struct {
			PreferredProtocol string `json:"preferredProtocol"`
			UsenetDelay       int    `json:"usenetDelay"`
			TorrentDelay      int    `json:"torrentDelay"`
			Bypass            bool   `json:"bypassIfHighestQuality"`
			Order             int    `json:"order"`
			Tags              []int  `json:"tags"`
		}
		_ = json.Unmarshal([]byte(it.PayloadJson), &d)
		existing, err := s.Profiles.Delays(ctx)
		if err != nil {
			return err
		}
		reason := ""
		for _, e := range existing {
			if len(e.Tags) == 0 && len(d.Tags) == 0 {
				same := string(e.PreferredProtocol) == d.PreferredProtocol && int(e.UsenetDelay/time.Minute) == d.UsenetDelay &&
					int(e.TorrentDelay/time.Minute) == d.TorrentDelay
				if same {
					reason = "the same as the default delay profile"
				} else {
					reason = fmt.Sprintf("StayArrwhile has one default delay profile for films and series; it keeps its own (Sonarr's waited %d min for usenet, %d for torrents)",
						d.UsenetDelay, d.TorrentDelay)
					res.Notes = append(res.Notes, "Sonarr's default delay profile differs from the one in use: "+reason+". Change it under Profiles if you prefer Sonarr's.")
				}
			}
		}
		if reason == "" && len(d.Tags) > 0 {
			reason = "tagged in Sonarr; tags didn't come over, so it wasn't created"
			res.Notes = append(res.Notes, "A tagged Sonarr delay profile wasn't brought in because its tags didn't come over.")
		}
		if reason == "" {
			proto := decision.Protocol(d.PreferredProtocol)
			if proto != decision.Torrent {
				proto = decision.Usenet
			}
			if _, err := s.Profiles.SaveDelay(ctx, decision.DelayProfile{Order: d.Order, PreferredProtocol: proto,
				UsenetDelay: decision.Minutes(d.UsenetDelay), TorrentDelay: decision.Minutes(d.TorrentDelay), BypassIfHighestQuality: d.Bypass}); err != nil {
				return err
			}
			reason = "created"
			res.DelayProfiles++
		}
		if err := s.consume(ctx, it, nil, reason); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) consumeOneSeries(ctx context.Context, it dbgen.MigrateItem, res *SeriesResult) error {
	var payload carriedSeries
	if err := json.Unmarshal([]byte(it.PayloadJson), &payload); err != nil {
		return s.consume(ctx, it, nil, "the carried data couldn't be read")
	}
	var ss sSeriesFull
	_ = json.Unmarshal(payload.Series, &ss)
	var eps []sEpisode
	_ = json.Unmarshal(payload.Episodes, &eps)
	var files []sEpisodeFileFull
	_ = json.Unmarshal(payload.EpisodeFiles, &files)
	local := strings.ReplaceAll(payload.LocalPath, `\`, "/")
	if local == "" {
		local = ss.Path
	}
	if s.rootUnseen(local, len(files), &res.Notes, it.Title) {
		return nil // stays carried: brought in once the folder can be seen
	}
	// Already here (added by hand since, or matched by TVDB id)?
	if ss.TvdbID > 0 {
		if sr, err := s.DB.Q.GetSeriesByTVDB(ctx, int64(ss.TvdbID)); err == nil {
			return s.consume(ctx, it, &sr.ID, "already in the library")
		}
	}
	if ss.TmdbID > 0 {
		if sr, err := s.DB.Q.GetSeriesByTMDB(ctx, int64(ss.TmdbID)); err == nil {
			return s.consume(ctx, it, &sr.ID, "already in the library")
		}
	}
	profileID := int64(0)
	if p, err := s.DB.Q.GetQualityProfileByName(ctx, payload.Profile); err == nil {
		profileID = p.ID
	} else {
		profiles, _ := s.Profiles.List(ctx)
		for _, p := range profiles {
			if profileID == 0 || p.Name == "HD-1080p" {
				profileID = int64(p.ID)
			}
		}
	}
	var rootID *int64
	if roots, err := s.DB.Q.ListRootFolders(ctx); err == nil {
		for _, r := range roots {
			rp := strings.TrimRight(strings.ReplaceAll(r.Path, `\`, "/"), "/")
			if r.Kind == "tv" && strings.HasPrefix(local, rp+"/") {
				id := r.ID
				rootID = &id
			}
		}
	}
	seriesType := ss.SeriesType
	if seriesType != "daily" && seriesType != "anime" {
		seriesType = "standard"
	}
	monitorNew := "all"
	if ss.MonitorNewItems == "none" {
		monitorNew = "none"
	}
	seasonFolder := ss.SeasonFolder == nil || *ss.SeasonFolder
	var alts []library.AltTitle
	for _, a := range ss.AlternateTitles {
		season := -1
		if a.SceneSeasonNumber != nil {
			season = *a.SceneSeasonNumber
		} else if a.SeasonNumber != nil {
			season = *a.SeasonNumber
		}
		alts = append(alts, library.AltTitle{Title: a.Title, Season: season})
	}
	if alts == nil {
		alts = []library.AltTitle{}
	}
	altJSON, _ := json.Marshal(alts)
	genres, _ := json.Marshal(nonEmpty(ss.Genres))
	tmdbID := int64(ss.TmdbID)
	if tmdbID == 0 {
		tmdbID = -int64(ss.TvdbID) // resolved from TMDB by the next refresh
	}
	airTime, _ := library.NormalAirTime(ss.AirTime)
	added := s.Clock.Now().UnixMilli()
	if t, err := time.Parse(time.RFC3339, ss.Added); err == nil {
		added = t.UnixMilli()
	}
	tx, err := s.DB.SQL.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	q := s.DB.Q.WithTx(tx)
	sr, err := q.CreateSeries(ctx, dbgen.CreateSeriesParams{
		TmdbID: tmdbID, TvdbID: int64(ss.TvdbID), ImdbID: ss.ImdbID, Title: ss.Title, OriginalTitle: ss.Title,
		SortTitle: library.SortTitle(ss.Title), CleanTitle: parser.CleanTitle(ss.Title), Year: int64(ss.Year), Overview: ss.Overview,
		TmdbStatus: map[string]string{"ended": "Ended", "upcoming": "In Production"}[ss.Status], Network: ss.Network,
		Certification: ss.Certification, GenresJson: string(genres), AltTitlesJson: string(altJSON), Runtime: int64(ss.Runtime),
		SeriesType: seriesType, Monitored: b2i(ss.Monitored), MonitorNew: monitorNew, ProfileID: profileID, RootFolderID: rootID,
		Path: local, SeasonFolder: b2i(seasonFolder), AirTime: airTime, SeasonPack: "auto", AddedAt: added,
	})
	if err != nil {
		return fmt.Errorf("create series: %w", err)
	}
	if sr.TmdbStatus == "" {
		if _, err := tx.ExecContext(ctx, "UPDATE series SET tmdb_status = 'Returning Series' WHERE id = ?", sr.ID); err != nil {
			return fmt.Errorf("set the series' status: %w", err)
		}
	}
	for _, se := range ss.Seasons {
		if err := q.UpsertSeason(ctx, dbgen.UpsertSeasonParams{SeriesID: sr.ID, Number: int64(se.SeasonNumber), Monitored: b2i(se.Monitored)}); err != nil {
			return err
		}
	}
	// Files first, linked in place (Stat only, never opened or moved).
	fileIDs := map[int]int64{}
	for _, f := range files {
		p := strings.ReplaceAll(f.Path, `\`, "/")
		if f.RelativePath != "" {
			p = path.Join(local, strings.ReplaceAll(f.RelativePath, `\`, "/"))
		}
		if _, err := s.fsys().Stat(p); err != nil {
			res.FilesMissing++
			continue
		}
		qq, _ := quality.ByName(f.Quality.Quality.Name)
		langs := []string{}
		for _, l := range f.Languages {
			langs = append(langs, strings.ToLower(l.Name))
		}
		lj, _ := json.Marshal(langs)
		addedAt := added
		if t, err := time.Parse(time.RFC3339, f.DateAdded); err == nil {
			addedAt = t.UnixMilli()
		}
		info := "{}"
		if len(f.MediaInfo) > 0 && f.MediaInfo[0] == '{' {
			info = string(f.MediaInfo)
		}
		row, err := q.CreateMediaFile(ctx, dbgen.CreateMediaFileParams{
			Kind: "episode", ItemID: sr.ID, Path: p, Size: f.Size, QualityID: int64(qq.ID),
			RevisionVersion: int64(max(f.Quality.Revision.Version, 1)), RevisionReal: int64(f.Quality.Revision.Real),
			IsRepack: b2i(f.Quality.Revision.IsRepack), CfScore: int64(f.CustomFormatScore), ReleaseGroup: f.ReleaseGroup,
			SceneName: f.SceneName, LanguagesJson: string(lj), MediainfoJson: info, DateAdded: addedAt,
		})
		if err != nil {
			if strings.Contains(err.Error(), "UNIQUE") {
				res.Notes = append(res.Notes, fmt.Sprintf("%s is already known; it wasn't linked twice.", path.Base(p)))
				continue
			}
			return fmt.Errorf("link %s: %w", path.Base(p), err)
		}
		fileIDs[f.ID] = row.ID
		res.FilesLinked++
	}
	zone := s.zoneFromSonarr(eps, airTime)
	if zone != "" {
		if err := q.SetSeriesZone(ctx, dbgen.SetSeriesZoneParams{ID: sr.ID, Timezone: zone}); err != nil {
			return err
		}
	}
	for _, e := range eps {
		utc := int64(0)
		if t, err := time.Parse(time.RFC3339, e.AirDateUtc); err == nil {
			utc = t.UnixMilli()
		}
		finale := ""
		if e.FinaleType == "season" || e.FinaleType == "series" || e.FinaleType == "midseason" {
			finale = strings.Replace(e.FinaleType, "midseason", "mid_season", 1)
		}
		row, err := q.UpsertEpisode(ctx, dbgen.UpsertEpisodeParams{
			SeriesID: sr.ID, SeasonNumber: int64(e.SeasonNumber), EpisodeNumber: int64(e.EpisodeNumber),
			AbsoluteNumber: int64(e.AbsoluteEpisodeNumber), Title: e.Title, Overview: e.Overview, AirDate: e.AirDate,
			AirDateUtc: utc, Runtime: int64(e.Runtime), Finale: finale, Monitored: b2i(e.Monitored),
		})
		if err != nil {
			return fmt.Errorf("episode S%02dE%02d: %w", e.SeasonNumber, e.EpisodeNumber, err)
		}
		if fid, ok := fileIDs[e.EpisodeFileID]; ok && e.EpisodeFileID > 0 {
			if err := q.SetEpisodeFile(ctx, dbgen.SetEpisodeFileParams{ID: row.ID, FileID: &fid}); err != nil {
				return err
			}
		}
		// Scene numbering, as Sonarr knew it.
		if e.SceneAbsoluteEpisodeNumber > 0 || (e.SceneSeasonNumber != nil && e.SceneEpisodeNumber != nil &&
			(*e.SceneSeasonNumber != e.SeasonNumber || *e.SceneEpisodeNumber != e.EpisodeNumber)) {
			m := dbgen.AddSceneMappingParams{SeriesID: sr.ID, Source: "sonarr", SceneSeason: -1, SceneEpisode: -1, SceneAbsolute: -1,
				SeasonNumber: int64(e.SeasonNumber), EpisodeNumber: int64(e.EpisodeNumber)}
			if e.SceneAbsoluteEpisodeNumber > 0 {
				m.SceneAbsolute = int64(e.SceneAbsoluteEpisodeNumber)
			}
			if e.SceneSeasonNumber != nil && e.SceneEpisodeNumber != nil {
				m.SceneSeason, m.SceneEpisode = int64(*e.SceneSeasonNumber), int64(*e.SceneEpisodeNumber)
			}
			if err := q.AddSceneMapping(ctx, m); err != nil {
				return err
			}
		}
		res.Episodes++
	}
	for _, label := range payload.Tags {
		tag, err := q.CreateTag(ctx, label)
		if err != nil {
			tags, _ := q.ListTags(ctx)
			for _, t := range tags {
				if strings.EqualFold(t.Label, label) {
					tag = t
				}
			}
		}
		if tag.ID != 0 {
			if err := q.AddItemTag(ctx, dbgen.AddItemTagParams{ItemKind: "series", ItemID: sr.ID, TagID: tag.ID}); err != nil {
				return fmt.Errorf("tag the series: %w", err)
			}
		}
	}
	if err := q.ConsumeCarriedItem(ctx, dbgen.ConsumeCarriedItemParams{Now: s.Clock.Now().UnixMilli(), TargetID: &sr.ID,
		Reason: fmt.Sprintf("brought in: %d episodes, %d files linked in place", len(eps), len(fileIDs)),
		Source: it.Source, Kind: it.Kind, SourceID: it.SourceID}); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	res.Series++
	return nil
}

// zoneFromSonarr guesses the series' zone from Sonarr's air times: the
// zone whose local time of an episode's UTC moment is its air time.
func (s *Service) zoneFromSonarr(eps []sEpisode, airTime string) string {
	if airTime == "" {
		return ""
	}
	h, m, ok := library.ParseAirTime(airTime)
	if !ok {
		return ""
	}
	for _, e := range eps {
		t, err := time.Parse(time.RFC3339, e.AirDateUtc)
		if err != nil {
			continue
		}
		for _, z := range []string{"Europe/London", "America/New_York", "America/Los_Angeles", "America/Chicago", "Europe/Berlin",
			"Asia/Tokyo", "Australia/Sydney", "Asia/Seoul", "America/Toronto", "Europe/Paris", "UTC"} {
			lt := t.In(library.LoadZone(z))
			if lt.Hour() == h && lt.Minute() == m && lt.Format("2006-01-02") == e.AirDate {
				return z
			}
		}
		return ""
	}
	return ""
}

func nonEmpty(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// QueueSeries queues bringing the carried Sonarr data in, when there is any.
func (s *Service) QueueSeries(ctx context.Context) {
	if s.PendingSeries(ctx) == 0 || s.Jobs == nil {
		return
	}
	if _, _, err := s.Jobs.Enqueue(ctx, JobSeries, nil, jobs.EnqueueOptions{Trigger: jobs.TriggerSystem}); err != nil && !errors.Is(err, sql.ErrNoRows) {
		s.Log.Warn("couldn't queue bringing series in from Sonarr", "err", err)
	}
}

// rootUnseen reports whether an item with files sits in a folder whose root
// StayArrwhile can't see right now (a share not mounted, a path not
// mapped). Brought in anyway, every file was "missing", so the whole TV or
// music library was wanted and downloaded again (field notes item 133,
// R9-2). Such an item stays carried and is tried again at the next start
// or import; a note says why.
func (s *Service) rootUnseen(local string, files int, notes *[]string, title string) bool {
	if files == 0 || local == "" {
		return false
	}
	root := path.Dir(strings.TrimRight(local, "/"))
	if _, err := s.fsys().Stat(root); err == nil {
		return false
	}
	*notes = append(*notes, fmt.Sprintf("%s waits: StayArrwhile can't see %s, where its files are. Mount it, or map the path, and it comes in.", title, root))
	if s.Log != nil {
		s.Log.Warn("carried item waits for its folder", "title", title, "root", root)
	}
	return true
}

// notBroughtIn records a carried series or artist that couldn't be brought
// in, and lets the rest go on: one failure stopped every later one, and the
// job failed the same way at every start-up (field notes item 133, R9-6).
// A folder another title already holds can never work, so that item is
// set aside with the reason; anything else stays carried, to be tried
// again at the next start.
func (s *Service) notBroughtIn(ctx context.Context, it dbgen.MigrateItem, err error, notes *[]string) error {
	if s.Log != nil {
		s.Log.Warn("carried item not brought in", "kind", it.Kind, "title", it.Title, "err", err)
	}
	if strings.Contains(err.Error(), "UNIQUE constraint failed") && strings.Contains(err.Error(), ".path") {
		*notes = append(*notes, it.Title+" wasn't brought in: another title in the library already has its folder.")
		return s.consume(ctx, it, nil, "another title in the library already has its folder")
	}
	*notes = append(*notes, it.Title+" wasn't brought in this time; it's tried again at the next start. The log has the details.")
	return nil
}
