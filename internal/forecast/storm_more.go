package forecast

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/events"
	"github.com/stayarrwhile/stayarrwhile/internal/indexers"
	"github.com/stayarrwhile/stayarrwhile/internal/library"
)

// Phase 9 storm rules (DECISION-ENGINE §10, the last three rows).
const (
	RuleDiskFloor    = "disk_floor"   // a root folder would drop below the free-space floor
	RuleIndexerGap   = "indexer_gap"  // nothing can search for a lane with releases due
	RuleAvailability = "availability" // a film with only a cinema date waits on a 90-day estimate
)

// Typical sizes when a library has no files of a kind yet.
const (
	defaultFilmBytes    = 8 << 30
	defaultEpisodeBytes = 1536 << 20
	defaultAlbumBytes   = 450 << 20
)

var laneOf = map[string]string{"episode": "series", "film": "films", "album": "music"}
var laneWord = map[string]string{"series": "series", "films": "films", "music": "music"}

// catWord names a lane's indexer categories ("TV categories").
var catWord = map[string]string{"series": "TV", "films": "film", "music": "music"}

func (s *Service) day(ms int64) string {
	return time.UnixMilli(ms).In(s.zone()).Format("Mon 2 Jan")
}

func gb(b int64) string {
	switch {
	case b >= 1<<40:
		return fmt.Sprintf("%.1f TB", float64(b)/(1<<40))
	case b >= 10<<30:
		return fmt.Sprintf("%.0f GB", float64(b)/(1<<30))
	case b >= 1<<30:
		return fmt.Sprintf("%.1f GB", float64(b)/(1<<30))
	default:
		return fmt.Sprintf("%.0f MB", float64(b)/(1<<20))
	}
}

// due lists the releases in the horizon that still need grabbing.
func (s *Service) due(ctx context.Context, now time.Time) ([]Item, error) {
	items, err := s.Items(ctx, now, now.Add(Horizon))
	if err != nil {
		return nil, err
	}
	out := items[:0]
	for _, it := range items {
		if it.State == "ondisk" || it.State == "downloading" || it.State == "unmonitored" {
			continue
		}
		out = append(out, it)
	}
	return out, nil
}

// ruleDiskFloor projects each root folder's free space over the horizon:
// what's free now, minus a typical size for every monitored release due in
// it. Where that drops below the free-space floor, grabs would start being
// refused, so the owner hears about it first.
func (s *Service) ruleDiskFloor(ctx context.Context, now time.Time, items []Item) ([]found, error) {
	if s.FreeSpace == nil || s.Settings == nil {
		return nil, nil
	}
	mm, err := s.Settings.MediaManagement(ctx)
	if err != nil || mm.FreeSpaceFloorGB <= 0 {
		return nil, err
	}
	floor := int64(mm.FreeSpaceFloorGB) << 30
	roots, err := s.DB.Q.ListRootFolders(ctx)
	if err != nil {
		return nil, err
	}
	rootPath := map[int64]dbgen.RootFolder{}
	for _, r := range roots {
		rootPath[r.ID] = r
	}
	size := map[string]int64{"film": defaultFilmBytes, "episode": defaultEpisodeBytes, "album": defaultAlbumBytes}
	for _, k := range []string{"film", "episode"} {
		if avg, err := s.DB.Q.AverageMediaFileSize(ctx, k); err == nil && avg > 0 {
			size[k] = avg
		}
	}
	// Which root folder each release lands in.
	type need struct {
		at    int64
		bytes int64
		title string
	}
	byRoot := map[int64][]need{}
	seriesRoot, artistRoot := map[int64]int64{}, map[int64]int64{}
	for _, it := range items {
		var root int64
		switch it.Kind {
		case "film":
			if f, err := s.DB.Q.GetFilm(ctx, it.ItemID); err == nil && f.RootFolderID != nil {
				root = *f.RootFolderID
			}
		case "episode":
			r, ok := seriesRoot[it.ItemID]
			if !ok {
				if sr, err := s.DB.Q.GetSeries(ctx, it.ItemID); err == nil && sr.RootFolderID != nil {
					r = *sr.RootFolderID
				}
				seriesRoot[it.ItemID] = r
			}
			root = r
		case "album":
			if al, err := s.DB.Q.GetAlbum(ctx, it.ItemID); err == nil {
				r, ok := artistRoot[al.ArtistID]
				if !ok {
					if ar, err := s.DB.Q.GetArtist(ctx, al.ArtistID); err == nil && ar.RootFolderID != nil {
						r = *ar.RootFolderID
					}
					artistRoot[al.ArtistID] = r
				}
				root = r
			}
		}
		if root == 0 {
			continue
		}
		byRoot[root] = append(byRoot[root], need{at: it.At, bytes: size[it.Kind], title: it.Title})
	}
	var out []found
	ids := make([]int64, 0, len(byRoot))
	for id := range byRoot {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	for _, id := range ids {
		rf, ok := rootPath[id]
		if !ok {
			continue
		}
		free, err := s.FreeSpace(rf.Path)
		if err != nil || free <= 0 {
			continue
		}
		needs := byRoot[id]
		sort.Slice(needs, func(i, j int) bool { return needs[i].at < needs[j].at })
		var total, crossAt int64
		left := free
		for _, n := range needs {
			total += n.bytes
			left -= n.bytes
			if crossAt == 0 && left < floor {
				crossAt = n.at
			}
		}
		if crossAt == 0 {
			continue
		}
		when := max(crossAt, now.UnixMilli())
		href := "/films?sort=size"
		switch rf.Kind {
		case "tv":
			href = "/series"
		case "music":
			href = "/music"
		}
		c := card{
			When:  s.day(when) + " · " + rf.Path,
			Title: rf.Path + " may run out of room",
			Body: fmt.Sprintf("%s is free now. The %d followed releases due in the next two weeks need about %s, which takes it below the %d GB floor around %s. Below the floor, grabs for this folder are refused.",
				gb(free), len(needs), gb(total), mm.FreeSpaceFloorGB, s.day(when)),
			Facts: []Fact{
				{"free now", gb(free)},
				{"due in 14 days", fmt.Sprintf("%d releases · about %s", len(needs), gb(total))},
				{"floor", fmt.Sprintf("%d GB · Settings · Media management", mm.FreeSpaceFloorGB)},
				{"if unchanged", "grabs are refused from " + s.day(when)},
			},
			Primary:    Fix{Label: "Review large files", Done: "", Link: href},
			Secondary:  Fix{Label: "Keep as it is", Done: "Kept as it is: grabs stop when " + rf.Path + " reaches the floor."},
			Href:       href,
			Short:      "disk below floor",
			FixedShort: "disk reviewed",
		}
		out = append(out, found{key: fmt.Sprintf("%s:root:%d", RuleDiskFloor, id), rule: RuleDiskFloor, kind: "root", id: id, due: when, card: c})
	}
	return out, nil
}

// usable reports whether ix can search at the moment at (ms), and if not,
// why, in a few words. What searches it is indexers.Answering's one rule
// (item 165: one with a failure or two is still searched; it rests only
// after three), with the clock added: a rest or an hourly limit still
// running at that moment keeps it out, one over by then doesn't.
func usable(ix indexers.Indexer, at int64, hhmm func(int64) string) (bool, string) {
	if !ix.Enabled || !ix.EnableSearch {
		return false, "switched off"
	}
	st := ix.Status
	switch {
	case st.State == indexers.StateBackoff && st.DisabledUntil > at:
		if st.Reason == indexers.ReasonRateLimited {
			return false, "resting until " + hhmm(st.DisabledUntil) + " (it asked to slow down)"
		}
		return false, "resting until " + hhmm(st.DisabledUntil)
	case st.State == indexers.StateLimited && st.LimitResetAt > at:
		return false, "at its hourly limit until " + hhmm(st.LimitResetAt)
	case st.State == indexers.StateBackoff, st.State == indexers.StateLimited:
		return true, "" // back by then
	case st.State == indexers.StateNeedsYou:
		return false, "needs you to sign in"
	case !indexers.Answering(st.State, st.Reason):
		return false, "not answering"
	}
	return true, ""
}

func carries(ix indexers.Indexer, lane string) bool {
	switch lane {
	case "series":
		return len(ix.TVCategories) > 0
	case "music":
		return len(ix.MusicCategories) > 0
	}
	return len(ix.Categories) > 0
}

// ruleIndexerGap warns when a lane has releases due and not one indexer
// that carries its categories can search when the first one arrives.
func (s *Service) ruleIndexerGap(ctx context.Context, items []Item) ([]found, error) {
	if s.Indexers == nil {
		return nil, nil
	}
	ixs, err := s.Indexers.List(ctx)
	if err != nil {
		return nil, err
	}
	first := map[string]Item{}
	count := map[string]int{}
	for _, it := range items {
		lane := laneOf[it.Kind]
		if lane == "" {
			continue
		}
		count[lane]++
		if _, ok := first[lane]; !ok {
			first[lane] = it
		}
	}
	hhmm := func(ms int64) string { return time.UnixMilli(ms).In(s.zone()).Format("15:04") }
	var out []found
	for _, lane := range []string{"series", "films", "music"} {
		it, ok := first[lane]
		if !ok {
			continue
		}
		var why []string
		any := false
		for _, ix := range ixs {
			if !carries(ix, lane) {
				continue
			}
			ok, reason := usable(ix, it.At, hhmm)
			if ok {
				any = true
				break
			}
			why = append(why, ix.Name+" ("+reason+")")
		}
		if any {
			continue
		}
		what := it.Title
		if it.Subtitle != "" && it.Kind == "episode" {
			what += " " + strings.SplitN(it.Subtitle, " · ", 2)[0]
		}
		body := fmt.Sprintf("%s is due %s, but no indexer that carries %s can search for it", what, s.day(it.At), laneWord[lane])
		facts := []Fact{{"due", fmt.Sprintf("%d release%s in the next 14 days", count[lane], map[bool]string{true: "", false: "s"}[count[lane] == 1])}}
		if len(why) == 0 {
			body += ": none is set up with " + catWord[lane] + " categories."
			facts = append(facts, Fact{"indexers", "none set up with " + catWord[lane] + " categories"})
		} else {
			body += ": " + strings.Join(why, ", ") + "."
			facts = append(facts, Fact{"indexers", strings.Join(why, " · ")})
		}
		facts = append(facts, Fact{"if unchanged", "nothing in " + laneWord[lane] + " is grabbed until one is back"})
		c := card{
			When:       s.day(it.At) + " · " + laneWord[lane],
			Title:      "No indexer can search for " + laneWord[lane],
			Body:       body,
			Facts:      facts,
			Primary:    Fix{Label: "Open indexers", Link: "/indexers"},
			Secondary:  Fix{Label: "Keep as it is", Done: "Kept as it is: the warning clears when an indexer for " + laneWord[lane] + " is back."},
			Href:       "/indexers",
			Short:      "no indexer",
			FixedShort: "indexers reviewed",
		}
		out = append(out, found{key: RuleIndexerGap + ":" + lane, rule: RuleIndexerGap, kind: "lane", id: 0, due: it.At, card: c})
	}
	return out, nil
}

// ruleAvailability finds monitored films with a cinema date but no digital
// or Blu-ray date: with "released" availability they wait on an estimate
// (90 days after cinemas) that may be far off.
func (s *Service) ruleAvailability(ctx context.Context, now time.Time) ([]found, error) {
	from := now.AddDate(0, 0, -120).In(s.zone()).Format("2006-01-02")
	to := now.Add(Horizon).In(s.zone()).Format("2006-01-02")
	films, err := s.DB.Q.ListFilmsAwaitingHomeRelease(ctx, dbgen.ListFilmsAwaitingHomeReleaseParams{From: from, To: to})
	if err != nil {
		return nil, err
	}
	var out []found
	for _, f := range films {
		cinema, err := time.ParseInLocation("2006-01-02", f.CinemaRelease, s.zone())
		if err != nil {
			continue
		}
		est := library.AvailableAt("released", f.TmdbStatus, f.CinemaRelease, "", "")
		if est == 0 || est <= now.UnixMilli() {
			continue // already counts as released
		}
		inCinemas := "is in cinemas from " + s.day(cinema.UnixMilli())
		if cinema.After(now) {
			inCinemas = "reaches cinemas on " + s.day(cinema.UnixMilli())
		}
		c := card{
			When:  s.day(est) + " · estimated release",
			Title: f.Title,
			Body: fmt.Sprintf("%s %s but has no digital or Blu-ray date yet. With “released” availability it waits until %s, 90 days after cinemas, which is only an estimate.",
				f.Title, inCinemas, s.day(est)),
			Facts: []Fact{
				{"availability", "released · no home release date"},
				{"cinema", s.day(cinema.UnixMilli())},
				{"if unchanged", "searched from " + s.day(est) + ", or sooner if TMDB lists a date"},
			},
			Primary: Fix{Label: "Search from the cinema release",
				Done: f.Title + " is searched from its cinema date; releases its profile doesn't allow, such as cinema recordings, are still turned down."},
			Secondary:  Fix{Label: "Wait for a release date", Done: "Kept as it is: " + f.Title + " waits for a digital or Blu-ray date."},
			Href:       "/films/" + strconv.FormatInt(f.ID, 10),
			Short:      "no release date",
			FixedShort: "searching from cinemas",
		}
		out = append(out, found{key: fmt.Sprintf("%s:film:%d", RuleAvailability, f.ID), rule: RuleAvailability, kind: "film", id: f.ID, due: est, card: c})
	}
	return out, nil
}

// ErrBadSnooze means a snooze length the API doesn't offer.
var ErrBadSnooze = fmt.Errorf("snooze for 1, 3 or 7 days")

// Dismiss puts a warning away until its problem clears.
func (s *Service) Dismiss(ctx context.Context, id int64) (Warning, error) {
	return s.putAway(ctx, id, 0)
}

// Snooze puts a warning away for days; it opens again then if the problem
// is still there.
func (s *Service) Snooze(ctx context.Context, id int64, days int) (Warning, error) {
	if days != 1 && days != 3 && days != 7 {
		return Warning{}, ErrBadSnooze
	}
	return s.putAway(ctx, id, days)
}

func (s *Service) putAway(ctx context.Context, id int64, days int) (Warning, error) {
	r, err := s.DB.Q.GetStormWarning(ctx, id)
	if err != nil {
		return Warning{}, library.ErrNotFound
	}
	if r.Status != "open" {
		return toWarning(r), ErrNotOpen
	}
	now := s.Clock.Now()
	choice, until := "dismiss", int64(0)
	if days > 0 {
		choice = "snooze"
		until = now.AddDate(0, 0, days).UnixMilli()
	}
	uj, _ := json.Marshal(undo{Choice: choice})
	if err := s.DB.Q.SnoozeStormWarning(ctx, dbgen.SnoozeStormWarningParams{ID: id, UndoJson: string(uj), SnoozedUntil: until, Now: now.UnixMilli()}); err != nil {
		return toWarning(r), fmt.Errorf("put the warning away: %w", err)
	}
	s.Log.Info("storm warning put away", "warning_id", id, "rule", r.Rule, "choice", choice, "days", days)
	r, _ = s.DB.Q.GetStormWarning(ctx, id)
	return toWarning(r), nil
}

// wakeSnoozed opens snoozed warnings whose time is up, and says so for
// those a rule still produces (seen); the others are cleared by Evaluate.
func (s *Service) wakeSnoozed(ctx context.Context, now time.Time, seen map[string]bool) {
	rows, err := s.DB.Q.WakeSnoozedStormWarnings(ctx, now.UnixMilli())
	if err != nil {
		s.Log.Warn("wake snoozed storm warnings", "err", err)
		return
	}
	for _, r := range rows {
		if !seen[r.Key] {
			continue
		}
		s.Log.Info("storm warning back from snooze", "warning_id", r.ID, "rule", r.Rule)
		s.Bus.Publish(EventStorm, events.Admins, toWarning(r))
	}
}
