package api

import (
	"context"

	"github.com/stayarrwhile/stayarrwhile/internal/downloads"
)

// NeedsYouTotal is how many things wait for the owner now: the number
// Home's Needs you, the status chip and the tray show (the weekly digest
// says it too, item 102).
func (s *Server) NeedsYouTotal(ctx context.Context) int {
	if s.Films == nil {
		return 0
	}
	var queue []downloads.QueueItem
	if s.Downloads != nil {
		queue, _ = s.Downloads.Queue(ctx)
	}
	pending := 0
	if s.Requests != nil {
		if c, err := s.Requests.CountAll(ctx); err == nil {
			pending = c.Pending
		}
	}
	return s.needsYou(ctx, queue, pending, func(string, int64) string { return "" }).Total
}
