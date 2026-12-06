package autopilot

import (
	"context"
	"fmt"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/downloads"
)

// leftoversEvery is how often Automatic looks at the download folders, and
// leftoversFirst how long after a start it first looks (the poll has said
// by then which downloads the clients still have).
const (
	leftoversEvery = 6 * time.Hour
	leftoversFirst = 10 * time.Minute
)

// leftoversTick deletes the imported leftovers when Leftovers is Automatic
// and a look is due (item 124).
func (s *Service) leftoversTick(ctx context.Context) {
	if s.Downloads == nil {
		return
	}
	now := s.Clock.Now()
	s.mu.Lock()
	if s.leftNext.IsZero() {
		s.leftNext = now.Add(leftoversFirst)
	}
	due := !now.Before(s.leftNext)
	if due {
		s.leftNext = now.Add(leftoversEvery)
	}
	s.mu.Unlock()
	if !due || s.Load(ctx).Leftovers.Mode != Auto {
		return
	}
	s.TidyLeftovers(ctx)
}

// TidyLeftovers deletes every imported leftover now, and writes each to the
// log. A deletion that fails becomes a card.
func (s *Service) TidyLeftovers(ctx context.Context) []downloads.Leftover {
	removed, kept, err := s.Downloads.RemoveImportedLeftovers(ctx, "the autopilot") // what waits goes at a later tick
	for _, l := range removed {
		s.note(ctx, Entry{Area: AreaLeftovers, Title: l.Name, DownloadID: nonZero(l.DownloadID), Action: ActCleaned,
			Reason: "Imported, and the library has its own copy: " + sizeWords(l.Size) + " freed",
			Detail: "Deleted " + l.Path + ", which " + l.Client + " left in its download folder."})
	}
	for _, l := range kept {
		if l.KeptWhy == "" {
			continue // waiting to be quiet: said in Activity, gone at a later tick
		}
		// Changed since the look: kept on purpose, not a failure.
		s.note(ctx, Entry{Area: AreaLeftovers, Title: l.Name, DownloadID: nonZero(l.DownloadID), Action: ActWarned,
			Reason: "Kept, because " + l.KeptWhy,
			Detail: l.Path + " changed since the look, so it wasn't deleted; the next look decides."})
	}
	if err != nil {
		s.raise(ctx, Card{Key: "leftovers", Area: AreaLeftovers, Title: "Files left in the download folder couldn't be deleted",
			Detail: err.Error(), NextStep: "Check StayArrwhile may delete in that folder, or delete the files by hand.",
			Href: "/activity", Choices: []Choice{{Action: "dismiss", Label: "OK", Primary: true}}})
	} else {
		s.drop(ctx, "leftovers")
	}
	return removed
}

func nonZero(id int64) *int64 {
	if id == 0 {
		return nil
	}
	return &id
}

// sizeWords says a size the way Activity does: "1.4 GB", "820 MB".
func sizeWords(n int64) string {
	switch {
	case n >= 1<<30:
		return fmt.Sprintf("%.1f GB", float64(n)/(1<<30))
	case n >= 1<<20:
		return fmt.Sprintf("%d MB", n>>20)
	default:
		return fmt.Sprintf("%d KB", (n+1023)>>10)
	}
}
