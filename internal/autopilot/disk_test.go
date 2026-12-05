package autopilot

import (
	"context"
	"sync"
	"testing"

	"github.com/stayarrwhile/stayarrwhile/internal/decision"
)

type diskWorld struct {
	*world
	mu   sync.Mutex
	free map[string]int64
}

func newDiskWorld(t *testing.T) *diskWorld {
	t.Helper()
	w := &diskWorld{world: newWorld(t), free: map[string]int64{}}
	if _, err := w.db.SQL.Exec(`INSERT INTO root_folders (id, path, kind, created_at) VALUES (1, '/media/films', 'film', 1), (2, '/media/tv', 'tv', 1)`); err != nil {
		t.Fatal(err)
	}
	w.ap.FreeSpace = func(p string) (int64, error) {
		w.mu.Lock()
		defer w.mu.Unlock()
		return w.free[p], nil
	}
	w.setFree(1000, 1000)
	return w
}

func (w *diskWorld) setFree(films, tv int64) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.free["/media/films"], w.free["/media/tv"] = films<<30, tv<<30
}

// roots is what Settings · Autopilot shows for each folder.
func (w *diskWorld) roots(t *testing.T) (films, tv RootStage) {
	t.Helper()
	rs, err := w.ap.DiskStages(context.Background())
	if err != nil || len(rs) != 2 {
		t.Fatalf("stages %+v, %v", rs, err)
	}
	for _, r := range rs {
		if r.Path == "/media/films" {
			films = r
		} else {
			tv = r
		}
	}
	return films, tv
}

func (w *diskWorld) stage(t *testing.T, path string) decision.DiskStage {
	t.Helper()
	w.mu.Lock()
	free := w.free["/media/films"]
	w.mu.Unlock()
	return w.ap.DiskStage(context.Background(), path, free)
}

// TestSaveDiskSpaceAutomatic: with the default 100 GB floor, a folder under
// 300 GB prefers smaller releases, under 200 GB pauses upgrades too, and
// eases off with room again, each step in the log. Another folder isn't
// touched.
func TestSaveDiskSpaceAutomatic(t *testing.T) {
	w := newDiskWorld(t)
	ctx := context.Background()
	title := "/media/films/Northlight (2024)"
	w.ap.SaveSpace(ctx)
	if s := w.stage(t, title); s.PreferSmaller || s.PauseUpgrades || len(w.entries(t)) != 0 {
		t.Fatalf("1 TB free: %+v, want nothing", s)
	}

	w.setFree(250, 1000)
	w.ap.SaveSpace(ctx)
	if s := w.stage(t, title); !s.PreferSmaller || s.PauseUpgrades {
		t.Errorf("250 GB free: %+v, want smaller releases only", s)
	}
	es := w.entries(t)
	if len(es) != 1 || es[0].Area != AreaDisk || es[0].Action != ActSaving || es[0].Title != "/media/films" ||
		es[0].Reason != "250.0 GB free on /media/films, under 300 GB" || es[0].Detail != "Preferring much smaller releases of the same quality." {
		t.Fatalf("log %+v", es)
	}

	w.setFree(180, 1000)
	w.ap.SaveSpace(ctx)
	s := w.stage(t, title)
	if !s.PreferSmaller || !s.PauseUpgrades || s.Why != "180.0 GB free on /media/films, under 200 GB" {
		t.Errorf("180 GB free: %+v", s)
	}
	if es := w.entries(t); len(es) != 2 || es[0].Detail != "Preferring smaller releases, and upgrades are paused: titles with no file still get one." {
		t.Errorf("log %+v", es)
	}
	if s := w.ap.DiskStage(ctx, "/media/tv/Undertow", 1000<<30); s.PreferSmaller {
		t.Error("the TV folder has room: nothing should apply there")
	}

	w.ap.SaveSpace(ctx) // no change, no line
	w.setFree(400, 1000)
	w.ap.SaveSpace(ctx)
	if es := w.entries(t); len(es) != 3 || es[0].Action != ActEased || es[0].Reason != "400.0 GB free again" {
		t.Errorf("log %+v", es)
	}
	if s := w.stage(t, title); s.PreferSmaller {
		t.Error("eased off, but a stage still applies")
	}

	// What Settings · Autopilot shows.
	w.setFree(180, 1000)
	films, tv := w.roots(t)
	if films.Stage != "paused" || films.Why != "180.0 GB free on /media/films, under 200 GB" ||
		films.SmallerBelowGB != 300 || films.UpgradesBelowGB != 200 || films.FloorGB != 100 || tv.Stage != "none" || tv.Why != "" {
		t.Errorf("stages %+v %+v", films, tv)
	}
}

// TestSaveDiskSpaceAskMe: a filling folder gets one card; nothing applies
// until Save space, and Not now holds until the folder has room again.
func TestSaveDiskSpaceAskMe(t *testing.T) {
	w := newDiskWorld(t)
	ctx := context.Background()
	w.settings(t, func(s *Settings) { s.Disk.Mode = Ask })
	title := "/media/films/Northlight (2024)"
	w.setFree(180, 1000)
	w.ap.SaveSpace(ctx)
	cs := w.cards(t)
	if len(cs) != 1 {
		t.Fatalf("%d cards, want 1", len(cs))
	}
	c := cs[0]
	if c.Key != "disk:1" || c.Title != "/media/films is filling up" ||
		c.Detail != "180.0 GB free on /media/films, under 200 GB: 180.0 GB is free. At the free-space floor, grabs for this folder stop." ||
		c.NextStep != "Save space: prefer smaller releases there and pause upgrades, so the room left goes to titles you don't have yet. It goes back to normal once there's room." {
		t.Errorf("card %+v", c)
	}
	if s := w.stage(t, title); s.PreferSmaller || s.PauseUpgrades {
		t.Error("Ask me applied a stage before the answer")
	}
	if films, _ := w.roots(t); !films.Waiting || films.Stage != "none" {
		t.Errorf("stages while asking: %+v", films)
	}

	if err := w.ap.Resolve(ctx, c.ID, "save"); err != nil {
		t.Fatal(err)
	}
	if s := w.stage(t, title); !s.PauseUpgrades {
		t.Error("Save space didn't apply")
	}
	if es := w.entries(t); len(es) != 1 || es[0].Action != ActSaving {
		t.Errorf("log %+v", es)
	}

	// Room again: the answer is forgotten, and the next filling-up asks.
	w.setFree(500, 1000)
	w.ap.SaveSpace(ctx)
	w.setFree(250, 1000)
	w.ap.SaveSpace(ctx)
	cs = w.cards(t)
	if len(cs) != 1 {
		t.Fatalf("%d cards on filling up again, want 1", len(cs))
	}
	if err := w.ap.Resolve(ctx, cs[0].ID, "no"); err != nil {
		t.Fatal(err)
	}
	w.ap.SaveSpace(ctx)
	if len(w.cards(t)) != 0 {
		t.Error("asked again after Not now")
	}
	if s := w.stage(t, title); s.PreferSmaller {
		t.Error("Not now, but a stage applies")
	}
	if es := w.entries(t); es[0].Action != ActKept || es[0].Title != "/media/films" {
		t.Errorf("log %+v", es[0])
	}
}

// TestSaveDiskSpaceByHand: the manual pause applies whatever the mode; the
// storm forecast starts the first step early; Off applies nothing else.
func TestSaveDiskSpaceByHand(t *testing.T) {
	w := newDiskWorld(t)
	ctx := context.Background()
	w.settings(t, func(s *Settings) { s.Disk.Mode, s.Disk.PauseUpgrades = Off, true })
	w.setFree(150, 1000)
	s := w.stage(t, "/media/films/Northlight (2024)")
	if !s.PauseUpgrades || s.PreferSmaller || s.Why != "you paused them in Settings · Autopilot" {
		t.Errorf("manual pause with Off: %+v", s)
	}

	w.settings(t, func(s *Settings) { s.Disk.Mode = Auto })
	w.setFree(500, 1000)
	if _, err := w.db.SQL.Exec(`INSERT INTO storm_warnings (key, rule, item_kind, item_id, due_at, created_at, updated_at) VALUES ('disk_floor:root:1', 'disk_floor', 'root', 1, 1, 1, 1)`); err != nil {
		t.Fatal(err)
	}
	w.ap.SaveSpace(ctx)
	if s := w.stage(t, "/media/films/Northlight (2024)"); !s.PreferSmaller || s.PauseUpgrades {
		t.Errorf("forecast crossing the floor: %+v, want smaller releases only", s)
	}
	if es := w.entries(t); len(es) != 1 || es[0].Reason != "The storm forecast sees /media/films below the 100 GB floor within two weeks" {
		t.Errorf("log %+v", es)
	}
}
