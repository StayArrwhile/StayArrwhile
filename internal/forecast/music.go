package forecast

import (
	"context"
	"fmt"
	"strconv"
	"time"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/decision"
	"github.com/stayarrwhile/stayarrwhile/internal/quality"
)

// albumItems fills the music lane (phase 8): monitored albums whose
// release day falls in the window.
func (s *Service) albumItems(ctx context.Context, from, to time.Time) ([]Item, error) {
	rows, err := s.DB.Q.ListAlbumsReleasing(ctx, dbgen.ListAlbumsReleasingParams{From: from.UnixMilli(), Until: to.UnixMilli()})
	if err != nil {
		return nil, fmt.Errorf("list albums releasing: %w", err)
	}
	now := s.Clock.Now()
	today := time.Date(now.In(s.zone()).Year(), now.In(s.zone()).Month(), now.In(s.zone()).Day(), 0, 0, 0, 0, s.zone())
	// Album downloads in one read rather than one query per album.
	active := map[int64]dbgen.Download{}
	if len(rows) > 0 {
		if dls, err := s.DB.Q.ListActiveDownloads(ctx); err == nil {
			for _, d := range dls {
				if d.ItemKind != "album" {
					continue
				}
				if cur, ok := active[d.ItemID]; !ok || d.GrabbedAt > cur.GrabbedAt {
					active[d.ItemID] = d
				}
			}
		}
	}
	var out []Item
	for _, r := range rows {
		al := r.Album
		if al.Monitored == 0 || r.ArtistMonitored == 0 {
			continue
		}
		it := Item{Kind: "album", ItemID: al.ID, Title: al.Title, Subtitle: r.ArtistName, At: al.ReleaseAt, AllDay: true, Time: "album",
			Href: "/music/" + strconv.FormatInt(al.ArtistID, 10) + "?album=" + strconv.FormatInt(al.ID, 10)}
		day := time.UnixMilli(al.ReleaseAt).In(s.zone())
		if day.Equal(today) {
			it.Time = "out today"
		}
		files, total := 0, 0
		if al.SelectedReleaseID != nil {
			tracks, _ := s.DB.Q.ListReleaseTracks(ctx, *al.SelectedReleaseID)
			total = len(tracks)
			for _, t := range tracks {
				if t.FileID != nil {
					files++
				}
			}
		}
		d, inQueue := active[al.ID]
		switch {
		case total > 0 && files == total:
			it.State, it.Tag = "ondisk", "● on disk"
		case inQueue && d.Status != "blocked":
			q, _ := quality.ByID(int(d.QualityID))
			it.State, it.Progress = "downloading", d.Progress
			it.Subtitle = r.ArtistName + " · " + decision.MusicFormatLabel(q, 0, 0)
			it.Tag = fmt.Sprintf("◐ %d%% · eta %s", int(d.Progress*100), clockETA(d.EtaS))
		case inQueue:
			it.State, it.Tag = "aired", "✕ import needs you"
		case al.ReleaseAt <= now.UnixMilli():
			it.State, it.Tag = "aired", "▲ out · wanted"
		case day.Sub(now) <= 24*time.Hour:
			it.State, it.Tag = "armed", "○ searched on release"
		default:
			it.State, it.Tag = "waiting", "○ followed"
		}
		out = append(out, it)
	}
	return out, nil
}
