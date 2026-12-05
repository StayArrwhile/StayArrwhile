package api

import (
	"context"
	"database/sql"
	"errors"
	"net/http"

	apigen "github.com/stayarrwhile/stayarrwhile/internal/api/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/decision"
)

// Lower the bar (v0.4.3, F16): a title's use of its profile's fallback, on
// the title page, and the owner's switch.

// titleFallback says how a title uses its profile's fallback. fileQualities
// are the qualities of its files (a series: its episodes'; an album: its
// tracks'), for "upgrading".
func (s *Server) titleFallback(ctx context.Context, kind string, id, profileID int64, fileQualities []int64) (apigen.TitleFallback, error) {
	pr, err := s.Profiles.Get(ctx, profileID)
	if err != nil {
		return apigen.TitleFallback{}, err
	}
	f, err := s.Profiles.TitleFallback(ctx, kind, id)
	if err != nil {
		return apigen.TitleFallback{}, err
	}
	if !pr.UpgradeAllowed {
		// No fallback in a profile that doesn't upgrade: what it took would
		// be kept for good (item 157 D-6). The engine ignores a title's "on",
		// so the title page says it isn't lowered and offers nothing.
		return apigen.TitleFallback{State: "", AfterDays: pr.Fallback.AfterDays}, nil
	}
	out := apigen.TitleFallback{State: apigen.TitleFallbackState(f.State), Lower: decision.FallbackWords(pr), AfterDays: pr.Fallback.AfterDays}
	if f.By != "" {
		by, since := apigen.TitleFallbackBy(f.By), f.Since
		out.By, out.Since = &by, &since
	}
	for _, q := range fileQualities {
		if _, allowed := pr.Rank(int(q)); !allowed && pr.Fallback.Allows(int(q)) {
			out.Upgrading = true
		}
	}
	return out, nil
}

// titleForFallback finds a title's profile and its files' qualities.
func (s *Server) titleForFallback(ctx context.Context, kind string, id int64) (profileID int64, qualities []int64, err error) {
	switch kind {
	case "film":
		f, err := s.DB.Q.GetFilm(ctx, id)
		if err != nil {
			return 0, nil, err
		}
		if f.FileID != nil {
			if mf, err := s.DB.Q.GetMediaFile(ctx, *f.FileID); err == nil {
				qualities = append(qualities, mf.QualityID)
			}
		}
		return f.ProfileID, qualities, nil
	case "series":
		sr, err := s.DB.Q.GetSeries(ctx, id)
		if err != nil {
			return 0, nil, err
		}
		files, err := s.DB.Q.ListSeriesFiles(ctx, id)
		if err != nil {
			return 0, nil, err
		}
		for _, mf := range files {
			qualities = append(qualities, mf.QualityID)
		}
		return sr.ProfileID, qualities, nil
	case "album":
		al, err := s.DB.Q.GetAlbum(ctx, id)
		if err != nil {
			return 0, nil, err
		}
		ar, err := s.DB.Q.GetArtist(ctx, al.ArtistID)
		if err != nil {
			return 0, nil, err
		}
		files, err := s.DB.Q.ListTrackFilesForAlbum(ctx, id)
		if err != nil {
			return 0, nil, err
		}
		for _, mf := range files {
			qualities = append(qualities, mf.QualityID)
		}
		return ar.ProfileID, qualities, nil
	}
	return 0, nil, sql.ErrNoRows
}

// GetTitleFallback implements GET /fallback/{kind}/{id}.
func (s *Server) GetTitleFallback(w http.ResponseWriter, r *http.Request, kind apigen.GetTitleFallbackParamsKind, id int64) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	s.writeTitleFallback(w, r, string(kind), id)
}

func (s *Server) writeTitleFallback(w http.ResponseWriter, r *http.Request, kind string, id int64) {
	pid, qs, err := s.titleForFallback(r.Context(), kind, id)
	if errors.Is(err, sql.ErrNoRows) {
		problem(w, http.StatusNotFound, "Not in the library", "There's no such title in the library.", "Refresh the page; it may have been removed.")
		return
	}
	if err != nil {
		s.fail(w, r, "read the title", err)
		return
	}
	out, err := s.titleFallback(r.Context(), kind, id, pid, qs)
	if err != nil {
		s.fail(w, r, "read the title's fallback", err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// SetTitleFallback implements PUT /fallback/{kind}/{id}: the owner lowers
// the bar for a title now (and it searches), or keeps it to the profile's
// own qualities, whatever the autopilot's mode.
func (s *Server) SetTitleFallback(w http.ResponseWriter, r *http.Request, kind apigen.SetTitleFallbackParamsKind, id int64) {
	if !s.autopilotReady(w, r) {
		return
	}
	var in apigen.TitleFallbackInput
	if !decode(w, r, &in) {
		return
	}
	pid, _, err := s.titleForFallback(r.Context(), string(kind), id)
	if errors.Is(err, sql.ErrNoRows) {
		problem(w, http.StatusNotFound, "Not in the library", "There's no such title in the library.", "Refresh the page; it may have been removed.")
		return
	}
	if err != nil {
		s.fail(w, r, "read the title", err)
		return
	}
	if in.On {
		pr, err := s.Profiles.Get(r.Context(), pid)
		if err != nil {
			s.fail(w, r, "read the title's profile", err)
			return
		}
		if !pr.UpgradeAllowed {
			problem(w, http.StatusUnprocessableEntity, "Upgrades are off",
				"Profile "+pr.Name+" doesn't upgrade, so a lower quality taken now would be kept for good.",
				"Turn upgrades on for the profile in Settings · Profiles, or pick another profile for this title.")
			return
		}
		if decision.FallbackWords(pr) == "" {
			problem(w, http.StatusUnprocessableEntity, "Nothing lower to take",
				"Profile "+pr.Name+" has no fallback: it already takes its lowest qualities, at its own seeders.",
				"Give the profile a fallback in Settings · Profiles, or pick another profile for this title.")
			return
		}
	}
	if err := s.Autopilot.SetTitleFallback(r.Context(), string(kind), id, in.On); err != nil {
		s.fail(w, r, "set the title's fallback", err)
		return
	}
	s.writeTitleFallback(w, r, string(kind), id)
}
