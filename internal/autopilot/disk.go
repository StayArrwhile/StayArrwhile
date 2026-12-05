package autopilot

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/decision"
)

// Save disk space (F18): as a root folder fills up, first prefer smaller
// releases, then pause upgrades, so the room left goes to titles that have
// no file yet. At the free-space floor (Settings · Media management) grabs
// stop altogether; that part is the engine's. The thresholds default to
// three and two times the floor, and the storm warnings' disk forecast
// starts the first step early.

// Disk stages.
const (
	stageNone    = 0
	stageSmaller = 1 // prefer smaller releases
	stagePause   = 2 // and pause upgrades
)

// diskEvery is how often Save disk space looks.
const diskEvery = 5 * time.Minute

// diskStateKey keeps each root folder's last stage and the owner's answer
// to an Ask me card, across restarts.
const diskStateKey = "autopilot.disk"

type diskRoot struct {
	Stage int `json:"stage"`
	// Answer is the owner's answer to this filling-up's card: "" (not asked
	// or not answered), "yes" or "no". It is forgotten once the folder has
	// room again, so the next filling-up asks again.
	Answer string `json:"answer,omitempty"`
}

type diskState struct {
	Roots map[int64]diskRoot `json:"roots"`
}

func (s *Service) loadDisk(ctx context.Context) diskState {
	st := diskState{Roots: map[int64]diskRoot{}}
	if s.Settings != nil {
		_ = s.Settings.LoadJSON(ctx, diskStateKey, &st)
	}
	if st.Roots == nil {
		st.Roots = map[int64]diskRoot{}
	}
	return st
}

func (s *Service) saveDisk(ctx context.Context, st diskState) {
	if s.Settings == nil {
		return
	}
	if err := s.Settings.SaveJSON(ctx, diskStateKey, st); err != nil {
		s.Log.Warn("save the disk stages", "err", err)
	}
}

// rawStage is the stage a root folder's free space calls for, and why in
// words ("180 GB free on /media, under 200 GB").
func (s *Service) rawStage(ctx context.Context, d Disk, root dbgen.RootFolder, free int64) (int, string) {
	floorGB := 0
	if s.Settings != nil {
		if mm, err := s.Settings.MediaManagement(ctx); err == nil {
			floorGB = mm.FreeSpaceFloorGB
		}
	}
	smaller, upgrades := d.SmallerBelowGB, d.UpgradesBelowGB
	if smaller == 0 {
		smaller = 3 * floorGB
	}
	if upgrades == 0 {
		upgrades = 2 * floorGB
	}
	where := root.Path
	switch {
	case upgrades > 0 && free < int64(upgrades)<<30:
		return stagePause, fmt.Sprintf("%s free on %s, under %d GB", sizeWords(free), where, upgrades)
	case smaller > 0 && free < int64(smaller)<<30:
		return stageSmaller, fmt.Sprintf("%s free on %s, under %d GB", sizeWords(free), where, smaller)
	}
	// The storm forecast sees the floor crossed within two weeks.
	if w, err := s.DB.Q.GetStormWarningByKey(ctx, fmt.Sprintf("disk_floor:root:%d", root.ID)); err == nil && w.Status == "open" {
		return stageSmaller, fmt.Sprintf("the storm forecast sees %s below the %d GB floor within two weeks", where, floorGB)
	}
	return stageNone, ""
}

// DiskStage is what Save disk space asks of the engine for a title in the
// root folder at rootPath with free bytes free (-1: unknown). The manual
// pause applies whatever the mode.
func (s *Service) DiskStage(ctx context.Context, rootPath string, free int64) decision.DiskStage {
	d := s.Load(ctx).Disk
	var out decision.DiskStage
	if d.PauseUpgrades {
		out.PauseUpgrades, out.Why = true, "you paused them in Settings · Autopilot"
	}
	if d.Mode == Off || free < 0 {
		return out
	}
	root, ok := s.rootFor(ctx, rootPath)
	if !ok {
		return out
	}
	stage, why := s.rawStage(ctx, d, root, free)
	if stage == stageNone || (d.Mode == Ask && s.loadDisk(ctx).Roots[root.ID].Answer != "yes") {
		return out
	}
	out.PreferSmaller = true
	if stage >= stagePause && !out.PauseUpgrades {
		out.PauseUpgrades, out.Why = true, why
	}
	return out
}

// rootFor finds the root folder a path is in (the longest match).
func (s *Service) rootFor(ctx context.Context, path string) (dbgen.RootFolder, bool) {
	roots, err := s.DB.Q.ListRootFolders(ctx)
	if err != nil {
		return dbgen.RootFolder{}, false
	}
	clean := func(p string) string { return strings.TrimRight(filepath.ToSlash(filepath.Clean(p)), "/") }
	p := clean(path)
	var best dbgen.RootFolder
	for _, r := range roots {
		rp := clean(r.Path)
		if (p == rp || strings.HasPrefix(p, rp+"/")) && len(rp) > len(best.Path) {
			best = r
		}
	}
	return best, best.ID != 0
}

func (s *Service) diskTick(ctx context.Context) {
	if s.FreeSpace == nil {
		return
	}
	now := s.Clock.Now()
	s.mu.Lock()
	due := !now.Before(s.diskNext)
	if due {
		s.diskNext = now.Add(diskEvery)
	}
	s.mu.Unlock()
	if due {
		s.SaveSpace(ctx)
	}
}

// SaveSpace does one round of Save disk space: each root folder's stage,
// written to the log when it changes (Automatic, or once the owner said yes),
// and a card per folder that fills up under Ask me.
func (s *Service) SaveSpace(ctx context.Context) {
	d := s.Load(ctx).Disk
	roots, err := s.DB.Q.ListRootFolders(ctx)
	if err != nil {
		s.Log.Warn("list the root folders for Save disk space", "err", err)
		return
	}
	st := s.loadDisk(ctx)
	seen := map[int64]bool{}
	for _, root := range roots {
		seen[root.ID] = true
		free, err := s.FreeSpace(root.Path)
		if err != nil {
			continue
		}
		stage, why := s.rawStage(ctx, d, root, free)
		prev := st.Roots[root.ID]
		cur := diskRoot{Stage: stage, Answer: prev.Answer}
		key := fmt.Sprintf("disk:%d", root.ID)
		if stage == stageNone {
			cur.Answer = ""
		}
		applied := stage
		switch {
		case d.Mode == Off:
			applied, cur.Answer = stageNone, ""
			s.drop(ctx, key)
		case d.Mode == Ask && stage != stageNone && cur.Answer == "":
			applied = stageNone
			s.raise(ctx, diskCard(root, stage, why, free))
		case d.Mode == Ask && cur.Answer != "yes":
			applied = stageNone
			s.drop(ctx, key)
		default:
			s.drop(ctx, key)
		}
		cur.Stage = applied
		if applied != prev.Stage {
			s.noteStage(ctx, root, prev.Stage, applied, why, free)
		}
		st.Roots[root.ID] = cur
	}
	for id := range st.Roots {
		if !seen[id] {
			delete(st.Roots, id)
			s.drop(ctx, fmt.Sprintf("disk:%d", id))
		}
	}
	s.saveDisk(ctx, st)
}

func diskCard(root dbgen.RootFolder, stage int, why string, free int64) Card {
	steps := "prefer smaller releases there"
	if stage >= stagePause {
		steps = "prefer smaller releases there and pause upgrades"
	}
	return Card{
		Key: fmt.Sprintf("disk:%d", root.ID), Area: AreaDisk, ItemKind: "root", ItemID: root.ID,
		Title:    root.Path + " is filling up",
		Detail:   fmt.Sprintf("%s: %s is free. At the free-space floor, grabs for this folder stop.", capFirst(why), sizeWords(free)),
		NextStep: fmt.Sprintf("Save space: %s, so the room left goes to titles you don't have yet. It goes back to normal once there's room.", steps),
		Href:     "/settings/autopilot",
		Choices:  []Choice{{Action: "save", Label: "Save space", Primary: true}, {Action: "no", Label: "Not now"}},
	}
}

func capFirst(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

// noteStage writes a root folder's change of stage to the log.
func (s *Service) noteStage(ctx context.Context, root dbgen.RootFolder, from, to int, why string, free int64) {
	e := Entry{Area: AreaDisk, ItemKind: "root", ItemID: root.ID, Title: root.Path}
	switch to {
	case stageNone:
		e.Action, e.Reason = ActEased, fmt.Sprintf("%s free again", sizeWords(free))
		e.Detail = "Releases are chosen by score again, and upgrades are back on."
	case stageSmaller:
		e.Action, e.Reason = ActSaving, capFirst(why)
		e.Detail = "Preferring much smaller releases of the same quality."
		if from == stagePause {
			e.Detail += " Upgrades are back on."
		}
	default:
		e.Action, e.Reason = ActSaving, capFirst(why)
		e.Detail = "Preferring smaller releases, and upgrades are paused: titles with no file still get one."
	}
	s.note(ctx, e)
}

// resolveDisk acts on a Save disk space card.
func (s *Service) resolveDisk(ctx context.Context, c Card, action string) error {
	if action != "save" && action != "no" {
		return ErrUnknownChoice
	}
	st := s.loadDisk(ctx)
	r := st.Roots[c.ItemID]
	r.Answer = map[string]string{"save": "yes", "no": "no"}[action]
	st.Roots[c.ItemID] = r
	s.saveDisk(ctx, st)
	s.drop(ctx, c.Key)
	if action == "save" {
		s.SaveSpace(ctx) // the stage applies, and the log says so, now
	} else {
		s.note(ctx, Entry{Area: AreaDisk, ItemKind: "root", ItemID: c.ItemID, Title: strings.TrimSuffix(c.Title, " is filling up"), Action: ActKept,
			Reason: "You chose Not now", Detail: "Releases are chosen as usual until the folder has room again; the next time it fills up you'll be asked again."})
	}
	return nil
}

// RootStage is one root folder now, for Settings · Autopilot.
type RootStage struct {
	RootID          int64  `json:"rootId"`
	Path            string `json:"path"`
	Free            int64  `json:"free"`
	Stage           string `json:"stage"` // none | smaller | paused
	Why             string `json:"why"`
	Waiting         bool   `json:"waiting,omitempty"`
	SmallerBelowGB  int    `json:"smallerBelowGb"`
	UpgradesBelowGB int    `json:"upgradesBelowGb"`
	FloorGB         int    `json:"floorGb"`
}

// DiskStages says what Save disk space does in each root folder now.
func (s *Service) DiskStages(ctx context.Context) ([]RootStage, error) {
	roots, err := s.DB.Q.ListRootFolders(ctx)
	if err != nil {
		return nil, fmt.Errorf("list the root folders: %w", err)
	}
	d := s.Load(ctx).Disk
	floorGB := 0
	if s.Settings != nil {
		if mm, err := s.Settings.MediaManagement(ctx); err == nil {
			floorGB = mm.FreeSpaceFloorGB
		}
	}
	smaller, upgrades := d.SmallerBelowGB, d.UpgradesBelowGB
	if smaller == 0 {
		smaller = 3 * floorGB
	}
	if upgrades == 0 {
		upgrades = 2 * floorGB
	}
	st := s.loadDisk(ctx)
	out := make([]RootStage, 0, len(roots))
	for _, root := range roots {
		rs := RootStage{RootID: root.ID, Path: root.Path, Free: -1, Stage: "none", SmallerBelowGB: smaller, UpgradesBelowGB: upgrades, FloorGB: floorGB}
		if s.FreeSpace != nil {
			if free, err := s.FreeSpace(root.Path); err == nil {
				rs.Free = free
			}
		}
		ds := s.DiskStage(ctx, root.Path, rs.Free)
		switch {
		case ds.PauseUpgrades:
			rs.Stage, rs.Why = "paused", ds.Why
		case ds.PreferSmaller:
			rs.Stage = "smaller"
		}
		if rs.Free >= 0 && d.Mode != Off {
			raw, why := s.rawStage(ctx, d, root, rs.Free)
			if rs.Why == "" {
				rs.Why = why
			}
			rs.Waiting = d.Mode == Ask && raw != stageNone && st.Roots[root.ID].Answer != "yes"
		}
		if rs.Stage == "none" && !rs.Waiting {
			rs.Why = ""
		}
		out = append(out, rs)
	}
	return out, nil
}
