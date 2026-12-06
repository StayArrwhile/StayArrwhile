package autopilot

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/downloads"
	"github.com/stayarrwhile/stayarrwhile/internal/importer"
)

// Self-healing held-up imports (F13). The importer holds an import up with
// a code; the causes below are ones that go away by themselves or with
// another look, so the autopilot tries again (Automatic), a little later
// each time, and shows every try. Only after the last try does the card
// stay in Needs you, saying what was tried. The rest (a sample, the wrong
// film, not an upgrade) need a person's decision and go straight there.
var healable = map[string]string{
	// The client said nowhere, or StayArrwhile can't see the folder yet:
	// a client still moving or copying files, a share that wasn't mounted
	// yet. Each try asks the client again where the files are.
	"path_missing": "Asked the client where the files are now and looked again",
	// A copy that stalled or a file that was busy.
	"transfer_failed": "Placed the files again",
	// The old file couldn't be moved aside (a busy share).
	"recycle_failed": "Moved the old file aside again",
	// Music whose track list hadn't arrived from MusicBrainz yet.
	"no_tracks": "Looked for the album's track list again",
	// The disk was nearly full: space may have been freed since.
	"disk_full": "Checked the free space again",
}

// healWaits are the gaps before each try: 2, 10 and 30 minutes, then an
// hour.
var healWaits = []time.Duration{2 * time.Minute, 10 * time.Minute, 30 * time.Minute, time.Hour}

func healWait(try int) time.Duration {
	if try < len(healWaits) {
		return healWaits[try]
	}
	return healWaits[len(healWaits)-1]
}

// canHeal says whether a held-up import is one the autopilot may retry.
func canHeal(b *importer.Blocked) bool {
	if _, ok := healable[b.Code]; !ok {
		return false
	}
	for _, c := range b.Choices {
		if c.Action == "retry" {
			return true
		}
	}
	return false
}

// Held is told an import that was held up (importer.AfterBlocked). In
// Automatic, a cause it knows gets its next try booked.
func (s *Service) Held(ctx context.Context, d dbgen.Download, b *importer.Blocked) {
	st := s.Load(ctx).Imports
	// A guess the audio proved wrong is searched again (item 174), unless a
	// person has answered a card for this download already ("Import anyway
	// keeps it as it is"): then it waits for them as a card.
	if st.Mode == Auto && b.Code == importer.CodeWrongAudio && len(b.Answered) == 0 {
		s.searchAgain(ctx, d, b)
		return
	}
	if st.Mode != Auto || !canHeal(b) {
		if d.HealAt != 0 {
			if err := s.DB.Q.SetDownloadHeal(ctx, dbgen.SetDownloadHealParams{ID: d.ID, HealTries: d.HealTries}); err != nil {
				s.Log.Warn("an import's next try wasn't cancelled; it may be tried once more", "download_id", d.ID, "err", err)
			}
		}
		return
	}
	cur, err := s.DB.Q.GetDownload(ctx, d.ID)
	if err != nil {
		return
	}
	title := s.titleOf(ctx, cur)
	what := strings.TrimSuffix(b.Title, ".")
	if int(cur.HealTries) >= st.MaxTries {
		if err := s.DB.Q.SetDownloadHeal(ctx, dbgen.SetDownloadHealParams{ID: d.ID, HealTries: cur.HealTries}); err != nil {
			s.Log.Warn("an import's next try wasn't cancelled; it may be tried once more", "download_id", d.ID, "err", err)
		}
		s.note(ctx, Entry{Area: AreaImports, ItemKind: d.ItemKind, ItemID: d.ItemID, DownloadID: idp(d.ID), Title: title,
			Action: ActGaveUp, Outcome: Waiting, Reason: fmt.Sprintf("%s after %d %s: it waits for you in Needs you.", what, cur.HealTries, plural(int(cur.HealTries), "try", "tries")),
			Detail: d.Title})
		return
	}
	at := s.Clock.Now().Add(healWait(int(cur.HealTries)))
	if err := s.DB.Q.SetDownloadHeal(ctx, dbgen.SetDownloadHealParams{ID: d.ID, HealTries: cur.HealTries, HealAt: at.UnixMilli()}); err != nil {
		s.Log.Warn("book an import's next try", "download_id", d.ID, "err", err)
		return
	}
	s.changed()
}

// HealDue runs the tries that are due (every minute, from Run): each goes
// back to the import queue the way Try again does.
func (s *Service) HealDue(ctx context.Context) {
	rows, err := s.DB.Q.ListHealDue(ctx, s.Clock.Now().UnixMilli())
	if err != nil {
		s.Log.Warn("list imports to try again", "err", err)
		return
	}
	st := s.Load(ctx).Imports
	for _, d := range rows {
		try := d.HealTries + 1
		if err := s.DB.Q.SetDownloadHeal(ctx, dbgen.SetDownloadHealParams{ID: d.ID, HealTries: try}); err != nil {
			continue
		}
		if st.Mode != Auto {
			continue // switched off since it was booked
		}
		code, why := blockedOf(d)
		e := Entry{Area: AreaImports, ItemKind: d.ItemKind, ItemID: d.ItemID, DownloadID: idp(d.ID), Title: s.titleOf(ctx, d),
			Action: ActRetried, Outcome: Waiting, Reason: fmt.Sprintf("%s: %s (try %d of %d).", why, strings.ToLower(healable[code][:1])+healable[code][1:], try, st.MaxTries),
			Detail: d.Title}
		if s.Retry == nil {
			continue
		}
		if err := s.Retry(ctx, d.ID); err != nil {
			e.Outcome, e.Detail = Failed, d.Title+" · "+err.Error()
		}
		s.note(ctx, e)
	}
}

// blockedOf reads a held-up download's code and title.
func blockedOf(d dbgen.Download) (code, title string) {
	var b importer.Blocked
	if json.Unmarshal([]byte(d.BlockedJson), &b) == nil && b.Code != "" {
		return b.Code, strings.TrimSuffix(b.Title, ".")
	}
	return "", strings.TrimSuffix(d.Error, ".")
}

// Imported is told a download that was imported (importer.AfterImported):
// one that needed tries is written down as fixed by itself.
func (s *Service) Imported(ctx context.Context, d dbgen.Download) {
	cur, err := s.DB.Q.GetDownload(ctx, d.ID)
	if err != nil || cur.HealTries == 0 {
		return
	}
	_ = s.DB.Q.SetDownloadHeal(ctx, dbgen.SetDownloadHealParams{ID: d.ID})
	s.note(ctx, Entry{Area: AreaImports, ItemKind: d.ItemKind, ItemID: d.ItemID, DownloadID: idp(d.ID), Title: s.titleOf(ctx, cur),
		Action: ActHealed, Reason: fmt.Sprintf("Imported on try %d: nothing for you to do.", cur.HealTries), Detail: d.Title})
}

// healOf is a held-up import being retried (or retried and given up on),
// for its queue item.
func (s *Service) healOf(d dbgen.Download) *downloads.Heal {
	if d.Status != "blocked" || (d.HealTries == 0 && d.HealAt == 0) {
		return nil
	}
	h := &downloads.Heal{Tries: int(d.HealTries), MaxTries: s.Load(context.Background()).Imports.MaxTries, NextAt: d.HealAt, Tried: []string{}}
	rows, err := s.DB.Q.ListAutopilotLogForDownload(context.Background(), &d.ID)
	if err == nil {
		for _, r := range rows {
			if r.Area == AreaImports && r.Action == ActRetried {
				h.Tried = append(h.Tried, r.Reason)
			}
		}
	}
	return h
}

// Healing says whether a held-up import is waiting for its next try: it
// isn't in Needs you while it is.
func Healing(q downloads.QueueItem) bool { return q.Heal != nil && q.Heal.NextAt > 0 }

// fallbackKey lists the fallback bins used, so housekeeping empties them
// with the usual retention.
const fallbackKey = "autopilot_recycle_fallbacks"

// FallbackBins are the fallback recycle bins used so far.
func (s *Service) FallbackBins(ctx context.Context) []string {
	var bins []string
	if s.Settings != nil {
		_ = s.Settings.LoadJSON(ctx, fallbackKey, &bins)
	}
	return bins
}

// RecycleFallback names a safe recycle bin when the one set can't be
// created (importer.RecycleFallback): "_recycle" beside the library root
// folder the title is in (the same share, so the old file is moved, not
// copied, and outside the library, so no scan reads it). The owner is
// told with a card, and housekeeping empties it like the real one.
func (s *Service) RecycleFallback(ctx context.Context, d dbgen.Download, bin, folder string, err error) string {
	if s.Load(ctx).Imports.Mode != Auto {
		return ""
	}
	roots, rerr := s.DB.Q.ListRootFolders(ctx)
	if rerr != nil {
		return ""
	}
	f := filepath.Clean(filepath.FromSlash(folder))
	for _, r := range roots {
		root := filepath.Clean(filepath.FromSlash(r.Path))
		if rel, rerr := filepath.Rel(root, f); rerr == nil && rel != "." && !strings.HasPrefix(rel, "..") {
			parent := filepath.Dir(root)
			if parent == root || filepath.Dir(parent) == parent {
				return "" // the root is a whole drive or share: nowhere safe beside it
			}
			alt := filepath.ToSlash(filepath.Join(parent, "_recycle"))
			if strings.EqualFold(alt, strings.TrimRight(filepath.ToSlash(bin), "/")) {
				return ""
			}
			if bins := s.FallbackBins(ctx); !containsFold(bins, alt) && s.Settings != nil {
				_ = s.Settings.SaveJSON(ctx, fallbackKey, append(bins, alt))
			}
			s.raise(ctx, Card{Key: "recycle:" + alt, Area: AreaImports, Title: "The recycle bin can't be created",
				Detail: fmt.Sprintf("%s couldn't be made (%v), so replaced files went to %s instead and the import went ahead.",
					bin, err, alt),
				NextStep: "Fix the recycle bin in Files and naming (a NAS share often refuses a folder name starting with a dot), or keep using this one.",
				Href:     "/settings/media#recycle-bin",
				Tried:    []string{"Created " + alt + " beside the library folder, and used it for this import"},
				Choices:  []Choice{{Action: "open", Label: "Open Files and naming", Primary: true}, {Action: "ok", Label: "Fine, keep it"}}})
			s.note(ctx, Entry{Area: AreaImports, ItemKind: d.ItemKind, ItemID: d.ItemID, DownloadID: idp(d.ID), Title: s.titleOf(ctx, d),
				Action: ActHealed, Reason: "The recycle bin couldn't be created, so " + alt + " was used instead.", Detail: bin})
			return alt
		}
	}
	return ""
}

func containsFold(list []string, v string) bool {
	for _, x := range list {
		if strings.EqualFold(x, v) {
			return true
		}
	}
	return false
}

// resolveImport acts on an imports card (the fallback recycle bin's): OK
// closes it; Open is a link.
func (s *Service) resolveImport(ctx context.Context, c Card, action string) {
	if action == "ok" {
		s.drop(ctx, c.Key)
		s.note(ctx, Entry{Area: AreaImports, Title: c.Title, Action: ActResolved, Reason: "You chose to keep using the fallback recycle bin."})
	}
}
