package subtitles

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/jobs"
	"github.com/stayarrwhile/stayarrwhile/internal/mediainfo"
)

// TrackState is one subtitle of one file, as the Series and Film pages
// show it: ● have, ○ wanted, ▲ failed, ◐ searching.
type TrackState struct {
	ID        int64  `json:"id"` // subtitle_files id (0 for a wanted one)
	Lang      string `json:"lang"`
	LangName  string `json:"langName"`
	Forced    bool   `json:"forced"`
	HI        bool   `json:"hi"`
	State     string `json:"state"`  // have | wanted | failed | searching | none_needed
	Source    string `json:"source"` // embedded | sidecar | download | "" (wanted)
	Wanted    bool   `json:"wanted"` // the profile asks for it
	Provider  string `json:"provider"`
	Score     int    `json:"score"`
	HashMatch bool   `json:"hashMatch"`
	Sync      string `json:"sync"`
	OffsetMs  int64  `json:"offsetMs"`
	Problem   string `json:"problem"`
	Release   string `json:"release"`
	Path      string `json:"path"`
	// Detail is one line in plain words ("synced · offset −0.42 s",
	// "embedded track", "none found yet · searched 10:41").
	Detail string `json:"detail"`
}

// FileState is one library file's subtitles.
type FileState struct {
	MediaFileID int64        `json:"mediaFileId"`
	Path        string       `json:"path"`
	Label       string       `json:"label"`
	Tracks      []TrackState `json:"tracks"`
	ProbeError  string       `json:"probeError"`
}

// ItemState is a film's or series' subtitles.
type ItemState struct {
	Assignment Assignment  `json:"assignment"`
	Files      []FileState `json:"files"`
}

// ItemStates reads the state of every file of a film or series. It
// doesn't touch the disk (the search jobs keep the rows current).
func (s *Service) ItemStates(ctx context.Context, kind string, id int64) (ItemState, error) {
	var qp int64
	var original string // TMDB's, for "Only what I can't understand"
	switch kind {
	case "film":
		f, err := s.DB.Q.GetFilm(ctx, id)
		if err != nil {
			return ItemState{}, err
		}
		qp, original = f.ProfileID, f.OriginalLanguage
	case "series":
		sr, err := s.DB.Q.GetSeries(ctx, id)
		if err != nil {
			return ItemState{}, err
		}
		qp, original = sr.ProfileID, sr.OriginalLanguage
	default:
		return ItemState{}, fmt.Errorf("unknown kind %q", kind)
	}
	out := ItemState{Assignment: s.Resolve(ctx, kind, id, qp), Files: []FileState{}}
	ids, err := s.itemFiles(ctx, kind, id)
	if err != nil || len(ids) == 0 {
		return out, err
	}
	st, _ := s.LoadSettings(ctx)
	rows, err := s.DB.Q.ListSubtitleFilesFor(ctx, ids)
	if err != nil {
		return out, err
	}
	searches, _ := s.DB.Q.ListSubtitleSearchesFor(ctx, ids)
	byFile := map[int64][]dbgen.SubtitleFile{}
	for _, r := range rows {
		byFile[r.MediaFileID] = append(byFile[r.MediaFileID], r)
	}
	type sk struct {
		id     int64
		lang   string
		forced int64
	}
	searchOf := map[sk]dbgen.SubtitleSearch{}
	for _, x := range searches {
		searchOf[sk{x.MediaFileID, x.Lang, x.Forced}] = x
	}
	active := s.Active()
	for _, mid := range ids {
		mf, err := s.DB.Q.GetMediaFile(ctx, mid)
		if err != nil {
			continue
		}
		fs := FileState{MediaFileID: mid, Path: mf.Path, Label: strings.TrimSuffix(filepath.Base(mf.Path), filepath.Ext(mf.Path)), Tracks: []TrackState{}}
		facts := mediainfo.Decode(mf.MediainfoJson)
		fs.ProbeError = facts.ProbeError
		used := map[int64]bool{}
		if out.Assignment.Profile != nil {
			p := out.Assignment.Profile.forSpeech(facts, original)
			for _, w := range p.Wants() {
				var hit *dbgen.SubtitleFile
				for i := range byFile[mid] {
					r := byFile[mid][i]
					if satisfies(r, w, p, st) && (hit == nil || better(r, *hit)) {
						hit = &byFile[mid][i]
					}
				}
				if hit != nil {
					used[hit.ID] = true
					t := s.trackOf(*hit)
					t.Wanted = true
					fs.Tracks = append(fs.Tracks, t)
					continue
				}
				t := TrackState{Lang: w.Lang, LangName: LanguageName(w.Lang), Forced: w.Forced, State: "wanted", Wanted: true}
				x, searched := searchOf[sk{mid, w.Lang, b2i(w.Forced)}]
				if step, ok := active[mid]; ok {
					t.State, t.Detail = "searching", strings.TrimPrefix(step, s.labelPrefix(step))
				} else if searched && (x.Result == ResultNoForced || x.Result == ResultNoForcedDone) {
					// Nothing forced to find (item 115).
					t.State, t.Detail = "none_needed", x.Detail+" · searched "+s.when(x.SearchedAt)
				} else if x, ok := searchOf[sk{mid, w.Lang, b2i(w.Forced)}]; ok && x.Result != ResultUpgradeNone {
					t.Detail = x.Detail
					if x.SearchedAt > 0 {
						t.Detail += " · searched " + s.when(x.SearchedAt)
					}
				} else {
					t.Detail = "not searched yet"
				}
				fs.Tracks = append(fs.Tracks, t)
			}
		}
		for _, r := range byFile[mid] {
			if !used[r.ID] {
				fs.Tracks = append(fs.Tracks, s.trackOf(r))
			}
		}
		out.Files = append(out.Files, fs)
	}
	return out, nil
}

func (s *Service) labelPrefix(step string) string {
	if i := strings.Index(step, " · "); i >= 0 {
		return step[:i+len(" · ")]
	}
	return ""
}

func (s *Service) when(ms int64) string {
	t := time.UnixMilli(ms).In(s.zone())
	now := s.now().In(s.zone())
	if t.Year() == now.Year() && t.YearDay() == now.YearDay() {
		return t.Format("15:04")
	}
	return t.Format("2 Jan 15:04")
}

// better prefers a usable, synced, higher-scoring download over the rest.
func better(a, b dbgen.SubtitleFile) bool {
	rank := func(r dbgen.SubtitleFile) int {
		n := int(r.Score)
		if r.Sync == "failed" && r.Resolved == 0 {
			n -= 1000
		}
		if r.Source == "embedded" {
			n += 500 // inside the file: always in sync
		}
		return n
	}
	return rank(a) > rank(b)
}

func (s *Service) trackOf(r dbgen.SubtitleFile) TrackState {
	t := TrackState{ID: r.ID, Lang: r.Lang, LangName: LanguageName(r.Lang), Forced: r.Forced == 1, HI: r.Hi == 1, State: "have",
		Source: r.Source, Provider: r.Provider, Score: int(r.Score), HashMatch: r.HashMatch == 1, Sync: r.Sync, OffsetMs: r.OffsetMs,
		Problem: r.Problem, Release: r.ReleaseName, Path: r.Path}
	if r.Lang == "und" {
		t.LangName = "Unknown language"
	}
	switch {
	case r.Sync == "failed" && r.Resolved == 0:
		t.State = "failed"
		t.Detail = "kept unsynced · " + r.Problem
	case r.Source == "embedded":
		t.Detail = "embedded track (" + r.Codec + ")"
	case r.Source == "sidecar":
		t.Detail = "file on disk"
	case r.Sync == "synced":
		t.Detail = fmt.Sprintf("%s · score %d · synced, offset %s", ProviderLabels[r.Provider], r.Score, FormatOffset(time.Duration(r.OffsetMs)*time.Millisecond))
		if r.Problem != "" && r.Resolved == 0 {
			t.Detail += " · a large shift: check it plays in step (Needs you)"
		}
	case r.Sync == "failed":
		t.Detail = fmt.Sprintf("%s · score %d · kept unsynced (your choice)", ProviderLabels[r.Provider], r.Score)
	default:
		t.Detail = fmt.Sprintf("%s · score %d · not synced", ProviderLabels[r.Provider], r.Score)
	}
	if r.HashMatch == 1 && r.Source == "download" {
		t.Detail += " · exact file match"
	}
	return t
}

// --- Needs you ---

// Problem is a subtitle that needs a decision: its sync failed and the
// unsynced file was kept.
type Problem struct {
	ID          int64  `json:"id"`
	MediaFileID int64  `json:"mediaFileId"`
	ItemKind    string `json:"itemKind"`
	ItemID      int64  `json:"itemId"`
	ItemTitle   string `json:"itemTitle"`
	Lang        string `json:"lang"`
	LangName    string `json:"langName"`
	Path        string `json:"path"`
	Problem     string `json:"problem"`
	At          int64  `json:"at"`
	// Kind: unsynced (the sync failed; the file is in place as it came) or
	// shift (synced, but moved a long way: item 115).
	Kind string `json:"kind"`
}

// Problem kinds.
const (
	ProblemUnsynced = "unsynced"
	ProblemShift    = "shift"
)

// Problems lists the subtitles waiting for a decision.
func (s *Service) Problems(ctx context.Context, limit int64) ([]Problem, error) {
	rows, err := s.DB.Q.ListSubtitleProblems(ctx, limit)
	if err != nil {
		return nil, err
	}
	out := []Problem{}
	for _, r := range rows {
		ref, err := s.Ref(ctx, r.MediaFileID)
		if err != nil {
			continue
		}
		kind, id := ref.itemKind()
		pk := ProblemUnsynced
		if r.Sync == "synced" {
			pk = ProblemShift
		}
		out = append(out, Problem{ID: r.ID, MediaFileID: r.MediaFileID, ItemKind: kind, ItemID: id, ItemTitle: ref.Label(),
			Lang: r.Lang, LangName: LanguageName(r.Lang), Path: r.Path, Problem: r.Problem, At: r.UpdatedAt, Kind: pk})
	}
	return out, nil
}

// Resolve actions.
const (
	ActRetrySync = "retry_sync"
	ActKeep      = "keep"
	ActReplace   = "replace"
)

// ResolveProblem acts on a Needs-you card.
func (s *Service) ResolveProblem(ctx context.Context, id int64, action string) error {
	row, err := s.DB.Q.GetSubtitleFile(ctx, id)
	if err != nil {
		return errors.New("that subtitle isn't there any more")
	}
	now := s.now().UnixMilli()
	switch action {
	case ActKeep:
		return s.DB.Q.SetSubtitleSync(ctx, dbgen.SetSubtitleSyncParams{ID: id, Sync: row.Sync, OffsetMs: row.OffsetMs, Problem: row.Problem, Resolved: 1, Now: now})
	case ActRetrySync:
		_, _, err := s.Jobs.Enqueue(ctx, JobResync, map[string]any{"subtitleId": id}, jobs.EnqueueOptions{Trigger: jobs.TriggerManual, Priority: 10})
		return err
	case ActReplace:
		ref, err := s.Ref(ctx, row.MediaFileID)
		if err != nil {
			return err
		}
		// Item 156 M-2: recycled only in the title's turn, never while its
		// folder is being moved.
		unlock, err := s.titleTurn(ctx, ref)
		if err != nil {
			return err
		}
		defer unlock()
		if row.Provider != "" && row.ProviderID != "" {
			// Item 172: unblocked, the next search could fetch it again.
			if err := s.DB.Q.BlockSubtitle(ctx, dbgen.BlockSubtitleParams{MediaFileID: row.MediaFileID, Provider: row.Provider,
				ProviderID: row.ProviderID, Reason: "turned down: " + row.Problem, Now: now}); err != nil {
				return fmt.Errorf("block the subtitle you turned down: %w", err)
			}
		}
		if row.Path != "" {
			if err := s.recycle(ctx, ref, filepath.FromSlash(row.Path)); err != nil && !errors.Is(err, os.ErrNotExist) {
				return fmt.Errorf("couldn't move the subtitle to the recycle bin: %w", err)
			}
		}
		_ = s.DB.Q.DeleteSubtitleFile(ctx, id)
		_, _, err = s.Jobs.Enqueue(ctx, JobSearch, map[string]any{"mediaFileIds": []int64{row.MediaFileID}, "reason": "replace"},
			jobs.EnqueueOptions{Trigger: jobs.TriggerManual, Priority: 10})
		return err
	}
	return fmt.Errorf("unknown action %q", action)
}

func (s *Service) jobResync(ctx context.Context, run *jobs.Run) error {
	var a struct {
		SubtitleID int64 `json:"subtitleId"`
	}
	if err := run.Args(&a); err != nil {
		return err
	}
	row, err := s.DB.Q.GetSubtitleFile(ctx, a.SubtitleID)
	if err != nil {
		return jobs.Permanent(errors.New("that subtitle isn't there any more"))
	}
	ref, err := s.Ref(ctx, row.MediaFileID)
	if err != nil {
		return jobs.Permanent(err)
	}
	st, _ := s.LoadSettings(ctx)
	path := filepath.FromSlash(row.Path)
	b, err := os.ReadFile(path) //nolint:gosec // a library sidecar
	if err != nil {
		return jobs.Permanent(fmt.Errorf("read the subtitle: %w", err))
	}
	cues, err := ParseSRT(b)
	if err != nil {
		return jobs.Permanent(err)
	}
	s.setActive(row.MediaFileID, ref.Label()+" · syncing "+row.Lang+" to the audio")
	defer s.setActive(row.MediaFileID, "")
	run.Progress(ctx, 0.2, ref.Label()+" · syncing "+row.Lang)
	work, err := s.workDir()
	if err != nil {
		return err
	}
	out := filepath.Join(work, "stayarr-sub-"+fmt.Sprint(time.Now().UnixNano())+".synced.srt")
	defer func() { _ = os.Remove(out) }()
	in := filepath.Join(work, "stayarr-sub-"+fmt.Sprint(time.Now().UnixNano())+".srt")
	if err := os.WriteFile(in, FormatSRT(cues), 0o600); err != nil {
		return err
	}
	defer func() { _ = os.Remove(in) }()
	state, offset, problem := s.runSync(ctx, ref, row.Lang, in, out, cues, st)
	now := s.now().UnixMilli()
	if state != "synced" {
		if problem == "" {
			problem = "the sync didn't run"
		}
		_ = s.DB.Q.SetSubtitleSync(ctx, dbgen.SetSubtitleSyncParams{ID: row.ID, Sync: "failed", Problem: problem, Now: now})
		run.Progress(ctx, 1, "Still not synced: "+problem)
		return nil
	}
	// Item 156 M-2: put back only in the title's turn; while its folder
	// is being moved the job is tried again later.
	unlock, err := s.titleTurn(ctx, ref)
	if err != nil {
		return err
	}
	defer unlock()
	// Where it is now: a move may have finished while it synced.
	if cur, err := s.DB.Q.GetSubtitleFile(ctx, row.ID); err == nil {
		path = filepath.FromSlash(cur.Path)
	}
	if _, err := os.Stat(path); err != nil {
		return jobs.Permanent(fmt.Errorf("the subtitle isn't at %s any more: %w", path, err))
	}
	if err := s.recycle(ctx, ref, path); err != nil {
		return fmt.Errorf("move the unsynced subtitle aside: %w", err)
	}
	if err := copyNew(out, path); err != nil {
		return fmt.Errorf("put the synced subtitle in place: %w", err)
	}
	_ = s.DB.Q.SetSubtitleSync(ctx, dbgen.SetSubtitleSyncParams{ID: row.ID, Sync: "synced", OffsetMs: offset.Milliseconds(), Problem: problem, Now: now})
	row.Sync, row.OffsetMs, row.Problem = "synced", offset.Milliseconds(), problem
	s.history(ctx, ref, row, false, dbgen.SubtitleFile{})
	run.Progress(ctx, 1, fmt.Sprintf("%s · %s synced, offset %s", ref.Label(), row.Lang, FormatOffset(offset)))
	return nil
}
