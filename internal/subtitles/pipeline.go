package subtitles

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/events"
	"github.com/stayarrwhile/stayarrwhile/internal/jobs"
)

// Search results recorded per wanted subtitle.
const (
	ResultFound      = "found"
	ResultNone       = "none"
	ResultBelow      = "below_minimum"
	ResultQuota      = "quota"
	ResultFailed     = "failed"
	ResultNoProvider = "no_provider"
	// ResultRefused: the provider refused the search (the key, the domain).
	// ResultStopped: refused twice in a row with the same words, so it is
	// no longer searched on a schedule until the owner says Try again
	// (v0.4.0, item 68).
	ResultRefused = "refused"
	ResultStopped = "stopped"
	// ResultCantPlace: a subtitle was fetched but couldn't be put beside
	// the video (the folder, the recycle bin, the database). Tried again a
	// day later, not on every run (field notes item 129, R5-1).
	ResultCantPlace = "cant_place"
	// ResultUpgradeNone: an upgrade check found nothing better. It spaces
	// the next check a day from this one (item 129, R5-3); it says nothing
	// about a subtitle that goes missing later.
	ResultUpgradeNone = "upgrade_none"
	// ResultNoForced: a search found no forced subtitle at all, so the file
	// most likely has no foreign parts: none is needed, it isn't counted as
	// wanted, and it's checked once more after the upgrade days; then it's
	// ResultNoForcedDone and left (field notes item 115).
	ResultNoForced     = "no_forced"
	ResultNoForcedDone = "no_forced_done"
)

// placeError is a failure to put a good subtitle in place: not the
// candidate's fault, so the next candidate would fail the same way.
type placeError struct{ err error }

func (e *placeError) Error() string { return e.err.Error() }
func (e *placeError) Unwrap() error { return e.err }

// errVideoGone: the video was replaced (an upgrade imported) or removed
// while its subtitle was synced, so nothing is put in place for it; the new
// file has a search of its own (field notes item 129, R5-6).
var errVideoGone = errors.New("the video was replaced or removed while its subtitle was being prepared")

// Outcome is what processing one file did.
type Outcome struct {
	Downloaded int
	Upgraded   int
	Missing    int // still wanted afterwards
	NoneNeeded int // forced subtitles with nothing to find (item 115)
	Quota      bool
	Failed     []string
}

type processOpts struct {
	upgrade bool // also look for better matches for downloads that weren't exact
	reason  string
	step    func(msg string)
}

// target builds what candidates are scored against.
func (r FileRef) target() Target {
	rel := r.SceneName
	if rel == "" {
		rel = strings.TrimSuffix(filepath.Base(r.Path), filepath.Ext(r.Path))
	}
	t := NewTarget(r.Kind, r.Title, r.Year, r.Season, r.Episode, rel)
	if t.Release.ReleaseGroup == "" && r.ReleaseGroup != "" {
		t.Release.ReleaseGroup = r.ReleaseGroup
	}
	return t
}

func (r FileRef) query(langs []string, forced bool, hiPref, hash string) Query {
	q := Query{Hash: hash, Kind: r.Kind, Title: r.Title, Year: r.Year, TMDbID: r.TMDbID, IMDbID: r.IMDbID, Season: r.Season,
		Episode: r.Episode, Languages: langs, Size: r.Size, Release: r.SceneName, FileName: filepath.Base(r.Path), ForcedOnly: forced}
	switch hiPref {
	case "only":
		q.HI = "only"
	default:
		q.HI = "include"
	}
	return q
}

// eligible filters candidates for want w under profile p.
func eligible(c Candidate, w Want, p Profile, blocked map[string]bool) bool {
	if c.Lang != w.Lang || c.Forced != w.Forced || blocked[c.Provider+"\x00"+c.ID] {
		return false
	}
	if p.HearingImpaired == "only" && !c.HI && !w.Forced {
		return false
	}
	return true
}

// process does everything for one file: refresh what it has, search for
// what's missing (and, with upgrade, for better matches), download, sync
// and place.
func (s *Service) process(ctx context.Context, r FileRef, o processOpts) (Outcome, error) {
	var out Outcome
	unlock, err := s.lockFile(ctx, r.MediaFileID)
	if err != nil {
		return out, err
	}
	defer unlock()
	st, err := s.LoadSettings(ctx)
	if err != nil {
		return out, err
	}
	a := s.ProfileOf(ctx, r)
	rows, err := s.refresh(ctx, r, st)
	if err != nil {
		return out, err
	}
	if a.Profile == nil {
		return out, nil // no subtitles wanted
	}
	p := a.Profile.For(r)
	want := missing(rows, p, st)
	// Upgrades: downloads that weren't an exact match, recent enough.
	type upgradeOf struct {
		row dbgen.SubtitleFile
		w   Want
	}
	var upgrades []upgradeOf
	if o.upgrade && st.UpgradeDays > 0 {
		since := s.now().Add(-time.Duration(st.UpgradeDays) * 24 * time.Hour).UnixMilli()
		for _, row := range rows {
			if row.Source == "download" && row.HashMatch == 0 && row.AddedAt >= since {
				upgrades = append(upgrades, upgradeOf{row, Want{Lang: row.Lang, Forced: row.Forced == 1}})
			}
		}
	}
	if len(want) == 0 && len(upgrades) == 0 {
		return out, nil
	}
	providers := s.live(ctx)
	if len(providers) == 0 {
		res, detail := ResultNoProvider, "No subtitle provider is set up"
		if labels, until, all := s.Resting(ctx); all {
			// Not "none set up": resting after a refused sign-in (item 90).
			res, detail = ResultFailed, fmt.Sprintf("%s is resting after a refused sign-in; searched again from %s", strings.Join(labels, " and "), s.resumeAt(until))
		}
		for _, w := range want {
			s.recordSearch(ctx, r.MediaFileID, w, res, detail, 0)
		}
		out.Missing = len(want)
		return out, nil
	}
	blockedRows, _ := s.DB.Q.ListSubtitleBlocklist(ctx, r.MediaFileID)
	blocked := map[string]bool{}
	for _, b := range blockedRows {
		blocked[b.Provider+"\x00"+b.ProviderID] = true
	}
	for _, row := range rows {
		if row.Source == "download" && row.ProviderID != "" {
			blocked[row.Provider+"\x00"+row.ProviderID] = true // never fetch the same one twice
		}
	}
	hash := ""
	if h, err := MovieHash(r.Path); err == nil {
		hash = h
	}
	target := r.target()

	// One search per forced flag covers every language.
	byForced := map[bool][]Want{}
	for _, w := range want {
		byForced[w.Forced] = append(byForced[w.Forced], w)
	}
	upgradeFor := map[Want]dbgen.SubtitleFile{}
	for _, u := range upgrades {
		if _, dup := upgradeFor[u.w]; !dup {
			upgradeFor[u.w] = u.row
			byForced[u.w.Forced] = append(byForced[u.w.Forced], u.w)
		}
	}
	for _, forced := range []bool{false, true} {
		ws := byForced[forced]
		if len(ws) == 0 {
			continue
		}
		var langs []string
		for _, w := range ws {
			langs = append(langs, w.Lang)
		}
		if o.step != nil {
			o.step(fmt.Sprintf("%s · searching %s", r.Label(), strings.Join(langs, ", ")))
		}
		var cands []Candidate
		searched := 0
		refusal, signIn := "", ""
		for _, lp := range providers {
			cs, err := lp.p.Search(ctx, r.query(langs, forced, p.HearingImpaired, hash))
			if err != nil {
				switch {
				case titleRefused(err):
					s.noteResult(ctx, lp.row.Name, Quota{}, err)
					refusal = err.Error()
				case errors.Is(err, ErrAuth):
					// The account's sign-in, not this title: the provider
					// rests and no title is stopped (item 129, R5-4).
					s.noteResult(ctx, lp.row.Name, Quota{}, err)
					signIn = signInWords(lp.row.Name, err)
				}
				s.Log.Warn("subtitle search failed", "provider", lp.row.Name, "file", r.Label(), "err", err)
				continue
			}
			searched++
			if lp.row.Status == "login" && s.view(ctx, lp.row).Configured {
				// Signed in and searching again after a refusal: the card goes
				// back to OK (field notes item 90).
				s.noteResult(ctx, lp.row.Name, Quota{Remaining: -1}, nil)
				lp.row.Status = "ok"
			}
			for i := range cs {
				if hash == "" {
					cs[i].HashMatch = false
				}
				Score(&cs[i], target)
			}
			cands = append(cands, cs...)
		}
		for _, w := range ws {
			if ctx.Err() != nil {
				return out, ctx.Err()
			}
			old, isUpgrade := upgradeFor[w]
			var pick []Candidate
			best, found := 0, false
			for _, c := range cands {
				// One of the language exists, even when the owner turned it
				// down (blocklisted by Replace): a forced want then isn't
				// "no foreign parts" (item 158 Q-5).
				found = found || (c.Lang == w.Lang && c.Forced == w.Forced)
				if !eligible(c, w, p, blocked) {
					continue
				}
				best = max(best, c.Score)
				if c.Score >= p.MinScore && (!isUpgrade || c.Score > int(old.Score)) {
					pick = append(pick, c)
				}
			}
			Rank(pick, p.HearingImpaired)
			if searched == 0 {
				if !isUpgrade {
					if refusal != "" {
						s.refused(ctx, r, w, refusal)
					} else if signIn != "" {
						s.recordSearch(ctx, r.MediaFileID, w, ResultFailed, signIn, 0)
					} else {
						s.recordSearch(ctx, r.MediaFileID, w, ResultFailed, "The provider search failed; it's tried again later", 0)
					}
					out.Missing++
				}
				continue
			}
			if len(pick) == 0 {
				if isUpgrade {
					s.recordSearch(ctx, r.MediaFileID, w, ResultUpgradeNone, "No better "+LanguageName(w.Lang)+" subtitle found", best)
					continue
				}
				if w.Forced && !found {
					s.noneNeeded(ctx, r, w, st)
					out.NoneNeeded++
					continue
				}
				res, detail := ResultNone, "No "+LanguageName(w.Lang)+" subtitle found yet"
				if best > 0 {
					res, detail = ResultBelow, fmt.Sprintf("The best %s subtitle scores %d; this profile needs %d", LanguageName(w.Lang), best, p.MinScore)
				}
				s.recordSearch(ctx, r.MediaFileID, w, res, detail, best)
				out.Missing++
				continue
			}
			got, quota, err := s.fetchBest(ctx, r, w, st, pick, providers, isUpgrade, old, o)
			var pe *placeError
			switch {
			case errors.Is(err, errVideoGone):
				s.Log.Info("subtitle not placed: the video was replaced or removed meanwhile", "file", r.Label(), "lang", w.Lang)
				return out, nil
			case errors.Is(err, ErrTitleBusy):
				// Item 156 M-2: its folder is being moved; nothing is
				// recorded, so the next run searches it again.
				s.Log.Info("subtitle not placed: the title's files are being moved", "file", r.Label(), "lang", w.Lang)
				return out, nil
			case DownloadRefused(err):
				// This title's subtitle was refused: the same two strikes
				// as a refused search (item 129, R5-2).
				out.Failed = append(out.Failed, err.Error())
				if !isUpgrade {
					s.refused(ctx, r, w, err.Error())
					out.Missing++
				}
			case errors.As(err, &pe):
				out.Failed = append(out.Failed, err.Error())
				if !isUpgrade {
					s.recordSearch(ctx, r.MediaFileID, w, ResultCantPlace, err.Error()+"; it's tried again tomorrow", best)
					out.Missing++
				}
			case err != nil:
				out.Failed = append(out.Failed, err.Error())
				if !isUpgrade {
					s.recordSearch(ctx, r.MediaFileID, w, ResultFailed, err.Error(), best)
					out.Missing++
				}
			case quota:
				out.Quota = true
				if !isUpgrade {
					s.recordSearch(ctx, r.MediaFileID, w, ResultQuota, "Waiting for the provider's download quota to reset", best)
					out.Missing++
				}
			case got && isUpgrade:
				out.Upgraded++
			case got:
				out.Downloaded++
			}
		}
	}
	return out, nil
}

// noneNeeded records that no forced subtitle exists for r: no foreign
// parts, it seems. The second time in a row it's final (item 115).
func (s *Service) noneNeeded(ctx context.Context, r FileRef, w Want, st Settings) {
	result, detail := ResultNoForced, "No foreign parts found: there's no forced "+LanguageName(w.Lang)+" subtitle for it"
	if st.UpgradeDays > 0 {
		detail += fmt.Sprintf("; checked once more in %d days", st.UpgradeDays)
	}
	last, err := s.DB.Q.GetSubtitleSearch(ctx, dbgen.GetSubtitleSearchParams{MediaFileID: r.MediaFileID, Lang: w.Lang, Forced: b2i(w.Forced)})
	if st.UpgradeDays == 0 || (err == nil && (last.Result == ResultNoForced || last.Result == ResultNoForcedDone)) {
		result, detail = ResultNoForcedDone, "No foreign parts found: there's no forced "+LanguageName(w.Lang)+" subtitle for it"
	}
	s.recordSearch(ctx, r.MediaFileID, w, result, detail, 0)
}

// signInWords says a provider's sign-in was refused, with the next step.
func signInWords(name string, err error) string {
	return fmt.Sprintf("%s: %s. Check the account under Settings · Connections; it's tried again once it signs in", ProviderLabels[name], err.Error())
}

// refused records a refused search. The same refusal twice in a row is
// handed to the autopilot (Refused), and the search stops until the owner
// says Try again (v0.4.0, item 68).
func (s *Service) refused(ctx context.Context, r FileRef, w Want, detail string) {
	result := ResultRefused
	last, err := s.DB.Q.GetSubtitleSearch(ctx, dbgen.GetSubtitleSearchParams{MediaFileID: r.MediaFileID, Lang: w.Lang, Forced: b2i(w.Forced)})
	if err == nil && (last.Result == ResultRefused || last.Result == ResultStopped) && last.Detail == detail &&
		s.Refused != nil && s.Refused(ctx, r, w.Lang, detail) {
		result = ResultStopped
		s.Log.Warn("subtitle search refused twice in a row; stopped until you try again", "file", r.Label(), "lang", w.Lang, "err", detail)
	}
	s.recordSearch(ctx, r.MediaFileID, w, result, detail, 0)
}

// ResumeRefused puts every search stopped after repeated refusals back on
// the schedule and queues the missing-subtitle search now (the autopilot
// card's Try again). It returns how many there were.
func (s *Service) ResumeRefused(ctx context.Context) (int64, error) {
	n, err := s.DB.Q.ResumeStoppedSubtitleSearches(ctx)
	if err != nil {
		return 0, fmt.Errorf("resume the stopped subtitle searches: %w", err)
	}
	if s.Jobs != nil {
		if _, _, err := s.Jobs.Enqueue(ctx, JobMissing, nil, jobs.EnqueueOptions{Trigger: jobs.TriggerManual}); err != nil {
			return n, fmt.Errorf("queue the subtitle search: %w", err)
		}
	}
	return n, nil
}

func (s *Service) recordSearch(ctx context.Context, id int64, w Want, result, detail string, best int) {
	_ = s.DB.Q.RecordSubtitleSearch(ctx, dbgen.RecordSubtitleSearchParams{MediaFileID: id, Lang: w.Lang, Forced: b2i(w.Forced),
		Now: s.now().UnixMilli(), Result: result, Detail: detail, BestScore: int64(best)})
}

// fetchBest downloads the first usable candidate in pick. It reports
// quota=true when every provider holding a candidate is out of downloads.
func (s *Service) fetchBest(ctx context.Context, r FileRef, w Want, st Settings, pick []Candidate,
	providers []*liveProvider, isUpgrade bool, old dbgen.SubtitleFile, o processOpts) (got, quota bool, err error) {
	byName := map[string]*liveProvider{}
	for _, lp := range providers {
		byName[lp.row.Name] = lp
	}
	var lastErr error
	quotaHit := false
	for _, c := range pick {
		lp := byName[c.Provider]
		if lp == nil || lp.signedOut {
			continue
		}
		if !lp.quotaUntil.IsZero() && s.now().Before(lp.quotaUntil) {
			quotaHit = true
			continue
		}
		if o.step != nil {
			o.step(fmt.Sprintf("%s · fetching %s", r.Label(), w.Lang))
		}
		_, err := s.downloadAndPlace(ctx, r, lp, c, w, st, isUpgrade, old, o)
		var qe *QuotaError
		switch {
		case errors.As(err, &qe):
			lp.quotaUntil = qe.ResetAt
			if lp.quotaUntil.IsZero() {
				lp.quotaUntil = s.now().Add(24 * time.Hour)
			}
			quotaHit = true
			continue
		case errors.Is(err, ErrNotSubtitle):
			if err := s.DB.Q.BlockSubtitle(ctx, dbgen.BlockSubtitleParams{MediaFileID: r.MediaFileID, Provider: c.Provider, ProviderID: c.ID,
				Reason: "not a readable subtitle", Now: s.now().UnixMilli()}); err != nil {
				// Item 172: unblocked, it may be downloaded again, spending quota.
				s.Log.Warn("an unreadable subtitle wasn't blocked; it may be tried again", "provider", c.Provider, "id", c.ID, "err", err)
			}
			lastErr = err
			continue
		case errors.As(err, new(*placeError)), DownloadRefused(err):
			// The next candidate would fail the same way: one quota
			// download and one sync, not one per candidate (item 129, R5-1),
			// and a refused download isn't tried on the next (R5-2).
			return false, false, err
		case errors.Is(err, ErrAuth):
			// The account's sign-in: this provider's other candidates
			// would be refused too.
			lp.signedOut = true
			lastErr = errors.New(signInWords(lp.row.Name, err))
			continue
		case err != nil:
			lastErr = err
			continue
		}
		return true, false, nil
	}
	if lastErr != nil {
		return false, false, lastErr
	}
	return false, quotaHit, nil
}

// downloadAndPlace fetches c, syncs it and puts it next to the video.
func (s *Service) downloadAndPlace(ctx context.Context, r FileRef, lp *liveProvider, c Candidate, w Want, st Settings,
	isUpgrade bool, old dbgen.SubtitleFile, o processOpts) (dbgen.SubtitleFile, error) {
	body, q, err := lp.p.Download(ctx, c)
	if !DownloadRefused(err) { // one title's refusal doesn't rest the provider (R5-2)
		s.noteResult(ctx, lp.row.Name, q, err)
	}
	if err != nil {
		return dbgen.SubtitleFile{}, err
	}
	_ = s.DB.Q.CountSubtitleProviderDownload(ctx, lp.row.Name)
	if q.Remaining == 0 {
		lp.quotaUntil = q.ResetAt
		if lp.quotaUntil.IsZero() {
			lp.quotaUntil = s.now().Add(24 * time.Hour)
		}
	}
	var replaces dbgen.SubtitleFile
	if isUpgrade {
		replaces = old
	}
	row, err := s.place(ctx, r, body, c, w, st, o, replaces)
	if err != nil {
		if errors.Is(err, ErrNotSubtitle) {
			return row, err // the candidate's own fault
		}
		return row, &placeError{err}
	}
	_ = s.DB.Q.ClearSubtitleSearch(ctx, dbgen.ClearSubtitleSearchParams{MediaFileID: r.MediaFileID, Lang: w.Lang, Forced: b2i(w.Forced)})
	s.history(ctx, r, row, isUpgrade, old)
	return row, nil
}

func (s *Service) recycle(ctx context.Context, r FileRef, path string) error {
	if s.Recycle == nil {
		return errors.New("no recycle bin")
	}
	folder := r.ItemFolder
	if folder == "" {
		folder = filepath.Dir(path)
	}
	_, err := s.Recycle(ctx, folder, path)
	return err
}

// place writes the subtitle beside the video: UTF-8, synced when the sync
// is on (a failed sync keeps the unsynced text and says why), never
// overwriting (whatever was there goes to the recycle bin first).
//
// The writing is done in the title's turn (item 156 M-2), with the one
// it replaces (an upgrade, or a different variant for the same want) sent
// to the recycle bin in the same turn: ErrTitleBusy when it didn't come.
func (s *Service) place(ctx context.Context, r FileRef, body []byte, c Candidate, w Want, st Settings, o processOpts,
	replaces dbgen.SubtitleFile) (dbgen.SubtitleFile, error) {
	cues, err := ParseSRT(body)
	if err != nil {
		return dbgen.SubtitleFile{}, err
	}
	dir, err := s.workDir()
	if err != nil {
		return dbgen.SubtitleFile{}, err
	}
	stamp := strconv.FormatInt(time.Now().UnixNano(), 36)
	raw := filepath.Join(dir, "stayarr-sub-"+stamp+".srt")
	synced := filepath.Join(dir, "stayarr-sub-"+stamp+".synced.srt")
	defer func() { _ = os.Remove(raw); _ = os.Remove(synced) }()
	if err := os.WriteFile(raw, FormatSRT(cues), 0o600); err != nil {
		return dbgen.SubtitleFile{}, fmt.Errorf("write the subtitle: %w", err)
	}
	final, syncState, offset, problem := raw, "skipped", time.Duration(0), ""
	if st.Sync {
		if o.step != nil {
			o.step(fmt.Sprintf("%s · syncing %s to the audio", r.Label(), w.Lang))
		}
		syncState, offset, problem = s.runSync(ctx, r, w.Lang, raw, synced, cues, st)
		if syncState == "synced" {
			final = synced
		}
	} else {
		problem = ""
	}
	unlock, err := s.titleTurn(ctx, r)
	if err != nil {
		return dbgen.SubtitleFile{}, err
	}
	defer unlock()
	if !s.stillThere(ctx, r) {
		return dbgen.SubtitleFile{}, errVideoGone
	}
	dest := SidecarPath(r.Path, w.Lang, w.Forced, c.HI, ".srt")
	if _, err := os.Lstat(dest); err == nil {
		if err := s.recycle(ctx, r, dest); err != nil {
			return dbgen.SubtitleFile{}, fmt.Errorf("couldn't move the old %s aside (StayArrwhile never overwrites): %w", filepath.Base(dest), err)
		}
	}
	if err := copyNew(final, dest); err != nil {
		return dbgen.SubtitleFile{}, fmt.Errorf("put the subtitle in place: %w", err)
	}
	// Any row already recorded for that path is this one now.
	rows, _ := s.DB.Q.ListSubtitleFiles(ctx, r.MediaFileID)
	for _, row := range rows {
		if row.Path != "" && filepath.Clean(filepath.FromSlash(row.Path)) == filepath.Clean(dest) && row.Source != "download" {
			if err := s.DB.Q.DeleteSubtitleFile(ctx, row.ID); err != nil {
				s.Log.Warn("an older record of the subtitle's path wasn't removed; it shows beside the new one", "path", dest, "err", err)
			}
		}
	}
	row, err := s.DB.Q.UpsertSubtitleFile(ctx, dbgen.UpsertSubtitleFileParams{MediaFileID: r.MediaFileID, Lang: w.Lang,
		Forced: b2i(w.Forced), Hi: b2i(c.HI), Source: "download", Path: filepath.ToSlash(dest), StreamIndex: -1, Codec: "srt",
		Provider: c.Provider, ProviderID: c.ID, ReleaseName: c.Release, Score: int64(c.Score), HashMatch: b2i(c.HashMatch),
		Sync: syncState, OffsetMs: offset.Milliseconds(), Problem: problem, Now: s.now().UnixMilli()})
	if err != nil {
		return row, fmt.Errorf("record the subtitle: %w", err)
	}
	if replaces.ID != 0 && replaces.ID != row.ID {
		if replaces.Path != "" && filepath.Clean(filepath.FromSlash(replaces.Path)) != filepath.Clean(dest) {
			if err := s.recycle(ctx, r, filepath.FromSlash(replaces.Path)); err != nil {
				s.Log.Warn("couldn't recycle the subtitle it replaces", "path", replaces.Path, "err", err)
			}
		}
		if err := s.DB.Q.DeleteSubtitleFile(ctx, replaces.ID); err != nil {
			// Its file is in the recycle bin: the next refresh drops the row.
			s.Log.Warn("the replaced subtitle's record wasn't removed; the next refresh does", "path", replaces.Path, "err", err)
		}
	}
	kind, id := r.itemKind()
	data := map[string]any{"itemKind": kind, "itemId": id, "mediaFileId": r.MediaFileID, "title": r.Label(), "lang": w.Lang,
		"forced": w.Forced, "hi": c.HI, "provider": c.Provider, "score": c.Score, "sync": syncState, "offsetMs": offset.Milliseconds(),
		"path": filepath.ToSlash(dest)}
	if syncState == "failed" {
		data["problem"] = problem
		s.Log.Warn("subtitle kept unsynced", "file", r.Label(), "lang", w.Lang, "problem", problem)
		s.Bus.Publish(EventFailed, events.Admins, data)
	} else {
		if problem != "" {
			s.Log.Warn("subtitle synced with a large shift; it's in Needs you for a look", "file", r.Label(), "lang", w.Lang,
				"offset_ms", offset.Milliseconds())
		}
		s.Log.Info("subtitle downloaded", "file", r.Label(), "lang", w.Lang, "provider", c.Provider, "score", c.Score,
			"sync", syncState, "offset_ms", offset.Milliseconds())
		s.Bus.Publish(EventDone, events.Admins, data)
	}
	return row, nil
}

// stillThere reports whether r's video is still the library's file, at
// the same path (SQLite can give a replacing file the old id) and on disk.
func (s *Service) stillThere(ctx context.Context, r FileRef) bool {
	mf, err := s.DB.Q.GetMediaFile(ctx, r.MediaFileID)
	if err != nil || filepath.Clean(filepath.FromSlash(mf.Path)) != filepath.Clean(r.Path) {
		return false
	}
	_, err = os.Stat(r.Path)
	return err == nil
}

// workDir is the local folder for work files, made if needed.
func (s *Service) workDir() (string, error) {
	dir := s.WorkDir
	if dir == "" {
		dir = filepath.Join(os.TempDir(), "stayarrwhile-subtitles")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("make the subtitle work folder: %w", err)
	}
	return dir, nil
}

// copyNew copies a finished work file to dest, a path nothing is at (what
// was there went to the recycle bin first): the library only ever gets
// the finished sidecar, and nothing there is deleted afterwards. The work
// file is on another disk, so this is a copy, not a rename.
func copyNew(src, dest string) error {
	b, err := os.ReadFile(src) //nolint:gosec // our own work file
	if err != nil {
		return err
	}
	f, err := os.OpenFile(dest, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644) //nolint:gosec // media servers must read subtitles
	if err != nil {
		return err
	}
	if _, err := f.Write(b); err != nil {
		_ = f.Close()
		_ = os.Remove(dest)
		return err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(dest)
		return err
	}
	return nil
}

// runSync aligns raw to the video into out. It returns the sync state, the
// median offset applied and, when it failed, why in plain words.
func (s *Service) runSync(ctx context.Context, r FileRef, lang, raw, out string, before []Cue, st Settings) (string, time.Duration, string) {
	if s.Syncer == nil {
		return "skipped", 0, ""
	}
	if _, err := s.Syncer.Version(ctx); err != nil {
		return "skipped", 0, "alass isn't installed, so the subtitle wasn't synced"
	}
	if err := s.gated(ctx, r, lang, func() error { return s.Syncer.Sync(ctx, r.Path, raw, out) }); err != nil {
		return "failed", 0, err.Error()
	}
	b, err := os.ReadFile(out) //nolint:gosec // our own temp file
	if err != nil {
		return "failed", 0, "the sync tool's output couldn't be read"
	}
	after, err := ParseSRT(b)
	if err != nil {
		return "failed", 0, "the sync tool wrote a subtitle StayArrwhile can't read"
	}
	offset := MedianOffset(before, after)
	if st.OffsetCheck && math.Abs(offset.Seconds()) > float64(st.MaxOffsetS) {
		return "failed", 0, fmt.Sprintf("The sync moved it by %s, more than the %d s the offset check allows, so the unsynced file was kept",
			FormatOffset(offset), st.MaxOffsetS)
	}
	if math.Abs(offset.Seconds()) > largeShift.Seconds() {
		// Kept synced, but put in Needs you for a look, whatever the
		// offset check says (field notes item 115).
		return "synced", offset, fmt.Sprintf("The sync moved it by %s. A shift that large usually means it was made for a different cut, "+
			"so check that it plays in step", FormatOffset(offset))
	}
	return "synced", offset, ""
}

// largeShift is a sync shift that gets a look: more than a minute usually
// means the subtitle was made for a different cut.
const largeShift = time.Minute

// FormatOffset is "−0.42 s" or "+3 min 12 s".
func FormatOffset(d time.Duration) string {
	sign := "+"
	if d < 0 {
		sign, d = "−", -d
	}
	if d >= time.Minute {
		return fmt.Sprintf("%s%d min %d s", sign, int(d.Minutes()), int(d.Seconds())%60)
	}
	return fmt.Sprintf("%s%.2f s", sign, d.Seconds())
}

// --- jobs ---

type searchArgs struct {
	MediaFileIDs []int64 `json:"mediaFileIds"`
	Reason       string  `json:"reason"`
}

func (s *Service) jobSearch(ctx context.Context, run *jobs.Run) error {
	var a searchArgs
	if err := run.Args(&a); err != nil {
		return err
	}
	var notes []string
	total := Outcome{}
	skipped := map[string]int{}
	for i, id := range a.MediaFileIDs {
		r, err := s.Ref(ctx, id)
		var skip *SkipError
		if errors.As(err, &skip) {
			// Counted into one plain line, never a raw database error (item 91).
			skipped[skip.Reason]++
			s.Log.Debug("subtitle search skipped a file", "media_file_id", id, "why", skip.Error())
			continue
		}
		if err != nil {
			notes = append(notes, err.Error())
			continue
		}
		step := func(msg string) {
			s.setActive(id, msg)
			run.Progress(ctx, (float64(i)+0.5)/float64(len(a.MediaFileIDs)), msg)
		}
		step(r.Label() + " · checking what it has")
		res, err := s.process(ctx, r, processOpts{reason: a.Reason, step: step, upgrade: a.Reason == "manual"})
		s.setActive(id, "")
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			notes = append(notes, r.Label()+": "+err.Error())
			continue
		}
		total.Downloaded += res.Downloaded
		total.Upgraded += res.Upgraded
		total.Missing += res.Missing
		total.Quota = total.Quota || res.Quota
	}
	run.Progress(ctx, 1, summary(total, append(skipSummary(skipped), notes...)))
	return nil
}

func summary(o Outcome, notes []string) string {
	parts := []string{fmt.Sprintf("%d downloaded", o.Downloaded)}
	if o.Upgraded > 0 {
		parts = append(parts, fmt.Sprintf("%d upgraded", o.Upgraded))
	}
	if o.Missing > 0 {
		parts = append(parts, fmt.Sprintf("%d still wanted", o.Missing))
	}
	if o.NoneNeeded > 0 {
		parts = append(parts, fmt.Sprintf("%d with nothing forced to find", o.NoneNeeded))
	}
	if o.Quota {
		parts = append(parts, "download quota used up")
	}
	parts = append(parts, notes...)
	if len(parts) > 6 {
		parts = append(parts[:6], fmt.Sprintf("and %d more", len(parts)-6))
	}
	return strings.Join(parts, " · ")
}

// Missing-search limits: provider searches per run, and how soon a file
// that found nothing is searched again.
const (
	missingSearchesPerRun = 100
	searchAgainAfter      = 24 * time.Hour
)

func (s *Service) jobMissing(ctx context.Context, run *jobs.Run) error {
	filmTotal, _ := s.DB.Q.CountFilmFiles(ctx)
	epTotal, _ := s.DB.Q.CountEpisodeFiles(ctx)
	total := float64(max(filmTotal+epTotal, 1))
	done, searches := 0.0, 0
	var sum Outcome
	now := s.now()
	// While every provider rests after a refused sign-in, nothing is
	// searched and nothing counts as a search: the run still counts what's
	// wanted, and its summary says why (field notes item 90).
	var resting []string
	var restUntil time.Time
	visit := func(r FileRef) error {
		done++
		if ctx.Err() != nil {
			return ctx.Err()
		}
		st, _ := s.LoadSettings(ctx)
		a := s.ProfileOf(ctx, r)
		rows, err := s.refresh(ctx, r, st)
		if err != nil || a.Profile == nil {
			return nil //nolint:nilerr // a vanished file is the disk scan's business
		}
		want := missing(rows, a.Profile.For(r), st)
		upgrade := false
		if st.UpgradeDays > 0 {
			since := now.Add(-time.Duration(st.UpgradeDays) * 24 * time.Hour).UnixMilli()
			for _, row := range rows {
				if row.Source == "download" && row.HashMatch == 0 && row.AddedAt >= since && now.Sub(time.UnixMilli(row.UpdatedAt)) >= searchAgainAfter {
					// Spaced from the last check, not the download (R5-3).
					last, err := s.DB.Q.GetSubtitleSearch(ctx, dbgen.GetSubtitleSearchParams{MediaFileID: r.MediaFileID, Lang: row.Lang, Forced: row.Forced})
					if err != nil || last.Result != ResultUpgradeNone || now.Sub(time.UnixMilli(last.SearchedAt)) >= searchAgainAfter {
						upgrade = true
					}
				}
			}
		}
		due := upgrade
		wanted, noneNeeded := 0, 0
		for _, w := range want {
			last, err := s.DB.Q.GetSubtitleSearch(ctx, dbgen.GetSubtitleSearchParams{MediaFileID: r.MediaFileID, Lang: w.Lang, Forced: b2i(w.Forced)})
			if err == nil && (last.Result == ResultNoForced || last.Result == ResultNoForcedDone) {
				// Nothing forced to find: not wanted, and checked once
				// more after the upgrade days (item 115).
				noneNeeded++
				if last.Result == ResultNoForced && now.Sub(time.UnixMilli(last.SearchedAt)) >= time.Duration(st.UpgradeDays)*24*time.Hour {
					due = true
				}
				continue
			}
			wanted++
			if err != nil || now.Sub(time.UnixMilli(last.SearchedAt)) >= searchAgainAfter || last.Result == ResultQuota ||
				last.Result == ResultNoProvider || last.Result == ResultFailed || last.Result == ResultRefused || last.Result == ResultUpgradeNone {
				// One stopped after repeated refusals waits for the owner (item 68).
				if err != nil || last.Result != ResultStopped {
					due = true
				}
			}
		}
		if due && resting == nil && searches < missingSearchesPerRun {
			if labels, until, all := s.Resting(ctx); all {
				resting, restUntil = labels, until
			}
		}
		if !due || resting != nil || searches >= missingSearchesPerRun {
			sum.Missing += wanted
			sum.NoneNeeded += noneNeeded
			return nil
		}
		searches++
		step := func(msg string) {
			s.setActive(r.MediaFileID, msg)
			run.Progress(ctx, done/total, msg)
		}
		res, err := s.process(ctx, r, processOpts{reason: "schedule", upgrade: upgrade, step: step})
		s.setActive(r.MediaFileID, "")
		if err != nil {
			return nil //nolint:nilerr // reported in the file's state
		}
		sum.Downloaded += res.Downloaded
		sum.Upgraded += res.Upgraded
		sum.Missing += res.Missing
		sum.NoneNeeded += res.NoneNeeded
		sum.Quota = sum.Quota || res.Quota
		return nil
	}
	var after int64
	for {
		rows, err := s.DB.Q.ListFilmMediaFiles(ctx, dbgen.ListFilmMediaFilesParams{After: after, Lim: 200})
		if err != nil {
			return fmt.Errorf("list film files: %w", err)
		}
		for _, f := range rows {
			after = f.MediaFileID
			if err := visit(FileRef{MediaFileID: f.MediaFileID, Path: filepath.FromSlash(f.Path), Size: f.Size, Kind: "film", FilmID: f.FilmID,
				Title: f.Title, Year: int(f.Year), TMDbID: f.TmdbID, IMDbID: f.ImdbID, SceneName: f.SceneName, ReleaseGroup: f.ReleaseGroup,
				QualityProfileID: f.ProfileID, MediaInfo: f.MediainfoJson, ItemFolder: filepath.FromSlash(f.ItemPath),
				OriginalLang: f.OriginalLanguage}); err != nil {
				return err
			}
		}
		if len(rows) < 200 {
			break
		}
	}
	after = 0
	for {
		rows, err := s.DB.Q.ListEpisodeMediaFiles(ctx, dbgen.ListEpisodeMediaFilesParams{After: after, Lim: 200})
		if err != nil {
			return fmt.Errorf("list episode files: %w", err)
		}
		for _, e := range rows {
			after = e.MediaFileID
			if err := visit(FileRef{MediaFileID: e.MediaFileID, Path: filepath.FromSlash(e.Path), Size: e.Size, Kind: "episode", SeriesID: e.SeriesID,
				EpisodeID: e.EpisodeID, Title: e.Title, Year: int(e.Year), Season: int(e.SeasonNumber), Episode: int(e.EpisodeNumber),
				TMDbID: e.TmdbID, IMDbID: e.ImdbID, SceneName: e.SceneName, ReleaseGroup: e.ReleaseGroup, QualityProfileID: e.ProfileID,
				MediaInfo: e.MediainfoJson, ItemFolder: filepath.FromSlash(e.ItemPath), OriginalLang: e.OriginalLanguage}); err != nil {
				return err
			}
		}
		if len(rows) < 200 {
			break
		}
	}
	msg := summary(sum, nil)
	switch {
	case resting != nil:
		why := fmt.Sprintf("%s is resting after a refused sign-in until %s", strings.Join(resting, " and "), s.resumeAt(restUntil))
		if searches == 0 {
			msg += " · nothing searched: " + why
		} else {
			msg += fmt.Sprintf(" · stopped after %d searches: %s", searches, why)
		}
	case searches >= missingSearchesPerRun:
		msg += fmt.Sprintf(" · stopped after %d searches; the rest go next time", searches)
	}
	run.Progress(ctx, 1, msg)
	return nil
}
