package autopilot

import (
	"context"
	"strings"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/importer"
)

// searchAgain answers an import held because its audio is in none of the
// languages its profile wants (item 174): the release named no language,
// or the wrong one, and was taken on a guess that its file's own audio
// proved wrong. In Automatic it does what "Block and search again" does:
// the download is removed with its data, the release blocklisted, and the
// title searched again. In Ask me and Off the card waits in Needs you with
// that button.
func (s *Service) searchAgain(ctx context.Context, d dbgen.Download, b *importer.Blocked) {
	why, _, _ := strings.Cut(b.Detail, ". ")
	e := Entry{Area: AreaImports, ItemKind: d.ItemKind, ItemID: d.ItemID, DownloadID: idp(d.ID), Title: s.titleOf(ctx, d),
		Action: ActRescued, Reason: "Removed with its data, blocklisted and searched again: " + strings.TrimSuffix(why, ".") + ".", Detail: d.Title}
	if s.Downloads == nil {
		return
	}
	if err := s.Downloads.Remove(ctx, d.ID, true, true, true); err != nil {
		e.Outcome, e.Detail = Failed, d.Title+" · "+err.Error()
	}
	s.note(ctx, e)
}
