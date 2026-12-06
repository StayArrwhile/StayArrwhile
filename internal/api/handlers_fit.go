package api

import (
	"context"

	apigen "github.com/stayarrwhile/stayarrwhile/internal/api/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/library"
)

// fileFit is why a film's or an episode's file doesn't fit its title's
// profile, for the pages; nil when it fits (or can't be read).
func (s *Server) fileFit(ctx context.Context, fileID int64) *apigen.FileFit {
	f, err := s.Profiles.FileFit(ctx, fileID)
	if err != nil {
		s.log.Warn("read whether a file fits its profile", "file_id", fileID, "err", err)
		return nil
	}
	if f == nil {
		return nil
	}
	out := toFileFit(*f)
	return &out
}

// episodeFits says, on each episode's file, why it doesn't fit the series'
// profile (read once for the series).
func (s *Server) episodeFits(ctx context.Context, seriesID int64, eps []apigen.Episode) {
	fits, err := s.Profiles.SeriesFits(ctx, seriesID)
	if err != nil {
		s.log.Warn("read whether a series' files fit its profile", "series_id", seriesID, "err", err)
		return
	}
	for i := range eps {
		if f, ok := fits[eps[i].Id]; ok && eps[i].File != nil {
			ff := toFileFit(f)
			eps[i].File.Fit = &ff
		}
	}
}

func toFileFit(f library.FileFit) apigen.FileFit {
	out := apigen.FileFit{Reasons: make([]apigen.Misfit, 0, len(f.Reasons)), CheckedAt: f.CheckedAt, Kept: f.Kept,
		SearchedAt: f.SearchedAt, SearchNote: f.SearchNote}
	for _, m := range f.Reasons {
		out.Reasons = append(out.Reasons, apigen.Misfit{Code: apigen.MisfitCode(m.Code), Text: m.Text})
	}
	return out
}
