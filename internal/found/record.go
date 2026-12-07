package found

import (
	"context"
	"encoding/json"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
)

func (s *Service) history(ctx context.Context, kind string, id int64, title string, r dbgen.FoundOnDisk) {
	data, _ := json.Marshal(map[string]any{"what": "found", "from": r.Path, "to": title})
	h := dbgen.AddHistoryParams{At: s.Clock.Now().UnixMilli(), ItemKind: kind, ItemID: id, Event: "changed", SourceTitle: r.Name, QualityID: r.QualityID, DataJson: string(data)}
	switch kind {
	case "series":
		h.SeriesID = id
	case "artist":
		h.ArtistID = id
	}
	_, _ = s.DB.Q.AddHistory(ctx, h)
}

// keep tells Keep that a person added a film's or a series' files from
// Found on disk: they chose those files, so one that doesn't fit its
// profile is kept as it is, never offered for a replace. It goes by what
// was added (res.Kind: film or series), not by the found row's kind (a
// series' is "tv").
func (s *Service) keep(ctx context.Context, res AddResult) {
	if s.Keep != nil && (res.Kind == "film" || res.Kind == "series") {
		s.Keep(ctx, res.Kind, res.ID)
	}
}
