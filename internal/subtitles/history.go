package subtitles

import (
	"context"
	"encoding/json"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
)

// history writes one "subtitle" row per episode (or the film).
func (s *Service) history(ctx context.Context, r FileRef, row dbgen.SubtitleFile, upgrade bool, old dbgen.SubtitleFile) {
	data, _ := json.Marshal(map[string]any{"lang": row.Lang, "forced": row.Forced == 1, "hi": row.Hi == 1, "provider": row.Provider,
		"score": row.Score, "hashMatch": row.HashMatch == 1, "sync": row.Sync, "offsetMs": row.OffsetMs, "problem": row.Problem,
		"path": row.Path, "upgrade": upgrade, "replacedScore": old.Score})
	now := s.now().UnixMilli()
	add := func(kind string, id, series int64) {
		_, _ = s.DB.Q.AddHistory(ctx, dbgen.AddHistoryParams{At: now, ItemKind: kind, ItemID: id, SeriesID: series, Event: "subtitle",
			SourceTitle: row.ReleaseName, DataJson: string(data)})
	}
	if r.Kind == "film" {
		add("film", r.FilmID, 0)
		return
	}
	eps, _ := s.DB.Q.ListEpisodesByFile(ctx, &r.MediaFileID)
	for _, e := range eps {
		add("episode", e.ID, r.SeriesID)
	}
}
