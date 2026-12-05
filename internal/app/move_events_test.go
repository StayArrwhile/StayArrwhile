package app_test

import (
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/events"
	"github.com/stayarrwhile/stayarrwhile/internal/library"
)

// TestMoveAnnouncesEachTitle is item 160 W-2: the move job's one live
// update named only the kind ("film"), so an open film page, which
// refetches on its own id, kept "◐ Moving to …" and Edit refused another
// move until it was opened again. Each moved title's update names it.
func TestMoveAnnouncesEachTitle(t *testing.T) {
	w := newMoveWorld(t)
	a, _ := w.filmOnDisk(t, 812001)
	b, _ := w.filmOnDisk(t, 812002)
	updates := w.h.app.Bus.Subscribe(64, func(e events.Event) bool { return e.Type == library.EventItemUpdated })
	defer updates.Close()
	w.moveFilms(t, []int64{a, b}, "2")
	seen := map[int64]bool{}
	deadline := time.After(5 * time.Second)
	for !seen[a] || !seen[b] {
		select {
		case e := <-updates.C:
			ie, ok := e.Data.(library.ItemEvent)
			if !ok || ie.Kind != "film" {
				continue
			}
			if ie.ID == 0 {
				t.Fatalf("an item.updated named no title: %+v", ie)
			}
			seen[ie.ID] = true
		case <-deadline:
			t.Fatalf("item.updated named %v, want films %d and %d", seen, a, b)
		}
	}
}
