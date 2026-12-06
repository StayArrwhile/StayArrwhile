package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/acquire"
	apigen "github.com/stayarrwhile/stayarrwhile/internal/api/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/bulk"
	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/decision"
	"github.com/stayarrwhile/stayarrwhile/internal/jobs"
	"github.com/stayarrwhile/stayarrwhile/internal/library"
	"github.com/stayarrwhile/stayarrwhile/internal/naming"
	"github.com/stayarrwhile/stayarrwhile/internal/parser"
	"github.com/stayarrwhile/stayarrwhile/internal/quality"
	"github.com/stayarrwhile/stayarrwhile/internal/settings"
	"github.com/stayarrwhile/stayarrwhile/internal/users"
)

// seriesQueue returns active downloads by series, and the episode ids each
// active download covers.
func (s *Server) seriesQueue(ctx context.Context) (bySeries map[int64][]apigen.QueueItem, byEpisode map[int64]apigen.QueueItem) {
	bySeries, byEpisode = map[int64][]apigen.QueueItem{}, map[int64]apigen.QueueItem{}
	items, err := s.Downloads.Queue(ctx)
	if err != nil {
		return bySeries, byEpisode
	}
	for _, it := range items {
		if it.ItemKind != "series" {
			continue
		}
		q := toQueueItem(it, "")
		for _, id := range it.EpisodeIDs {
			byEpisode[id] = q
		}
		bySeries[it.ItemID] = append(bySeries[it.ItemID], q)
	}
	return bySeries, byEpisode
}

func seriesState(monitored bool, onDisk, missing, unaired, downloading int) apigen.SeriesRowState {
	switch {
	case downloading > 0:
		return "downloading"
	case !monitored:
		return "unmonitored"
	case missing > 0:
		return "wanted"
	case onDisk == 0 && unaired > 0:
		return "upcoming"
	}
	return "ondisk"
}

// ListSeries implements GET /series.
func (s *Server) ListSeries(w http.ResponseWriter, r *http.Request) {
	p, ok := s.requirePage(w, r, users.PageSeries)
	if !ok {
		return
	}
	ctx := r.Context()
	out, _, err := s.seriesList(ctx, s.viewFilter(ctx, p))
	if err != nil {
		s.fail(w, r, "read the series", err)
		return
	}
	if !p.IsAdmin() {
		householdSeriesList(&out)
	}
	out.NextSearchAt = s.nextMissingSearch(ctx)
	writeJSON(w, http.StatusOK, out)
}

// seriesList builds the Series grid's rows for a viewer (kids: only titles
// within their limit), with the series themselves by id. The grid and the
// rows view (v0.3.0) both read it.
func (s *Server) seriesList(ctx context.Context, vf users.Filter) (apigen.SeriesList, map[int64]dbgen.Series, error) {
	byID := map[int64]dbgen.Series{}
	all, err := s.DB.Q.ListAllSeries(ctx)
	if err != nil {
		return apigen.SeriesList{}, byID, err
	}
	stats, _ := s.DB.Q.SeriesStats(ctx, s.Clock.Now().UnixMilli())
	byStats := map[int64]dbgen.SeriesStatsRow{}
	for _, st := range stats {
		byStats[st.SeriesID] = st
	}
	sizes, _ := s.DB.Q.SeriesFileSizes(ctx)
	bySize := map[int64]int64{}
	for _, sz := range sizes {
		bySize[sz.SeriesID] = sz.Bytes
	}
	queue, _ := s.seriesQueue(ctx)
	misfits, _ := s.Profiles.SeriesMisfitCounts(ctx)
	out := apigen.SeriesList{Items: []apigen.SeriesRow{}, Counts: map[string]int{}}
	for _, sr := range all {
		if !vf.Unlimited() && !vf.Allows(sr.Certification) {
			continue
		}
		st := byStats[sr.ID]
		dl, prog := 0, 0.0
		for _, q := range queue[sr.ID] {
			if q.EpisodeIds != nil {
				dl += len(*q.EpisodeIds)
			}
			prog = max(prog, float64(q.Progress))
		}
		row := apigen.SeriesRow{
			Id: sr.ID, TmdbId: sr.TmdbID, Title: sr.Title, Year: sr.Year, PosterPath: sr.PosterPath,
			Status: apigen.SeriesRowStatus(library.SeriesStatus(sr.TmdbStatus)), SeriesType: apigen.SeriesType(sr.SeriesType),
			Network: sr.Network, Monitored: sr.Monitored != 0, ProfileId: sr.ProfileID, Episodes: int(st.Episodes),
			OnDisk: int(st.OnDisk), Missing: int(st.Missing), Unaired: int(st.Unaired), Seasons: int(st.Seasons),
			NextAir: st.NextAir, SizeOnDisk: bySize[sr.ID], Downloading: dl, Progress: float32(prog),
			LastSearchAt:   sr.LastSearchAt, // field-notes item 17
			MisfitEpisodes: misfits[sr.ID],
		}
		row.State = seriesState(row.Monitored, row.OnDisk, row.Missing, row.Unaired, len(queue[sr.ID]))
		out.Counts[string(row.State)]++
		if row.MisfitEpisodes > 0 {
			out.Misfits++
		}
		out.Items = append(out.Items, row)
		byID[sr.ID] = sr
	}
	out.Counts["all"] = len(out.Items)
	return out, byID, nil
}

// LookupSeries implements GET /series/lookup.
func (s *Server) LookupSeries(w http.ResponseWriter, r *http.Request, params apigen.LookupSeriesParams) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	res, err := s.Series.Lookup(r.Context(), params.Term)
	if err != nil {
		s.fail(w, r, "look the series up", err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// AddSeries implements POST /series.
func (s *Server) AddSeries(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	var in apigen.AddSeriesInput
	if !decode(w, r, &in) {
		return
	}
	add := library.AddSeries{TMDbID: in.TmdbId, Monitored: in.Monitored, SeasonFolder: in.SeasonFolder}
	if in.ProfileId != nil {
		add.ProfileID = *in.ProfileId
	}
	if in.RootFolderId != nil {
		add.RootFolderID = *in.RootFolderId
	}
	if in.Monitor != nil {
		add.Monitor = string(*in.Monitor)
	}
	if in.MonitorNew != nil {
		add.MonitorNew = string(*in.MonitorNew)
	}
	if in.SeriesType != nil {
		add.SeriesType = string(*in.SeriesType)
	}
	if in.AirTime != nil {
		add.AirTime = *in.AirTime
	}
	if in.Timezone != nil {
		add.Timezone = *in.Timezone
	}
	if in.SeasonPack != nil {
		add.SeasonPack = string(*in.SeasonPack)
	}
	if in.IncludeSpecials != nil {
		add.IncludeSpecials = *in.IncludeSpecials
	}
	if in.Tags != nil {
		add.Tags = *in.Tags
	}
	sr, err := s.Series.Add(r.Context(), add)
	if err != nil {
		s.fail(w, r, "add the series", err)
		return
	}
	if in.Search && in.Monitored {
		if _, _, err := s.Jobs.Enqueue(r.Context(), "series_search", map[string]any{"seriesId": sr.ID},
			jobs.EnqueueOptions{Trigger: jobs.TriggerManual, Priority: 10}); err != nil {
			s.log.Warn("couldn't queue the first search", "series_id", sr.ID, "err", err)
		}
	}
	d, err := s.seriesDetail(r.Context(), sr)
	if err != nil {
		s.fail(w, r, "read the series", err)
		return
	}
	writeJSON(w, http.StatusCreated, d)
}

func (s *Server) seriesDetail(ctx context.Context, sr dbgen.Series) (apigen.SeriesDetail, error) {
	d := apigen.SeriesDetail{
		Id: sr.ID, TmdbId: sr.TmdbID, TvdbId: sr.TvdbID, ImdbId: sr.ImdbID, Title: sr.Title, OriginalTitle: sr.OriginalTitle,
		Year: sr.Year, Overview: sr.Overview, Status: apigen.SeriesDetailStatus(library.SeriesStatus(sr.TmdbStatus)),
		TmdbStatus: sr.TmdbStatus, Network: sr.Network, Certification: sr.Certification, Genres: []string{},
		AltTitles: library.AltTitleNames(sr), OriginalLanguage: sr.OriginalLanguage, PosterPath: sr.PosterPath,
		BackdropPath: sr.BackdropPath, Rating: float32(sr.Rating), Runtime: sr.Runtime, SeriesType: apigen.SeriesType(sr.SeriesType),
		Monitored: sr.Monitored != 0, MonitorNew: apigen.SeriesDetailMonitorNew(sr.MonitorNew), ProfileId: sr.ProfileID,
		RootFolderId: sr.RootFolderID, Path: sr.Path, SeasonFolder: sr.SeasonFolder != 0, AirTime: sr.AirTime,
		Timezone: sr.Timezone, SeasonPack: apigen.SeasonPack(sr.SeasonPack), EpisodesThenPack: sr.EpisodesThenPack,
		IncludeSpecials: sr.IncludeSpecials != 0, Tags: []int64{}, AddedAt: sr.AddedAt, LastSearchAt: sr.LastSearchAt,
		Seasons: []apigen.SeasonSummary{}, Queue: []apigen.QueueItem{},
	}
	_ = json.Unmarshal([]byte(sr.GenresJson), &d.Genres)
	if fits, err := s.Profiles.SeriesFits(ctx, sr.ID); err == nil {
		d.MisfitEpisodes = len(fits)
	}
	if tags, err := s.Series.Tags(ctx, sr.ID); err == nil && tags != nil {
		d.Tags = tags
	}
	prof, err := s.Profiles.Get(ctx, sr.ProfileID)
	if err == nil {
		d.ProfileName = prof.Name
		c := prof.CutoffName()
		d.ProfileCutoff = &c
	}
	if o, ok := s.Profiles.GetOverride(ctx, "series", sr.ID); ok {
		d.Override = &o.Reason
	}
	if _, quals, err := s.titleForFallback(ctx, "series", sr.ID); err == nil {
		if fb, err := s.titleFallback(ctx, "series", sr.ID, sr.ProfileID, quals); err == nil {
			d.Fallback = &fb
		}
	}
	eps, err := s.DB.Q.ListEpisodes(ctx, sr.ID)
	if err != nil {
		return d, err
	}
	queue, byEp := s.seriesQueue(ctx)
	d.Queue = append(d.Queue, queue[sr.ID]...)
	files := map[int64]dbgen.MediaFile{}
	if rows, err := s.DB.Q.ListSeriesFiles(ctx, sr.ID); err == nil {
		for _, f := range rows {
			files[f.ID] = f
			d.SizeOnDisk += f.Size
		}
		d.Files = len(rows)
	}
	seasons, _ := s.DB.Q.ListSeasons(ctx, sr.ID)
	sum := map[int64]*apigen.SeasonSummary{}
	for _, se := range seasons {
		sum[se.Number] = &apigen.SeasonSummary{Number: se.Number, Monitored: se.Monitored != 0, CutoffMet: true}
	}
	now := s.Clock.Now().UnixMilli()
	seenFile := map[int64]bool{}
	for _, e := range eps {
		ss, ok := sum[e.SeasonNumber]
		if !ok {
			ss = &apigen.SeasonSummary{Number: e.SeasonNumber, CutoffMet: true}
			sum[e.SeasonNumber] = ss
		}
		ss.Episodes++
		if e.Finale == "season" || e.Finale == "series" {
			f := e.AirDate
			ss.Finale = &f
		}
		aired := e.AirDateUtc > 0 && e.AirDateUtc <= now
		switch {
		case e.FileID != nil:
			ss.OnDisk++
			if mf, ok := files[*e.FileID]; ok {
				if !seenFile[mf.ID] {
					seenFile[mf.ID] = true
					ss.SizeOnDisk += mf.Size
				}
				if err == nil && !decision.CutoffMet(prof, &decision.ExistingFile{QualityID: int(mf.QualityID), CFScore: int(mf.CfScore)}) {
					ss.CutoffMet = false
				}
			}
		case !aired:
			ss.Unaired++
		case e.Monitored != 0:
			ss.Missing++
		}
		if e.SeasonNumber > 0 {
			d.Episodes++
			switch {
			case e.FileID != nil:
				d.OnDisk++
			case !aired:
				d.Unaired++
			case e.Monitored != 0:
				d.Missing++
			}
		}
		if d.Next == nil && e.AirDateUtc > now && e.SeasonNumber > 0 {
			ep := s.episodeOut(sr, e, files, byEp, prof)
			d.Next = &ep
		}
	}
	// The next episode is the soonest, not the first in season order.
	for _, e := range eps {
		if e.AirDateUtc > now && e.SeasonNumber > 0 && d.Next != nil && e.AirDateUtc < d.Next.AirDateUtc {
			ep := s.episodeOut(sr, e, files, byEp, prof)
			d.Next = &ep
		}
	}
	keys := make([]int64, 0, len(sum))
	for k := range sum {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i] < keys[j] })
	for _, k := range keys {
		ss := sum[k]
		if ss.OnDisk == 0 {
			ss.CutoffMet = false
		}
		d.Seasons = append(d.Seasons, *ss)
	}
	if s.Bulk != nil {
		if to := s.Bulk.MovingTo(bulk.Series, sr.ID); to != "" {
			d.MovingTo = &to
		}
	}
	return d, nil
}

func (s *Server) episodeOut(sr dbgen.Series, e dbgen.Episode, files map[int64]dbgen.MediaFile, byEp map[int64]apigen.QueueItem, prof decision.Profile) apigen.Episode {
	now := s.Clock.Now()
	out := apigen.Episode{
		Id: e.ID, SeriesId: e.SeriesID, SeasonNumber: e.SeasonNumber, EpisodeNumber: e.EpisodeNumber, AbsoluteNumber: e.AbsoluteNumber,
		Title: e.Title, Overview: e.Overview, AirDate: e.AirDate, AirDateUtc: e.AirDateUtc, Runtime: e.Runtime, Finale: e.Finale,
		Monitored: e.Monitored != 0, Label: decision.EpisodeLabel(int(e.SeasonNumber), nil, []int{int(e.EpisodeNumber)}, false),
	}
	if e.StillPath != "" {
		// Item 103: TMDB's still (stored since v0.3.2, never sent until v0.4.1).
		still := e.StillPath
		out.StillPath = &still
	}
	if e.FileID != nil {
		if mf, ok := files[*e.FileID]; ok {
			q, _ := quality.ByID(int(mf.QualityID))
			out.File = &apigen.EpisodeFile{Id: mf.ID, Path: mf.Path, Size: mf.Size, Quality: q.Name, Score: mf.CfScore,
				CutoffMet: decision.CutoffMet(prof, &decision.ExistingFile{QualityID: int(mf.QualityID), CFScore: int(mf.CfScore)})}
		}
	}
	if q, ok := byEp[e.ID]; ok {
		out.Download = &q
	}
	aired := e.AirDateUtc > 0 && e.AirDateUtc <= now.UnixMilli()
	switch {
	case out.File != nil:
		out.State = "ondisk"
	case out.Download != nil:
		out.State = "downloading"
	case e.Monitored == 0 || sr.Monitored == 0:
		out.State = "unmonitored"
	case aired:
		out.State = "wanted"
	case e.AirDateUtc > 0 && time.UnixMilli(e.AirDateUtc).Sub(now) <= 24*time.Hour:
		out.State = "armed"
	default:
		out.State = "unaired"
	}
	return out
}

// GetSeries implements GET /series/{id}.
func (s *Server) GetSeries(w http.ResponseWriter, r *http.Request, id int64) {
	p, ok := s.requirePage(w, r, users.PageSeries)
	if !ok {
		return
	}
	sr, err := s.Series.Get(r.Context(), id)
	if err == nil {
		if vf := s.viewFilter(r.Context(), p); !vf.Unlimited() && !vf.Allows(sr.Certification) {
			err = library.ErrNotFound
		}
	}
	if err != nil {
		s.fail(w, r, "read the series", err)
		return
	}
	d, err := s.seriesDetail(r.Context(), sr)
	if err != nil {
		s.fail(w, r, "read the series", err)
		return
	}
	if !p.IsAdmin() {
		householdSeries(&d)
	}
	writeJSON(w, http.StatusOK, d)
}

// UpdateSeries implements PUT /series/{id}.
func (s *Server) UpdateSeries(w http.ResponseWriter, r *http.Request, id int64) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	var in apigen.UpdateSeriesInput
	if !decode(w, r, &in) {
		return
	}
	up := library.UpdateSeries{
		Monitored: in.Monitored, MonitorNew: string(in.MonitorNew), ProfileID: in.ProfileId, SeriesType: string(in.SeriesType),
		SeasonFolder: in.SeasonFolder, AirTime: in.AirTime, Timezone: in.Timezone, SeasonPack: string(in.SeasonPack),
		IncludeSpecials: in.IncludeSpecials,
	}
	if in.RootFolderId != nil {
		up.RootFolderID = *in.RootFolderId
	}
	if in.Tags != nil {
		up.Tags = *in.Tags
	}
	sr, err := s.Series.Update(r.Context(), id, up)
	if err != nil {
		s.fail(w, r, "save the series", err)
		return
	}
	d, err := s.seriesDetail(r.Context(), sr)
	if err != nil {
		s.fail(w, r, "read the series", err)
		return
	}
	writeJSON(w, http.StatusOK, d)
}

// DeleteSeries implements DELETE /series/{id}.
func (s *Server) DeleteSeries(w http.ResponseWriter, r *http.Request, id int64, params apigen.DeleteSeriesParams) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	ctx := r.Context()
	// Item 156 M-3: in the series' turn; a 409 while it is being moved.
	unlock, err := s.Series.Removing(ctx, id)
	if err != nil {
		s.fail(w, r, "remove the series", err)
		return
	}
	defer unlock()
	// Read in the turn (item 181c): its folder, as a move that ended while
	// the turn was awaited left it.
	sr, err := s.Series.Get(ctx, id)
	if err != nil {
		s.fail(w, r, "read the series", err)
		return
	}
	if params.DeleteFiles != nil && *params.DeleteFiles {
		files, _ := s.DB.Q.ListSeriesFiles(ctx, id)
		for _, f := range files {
			if _, err := s.Importer.Recycle(ctx, filepath.FromSlash(sr.Path), filepath.FromSlash(f.Path)); err != nil && !errors.Is(err, os.ErrNotExist) {
				problem(w, http.StatusConflict, "Couldn't move a file to the recycle bin", err.Error(),
					"Check the recycle bin under Settings · Media management, then try again.")
				return
			}
		}
	}
	if _, err := s.Series.Delete(ctx, id); err != nil {
		s.fail(w, r, "remove the series", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ListEpisodes implements GET /series/{id}/episodes.
func (s *Server) ListEpisodes(w http.ResponseWriter, r *http.Request, id int64) {
	p, ok := s.requirePage(w, r, users.PageSeries)
	if !ok {
		return
	}
	ctx := r.Context()
	sr, err := s.Series.Get(ctx, id)
	if err == nil {
		if vf := s.viewFilter(ctx, p); !vf.Unlimited() && !vf.Allows(sr.Certification) {
			err = library.ErrNotFound
		}
	}
	if err != nil {
		s.fail(w, r, "read the series", err)
		return
	}
	eps, err := s.DB.Q.ListEpisodes(ctx, id)
	if err != nil {
		s.fail(w, r, "read episodes", err)
		return
	}
	files := map[int64]dbgen.MediaFile{}
	if rows, err := s.DB.Q.ListSeriesFiles(ctx, id); err == nil {
		for _, f := range rows {
			files[f.ID] = f
		}
	}
	prof, _ := s.Profiles.Get(ctx, sr.ProfileID)
	_, byEp := s.seriesQueue(ctx)
	out := make([]apigen.Episode, 0, len(eps))
	for _, e := range eps {
		out = append(out, s.episodeOut(sr, e, files, byEp, prof))
	}
	// "Your copy" of every episode file (v0.3.2), read once for the series.
	s.episodeCopies(ctx, sr.ID, out, files)
	if p.IsAdmin() {
		s.episodeFits(ctx, sr.ID, out)
	}
	if !p.IsAdmin() {
		householdEpisodes(out)
	}
	writeJSON(w, http.StatusOK, out)
}

// MonitorSeries implements POST /series/{id}/monitor.
func (s *Server) MonitorSeries(w http.ResponseWriter, r *http.Request, id int64) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	var in apigen.MonitorSeriesJSONBody
	if !decode(w, r, &in) {
		return
	}
	if err := s.Series.ApplyMonitor(r.Context(), id, string(in.Monitor)); err != nil {
		s.fail(w, r, "apply the monitoring option", err)
		return
	}
	s.GetSeries(w, r, id)
}

// SetSeasonMonitored implements PUT /series/{id}/seasons/{season}.
func (s *Server) SetSeasonMonitored(w http.ResponseWriter, r *http.Request, id int64, season int64) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	var in apigen.SetSeasonMonitoredJSONBody
	if !decode(w, r, &in) {
		return
	}
	if err := s.Series.SetSeasonMonitored(r.Context(), id, season, in.Monitored); err != nil {
		s.fail(w, r, "save the season", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// UpdateEpisode implements PUT /episodes/{id}.
func (s *Server) UpdateEpisode(w http.ResponseWriter, r *http.Request, id int64) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	var in apigen.UpdateEpisodeJSONBody
	if !decode(w, r, &in) {
		return
	}
	e, err := s.Series.SetEpisodeMonitored(r.Context(), id, in.Monitored)
	if err != nil {
		s.fail(w, r, "save the episode", err)
		return
	}
	sr, err := s.Series.Get(r.Context(), e.SeriesID)
	if err != nil {
		s.fail(w, r, "read the series", err)
		return
	}
	prof, _ := s.Profiles.Get(r.Context(), sr.ProfileID)
	files := map[int64]dbgen.MediaFile{}
	if e.FileID != nil {
		if mf, err := s.DB.Q.GetMediaFile(r.Context(), *e.FileID); err == nil {
			files[mf.ID] = mf
		}
	}
	_, byEp := s.seriesQueue(r.Context())
	out := s.episodeOut(sr, e, files, byEp, prof)
	if out.File != nil {
		if mf, ok := files[out.File.Id]; ok {
			out.Copy = s.fileCopy(r.Context(), mf, out.File.CutoffMet) // "your copy" (v0.3.2)
		}
		out.File.Fit = s.fileFit(r.Context(), out.File.Id)
	}
	writeJSON(w, http.StatusOK, out)
}

// SearchSeries implements POST /series/{id}/search.
func (s *Server) SearchSeries(w http.ResponseWriter, r *http.Request, id int64) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	var in apigen.SearchSeriesJSONBody
	if r.ContentLength != 0 && !decode(w, r, &in) {
		return
	}
	if _, err := s.Series.Get(r.Context(), id); err != nil {
		s.fail(w, r, "read the series", err)
		return
	}
	kind, args := "series_search", map[string]any{"seriesId": id}
	switch {
	case in.EpisodeIds != nil && len(*in.EpisodeIds) > 0:
		kind, args["episodeIds"] = "episode_search", *in.EpisodeIds
	case in.Season != nil:
		kind, args["season"] = "season_search", *in.Season
	}
	v, _, err := s.Jobs.Enqueue(r.Context(), kind, args, jobs.EnqueueOptions{Trigger: jobs.TriggerManual, Priority: 10})
	if err != nil {
		s.fail(w, r, "queue the search", err)
		return
	}
	writeJSON(w, http.StatusAccepted, toAPIJob(v))
}

// RefreshSeries implements POST /series/{id}/refresh.
func (s *Server) RefreshSeries(w http.ResponseWriter, r *http.Request, id int64) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	if _, err := s.Series.Get(r.Context(), id); err != nil {
		s.fail(w, r, "read the series", err)
		return
	}
	v, _, err := s.Jobs.Enqueue(r.Context(), "refresh_series", map[string]any{"seriesId": id}, jobs.EnqueueOptions{Trigger: jobs.TriggerManual, Priority: 10})
	if err != nil {
		s.fail(w, r, "queue the refresh", err)
		return
	}
	writeJSON(w, http.StatusAccepted, toAPIJob(v))
}

// SearchSeriesReleases implements GET /series/{id}/releases (manual search).
func (s *Server) SearchSeriesReleases(w http.ResponseWriter, r *http.Request, id int64, params apigen.SearchSeriesReleasesParams) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	season, ep := 0, int64(0)
	if params.Season != nil {
		season = *params.Season
	}
	if params.EpisodeId != nil {
		ep = *params.EpisodeId
	}
	if season == 0 && ep == 0 {
		problem(w, http.StatusUnprocessableEntity, "Pick an episode or a season", "A manual search needs an episode or a season to look for.",
			"Choose one from the episode table.")
		return
	}
	replace, lower := params.Replace != nil && *params.Replace, params.Lower != nil && *params.Lower
	var res acquire.SeriesManualResult
	var info acquire.ReplaceInfo
	var err error
	if replace {
		res, info, err = s.Acquire.ManualSeriesReplace(r.Context(), id, season, ep, acquire.ReplaceOptions{Lower: lower})
	} else {
		res, err = s.Acquire.ManualSeries(r.Context(), id, season, ep)
	}
	if err != nil {
		if !replace || !replaceProblem(w, err) {
			s.fail(w, r, "search for releases", err)
		}
		return
	}
	out := make([]decision.Decision, len(res.Decisions))
	copy(out, res.Decisions)
	for i := range out {
		out[i].Candidate.DownloadURL = ""
	}
	res.Decisions = out
	if replace {
		writeJSON(w, http.StatusOK, struct {
			acquire.SeriesManualResult
			Replace apigen.ReplaceInfo `json:"replace"`
		}{res, s.replaceInfo(r.Context(), info)})
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// GrabSeriesRelease implements POST /series/{id}/releases/grab.
func (s *Server) GrabSeriesRelease(w http.ResponseWriter, r *http.Request, id int64) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	var in apigen.GrabInput
	if !decode(w, r, &in) {
		return
	}
	idx := 0
	if in.IndexerId != nil {
		idx = *in.IndexerId
	}
	grab := s.Acquire.GrabSeriesManual
	if in.Replace != nil && *in.Replace {
		grab = s.Acquire.GrabSeriesReplace // copies from the replace search, over files that don't fit
	}
	dl, err := grab(r.Context(), id, in.Guid, idx)
	if err != nil {
		if !replaceProblem(w, err) {
			s.grabFailed(w, r, err)
		}
		return
	}
	writeJSON(w, http.StatusCreated, s.queueItem(r.Context(), dl))
}

// GetSeriesHistory implements GET /series/{id}/history.
func (s *Server) GetSeriesHistory(w http.ResponseWriter, r *http.Request, id int64) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	rows, err := s.DB.Q.ListSeriesHistory(r.Context(), dbgen.ListSeriesHistoryParams{SeriesID: id, Lim: 200})
	if err != nil {
		s.fail(w, r, "read history", err)
		return
	}
	writeJSON(w, http.StatusOK, s.withOrigin(r.Context(), s.historyItems(r.Context(), rows), "series", id))
}

// episodeTitle names an episode for history and queue rows.
func (s *Server) episodeTitle(ctx context.Context, id int64) string {
	e, err := s.DB.Q.GetEpisode(ctx, id)
	if err != nil {
		return ""
	}
	sr, err := s.DB.Q.GetSeries(ctx, e.SeriesID)
	if err != nil {
		return ""
	}
	return fmt.Sprintf("%s %s", sr.Title, decision.EpisodeLabel(int(e.SeasonNumber), nil, []int{int(e.EpisodeNumber)}, false))
}

// SeriesPreviews renders the naming previews: standard, daily, anime and a
// multi-episode file, from the fixture episodes.
func SeriesPreviews(m settings.MediaManagement) (std, daily, anime, multi string) {
	o := naming.PathOptions{Colon: m.ColonReplacement, Dots: m.EpisodeDots}
	folder := func(e naming.Episode, pattern string) string {
		f := naming.SeriesFolder(pattern, naming.EpisodeValues(e), o)
		return f + "/" + naming.EpisodePath(pattern, e, m.MultiEpisodeStyle, true, o) + ".mkv"
	}
	std = folder(naming.SampleEpisode, m.SeriesPattern)
	daily = folder(naming.SampleDaily, m.DailyPattern)
	anime = folder(naming.SampleAnime, m.AnimePattern)
	multi = folder(naming.SampleMulti, m.SeriesPattern)
	return std, daily, anime, multi
}

// librarySeries finds library series by title for ⌘K.
func (s *Server) librarySeries(ctx context.Context, q string, n int) []apigen.SeriesRow {
	rows, err := s.DB.Q.SearchSeriesByTitle(ctx, dbgen.SearchSeriesByTitleParams{Q: strPtr(parser.CleanTitle(q)), Lim: int64(n)})
	out := []apigen.SeriesRow{}
	if err != nil {
		return out
	}
	stats, _ := s.DB.Q.SeriesStats(ctx, s.Clock.Now().UnixMilli())
	byStats := map[int64]dbgen.SeriesStatsRow{}
	for _, st := range stats {
		byStats[st.SeriesID] = st
	}
	for _, sr := range rows {
		st := byStats[sr.ID]
		row := apigen.SeriesRow{
			Id: sr.ID, TmdbId: sr.TmdbID, Title: sr.Title, Year: sr.Year, PosterPath: sr.PosterPath,
			Status: apigen.SeriesRowStatus(library.SeriesStatus(sr.TmdbStatus)), SeriesType: apigen.SeriesType(sr.SeriesType),
			Network: sr.Network, Monitored: sr.Monitored != 0, ProfileId: sr.ProfileID, Episodes: int(st.Episodes),
			OnDisk: int(st.OnDisk), Missing: int(st.Missing), Unaired: int(st.Unaired), Seasons: int(st.Seasons), NextAir: st.NextAir,
		}
		row.State = seriesState(row.Monitored, row.OnDisk, row.Missing, row.Unaired, 0)
		out = append(out, row)
	}
	return out
}
