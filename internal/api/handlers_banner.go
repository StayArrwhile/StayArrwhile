package api

import (
	"encoding/json"
	"net/http"
	"sort"
	"strconv"

	apigen "github.com/stayarrwhile/stayarrwhile/internal/api/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/auth"
	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/quality"
)

// bannerSlides is how many slides the banner shows at most.
const bannerSlides = 8

// GetBanner implements GET /banner (F1): the cinematic banner on Films and
// Series. It shows the latest imports with their backdrops, newest first,
// one slide per film or series, then fills up with the newest in the
// library. Kids accounts see none: the banner isn't filtered by
// certification.
func (s *Server) GetBanner(w http.ResponseWriter, r *http.Request, params apigen.GetBannerParams) {
	p, ok := s.requirePage(w, r, bannerPage(params.Kind))
	if !ok {
		return
	}
	out := []apigen.BannerSlide{}
	if p.Role == auth.RoleKids {
		writeJSON(w, http.StatusOK, out)
		return
	}
	ctx := r.Context()
	seen := map[int64]bool{}
	add := func(sl apigen.BannerSlide) {
		if len(out) < bannerSlides && !seen[sl.Id] && sl.BackdropPath != "" {
			seen[sl.Id] = true
			out = append(out, sl)
		}
	}
	qname := func(id int64) string {
		if q, ok := quality.ByID(int(id)); ok {
			return q.Name
		}
		return ""
	}
	switch params.Kind {
	case apigen.GetBannerParamsKindFilm:
		rows, _ := s.DB.Q.RecentImportHistory(ctx, dbgen.RecentImportHistoryParams{ItemKind: "film", Lim: 60})
		for _, h := range rows {
			if seen[h.ItemID] {
				continue
			}
			f, err := s.DB.Q.GetFilm(ctx, h.ItemID)
			if err != nil {
				continue
			}
			add(filmSlide(f, h.At, qname(h.QualityID), "imported"))
		}
		if len(out) < 3 {
			films, _ := s.DB.Q.ListRecentlyAddedFilms(ctx, 30)
			for _, f := range films {
				q := ""
				if f.FileID != nil {
					if mf, err := s.DB.Q.GetMediaFile(ctx, *f.FileID); err == nil {
						q = qname(mf.QualityID)
					}
				}
				add(filmSlide(f, f.AddedAt, q, "added"))
			}
		}
	case apigen.GetBannerParamsKindSeries:
		rows, _ := s.DB.Q.RecentImportHistory(ctx, dbgen.RecentImportHistoryParams{ItemKind: "episode", Lim: 120})
		for _, h := range rows {
			if seen[h.SeriesID] || h.SeriesID == 0 {
				continue
			}
			sr, err := s.DB.Q.GetSeries(ctx, h.SeriesID)
			if err != nil {
				continue
			}
			var data struct {
				Label string `json:"label"`
			}
			_ = json.Unmarshal([]byte(h.DataJson), &data)
			sub := data.Label
			if ep, err := s.DB.Q.GetEpisode(ctx, h.ItemID); err == nil && ep.Title != "" {
				if sub != "" {
					sub += " · "
				}
				sub += ep.Title
			}
			add(apigen.BannerSlide{Kind: apigen.BannerSlideKindSeries, Id: sr.ID, Title: sr.Title, Subtitle: sub, AddedAt: h.At,
				Quality: qname(h.QualityID), BackdropPath: sr.BackdropPath, PosterPath: sr.PosterPath,
				Href: "/series/" + strconv.FormatInt(sr.ID, 10), Reason: apigen.BannerSlideReasonImported, Playable: true})
		}
		if len(out) < 3 {
			all, _ := s.DB.Q.ListAllSeries(ctx)
			// Newest in the library first.
			sort.SliceStable(all, func(i, j int) bool { return all[i].AddedAt > all[j].AddedAt })
			for _, sr := range all {
				if len(out) >= bannerSlides {
					break
				}
				sub := ""
				if sr.Year > 0 {
					sub = strconv.FormatInt(sr.Year, 10)
				}
				add(apigen.BannerSlide{Kind: apigen.BannerSlideKindSeries, Id: sr.ID, Title: sr.Title, Subtitle: sub, AddedAt: sr.AddedAt,
					BackdropPath: sr.BackdropPath, PosterPath: sr.PosterPath, Href: "/series/" + strconv.FormatInt(sr.ID, 10),
					Reason: apigen.BannerSlideReasonAdded})
			}
		}
	}
	writeJSON(w, http.StatusOK, out)
}

func filmSlide(f dbgen.Film, at int64, q, reason string) apigen.BannerSlide {
	sub := ""
	if f.Year > 0 {
		sub = strconv.FormatInt(f.Year, 10)
	}
	return apigen.BannerSlide{Kind: apigen.BannerSlideKindFilm, Id: f.ID, Title: f.Title, Subtitle: sub, AddedAt: at, Quality: q,
		BackdropPath: f.BackdropPath, PosterPath: f.PosterPath, Href: "/films/" + strconv.FormatInt(f.ID, 10),
		Reason: apigen.BannerSlideReason(reason), Playable: f.FileID != nil}
}
