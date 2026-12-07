package autopilot

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/stayarrwhile/stayarrwhile/internal/acquire"
	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/decision"
	"github.com/stayarrwhile/stayarrwhile/internal/downloads"
	"github.com/stayarrwhile/stayarrwhile/internal/downloads/client"
)

// Sizes the indexer got wrong (#184). A grab is judged on the size
// the indexer's page gives, and a page can give the wrong one: 1337x's
// "44.4 GB" read as 44 bytes let a release the owner's profile turns down
// through, and nothing looked at its size again. Once the download client
// says how big a download really is, the release is judged again at that
// size with the fit check (decision.CheckFit, the one the import guard
// uses). One the profile turns down at its real size is stopped before it
// downloads: Automatic removes it with its data, blocklists the release
// and searches again (it is the owner's own profile refusing it); Ask me
// pauses it and asks in Needs you. Off leaves it to the import guard.
//
// Size is "Sizes the indexer got wrong".
type Size struct {
	Mode string `json:"mode"` // off | ask | auto
}

// ActRefused: a download its profile refuses at its real size was removed.
const ActRefused = "refused"

func sizeKey(downloadID int64) string { return "size:" + strconv.FormatInt(downloadID, 10) }

// grabbedOn is the size a download's release was grabbed on, and whether
// it has a grab record to judge again.
func grabbedOn(d dbgen.Download) (int64, bool) {
	var rel struct {
		Candidate struct {
			Title string `json:"title"`
			Size  int64  `json:"size"`
		} `json:"candidate"`
	}
	if err := json.Unmarshal([]byte(d.ReleaseJson), &rel); err != nil || rel.Candidate.Title == "" {
		return 0, false
	}
	return rel.Candidate.Size, true
}

// sizeCheck judges again each download whose client reports a size other
// than the one its release was grabbed on, while it is still downloading.
// The real size is kept with the release, so each size is judged once.
func (s *Service) sizeCheck(ctx context.Context, seen []downloads.Seen) {
	if s.RealSize == nil {
		return
	}
	mode, skipPrivate := "", false
	for _, x := range seen {
		d, it := x.Download, x.Item
		if !x.Found || d.ItemKind == "album" || it.Metadata || it.Size <= 0 || it.Progress >= 1 || it.State == client.Completed ||
			(d.Status != "queued" && d.Status != "downloading" && d.Status != "paused") {
			continue
		}
		if was, ok := grabbedOn(d); !ok || was == it.Size {
			continue
		}
		if mode == "" {
			st := s.Load(ctx)
			mode, skipPrivate = st.Size.Mode, st.Stalled.SkipPrivate
		}
		s.judgeSize(ctx, mode, d, it.Size, skipPrivate && (d.Private != 0 || it.Private))
	}
	s.tidySize(ctx)
}

// judgeSize judges one download at its real size and acts on the verdict.
// leave says it is a private tracker's torrent the owner has the autopilot
// leave alone (Stuck downloads' "Never for private trackers"): Automatic
// asks about it instead of removing it.
func (s *Service) judgeSize(ctx context.Context, mode string, d dbgen.Download, size int64, leave bool) {
	rs, ok, err := s.RealSize(ctx, d, size)
	if err != nil {
		s.Log.Warn("judge a download at its real size; the next poll tries again", "download_id", d.ID, "err", err)
		return
	}
	if !ok {
		return
	}
	// The real size, formats and score go with the release whatever comes
	// next: the queue and the import go by them, and this size is judged
	// once.
	rel := downloads.Release{Decision: rs.Release, OwnerChose: downloads.ReleaseOf(d).OwnerChose}.JSON()
	// Written only over the release judged: one changed since the poll read
	// it (Keep downloading, say) is judged afresh at the next poll.
	n, err := s.DB.Q.SetDownloadRelease(ctx, dbgen.SetDownloadReleaseParams{ID: d.ID, ReleaseJson: rel,
		CfScore: int64(rs.Release.Score), Now: s.Clock.Now().UnixMilli(), Was: d.ReleaseJson})
	if err != nil || n == 0 {
		return // finished or removed meanwhile: the import guard has it
	}
	title := s.titleOf(ctx, d)
	if len(rs.Misfits) == 0 {
		if rs.Fits {
			s.fitsNow(ctx, d, title)
		}
		return
	}
	s.Log.Info("a download is a size its profile refuses", "download_id", d.ID, "title", d.Title, "size", size, "grabbed_on", rs.Was, "mode", mode)
	if mode == Auto {
		// Automatic removes, unless it has removed so many of this title's
		// releases lately that every one seems to lie (a whole site's sizes
		// misread), or the owner leaves private torrents alone: then it asks.
		switch n := s.refusedLately(ctx, d); {
		case rs.TakenByHand:
			mode = Ask
			rs.Note = "You chose it yourself, so it waits for you rather than being removed."
		case s.asking(ctx, d):
			mode = Ask // a card asks about it already: the owner decides
		case s.grabbedBefore(ctx, d):
			mode = Ask
			rs.Note = "It was grabbed before sizes were checked as they download, so it waits for you rather than being removed."
		case n >= sizeMaxRefused:
			mode = Ask
			rs.Note = fmt.Sprintf("%d releases of it were removed for their real size in 30 days, so this one waits for you.", n)
		case leave:
			mode = Ask
			rs.Note = "It is a private tracker's torrent, which you have the autopilot leave to you."
		}
	}
	if mode == Auto && s.chosenNow(ctx, d) {
		mode = Ask
		rs.Note = "You chose it yourself, so it waits for you rather than being removed."
	}
	switch mode {
	case Ask:
		s.askSize(ctx, d, title, rs)
	case Auto:
		if err := s.refuseSize(ctx, d, title, realSizeWords(size, rs.Was), refusedWords(rs), false); err != nil {
			// Still in the queue and not removed: the owner is asked instead.
			rs.Note = "It couldn't be removed automatically: remove it by hand, or try again."
			switch {
			case errors.Is(err, downloads.ErrKeptChanging):
				rs.Note = "It couldn't be removed automatically because it kept changing in the download client: remove it by hand, or try again."
			case errors.Is(err, downloads.ErrChosen):
				// A grab by hand marked it after chosenNow looked: the
				// removal didn't apply (#192's last window).
				rs.Note = "You chose it yourself, so it waits for you rather than being removed."
			}
			s.askSize(ctx, d, title, rs)
		}
	}
}

// asking reports whether a size card about the download is open.
// One that can't be told is taken as open: nothing is removed then.
func (s *Service) asking(ctx context.Context, d dbgen.Download) bool {
	_, err := s.DB.Q.GetAutopilotCardByKey(ctx, sizeKey(d.ID))
	return !errors.Is(err, sql.ErrNoRows)
}

// chosenNow reports whether the owner has chosen the download's release by
// now (a Keep downloading since the poll read it), or whether that can't be
// told: it is read again right before a removal. A mark that lands after
// this look (a grab by hand) still stops the removal: Refuse fails the
// download only while its release isn't chosen, and answers ErrChosen.
func (s *Service) chosenNow(ctx context.Context, d dbgen.Download) bool {
	cur, err := s.DB.Q.GetDownload(ctx, d.ID)
	return err != nil || downloads.ReleaseOf(cur).OwnerChose
}

// sizeSinceKey keeps when the size check first ran on this install.
const sizeSinceKey = "autopilot.size_since"

// sizeSince is when the size check first ran on this install (Unix ms),
// and the newest download's id then: a download at or under it was grabbed
// before, whatever the clock says.
type sizeSince struct {
	At    int64 `json:"at"`
	MaxID int64 `json:"maxId"`
}

// StartSizeCheck records, once, when the size check first runs (the first
// start of the version that brings it), before the poll starts. A download
// grabbed before then was grabbed knowing nothing of it: Automatic asks
// about one of those rather than removing it.
func (s *Service) StartSizeCheck(ctx context.Context) {
	if s.Settings == nil {
		return
	}
	var since sizeSince
	if err := s.Settings.LoadJSON(ctx, sizeSinceKey, &since); err != nil || since.At > 0 {
		return
	}
	since.At = s.Clock.Now().UnixMilli()
	if n, err := s.DB.Q.MaxDownloadID(ctx); err != nil {
		s.Log.Warn("read the newest download for the size check; downloads grabbed before it are told by their time only", "err", err)
	} else {
		since.MaxID = n
	}
	if err := s.Settings.SaveJSON(ctx, sizeSinceKey, since); err != nil {
		s.Log.Warn("record when the size check started", "err", err)
	}
}

// grabbedBefore reports whether a download was grabbed before the size
// check first ran (or when that can't be told).
func (s *Service) grabbedBefore(ctx context.Context, d dbgen.Download) bool {
	var since sizeSince
	if s.Settings == nil {
		return false
	}
	if err := s.Settings.LoadJSON(ctx, sizeSinceKey, &since); err != nil || since.At == 0 {
		return true
	}
	return d.ID <= since.MaxID || d.GrabbedAt < since.At
}

// sizeMaxRefused is how many of one title's releases Automatic removes for
// their real size in 30 days before it asks instead: when a site misreads
// every size, each release of the title is grabbed, removed and searched
// again in turn, with nobody asked.
const sizeMaxRefused = 3

// refusedLately counts the title's releases removed for their real size in
// the last 30 days.
func (s *Service) refusedLately(ctx context.Context, d dbgen.Download) int {
	n, err := s.DB.Q.CountAutopilotActions(ctx, dbgen.CountAutopilotActionsParams{Area: AreaSize, ItemKind: d.ItemKind,
		ItemID: d.ItemID, Action: ActRefused, Since: s.Clock.Now().Add(-triesWindow).UnixMilli()})
	if err != nil {
		return 0
	}
	return int(n)
}

// fitsNow closes a card that asked about a download its profile takes at
// the size its client now reports, and starts it again.
func (s *Service) fitsNow(ctx context.Context, d dbgen.Download, title string) {
	if !s.drop(ctx, sizeKey(d.ID)) {
		return
	}
	if _, err := s.startAgain(ctx, d); err != nil {
		s.Log.Warn("resume a download that fits now", "download_id", d.ID, "err", err)
	}
	s.note(ctx, Entry{Area: AreaSize, ItemKind: d.ItemKind, ItemID: d.ItemID, DownloadID: idp(d.ID), Title: title,
		Action: ActRecovered, Reason: "Its profile takes it at the size its client reports now, so the card asking about it is gone.", Detail: d.Title})
}

// realSizeWords says a real size against the one the release was grabbed on.
func realSizeWords(size, was int64) string {
	if was <= 0 {
		return decision.ShownBytes(size) + ", where the indexer showed no size"
	}
	return fmt.Sprintf("%s, not the %s the indexer showed", decision.ShownBytes(size), decision.ShownBytes(was))
}

// refusedWords says why the profile refuses it: the fit check's reasons.
func refusedWords(rs acquire.RealSize) string {
	var why []string
	for _, m := range rs.Misfits {
		if t := lower(m.Text); !slices.Contains(why, t) {
			why = append(why, t)
		}
	}
	return fmt.Sprintf("your profile %s refuses it at that size (%s)", rs.Profile, strings.Join(why, "; "))
}

// refuseSize removes a download its profile refuses at its real size,
// blocklists the release and searches again. One its client didn't remove
// is still owed a removal, and a card says so (unremoved.go).
func (s *Service) refuseSize(ctx context.Context, d dbgen.Download, title, size, why string, byHand bool) error {
	reason := "Refused at its real size, " + size + ": " + why
	detail := d.Title
	if byHand {
		reason = "Refused at its real size by you, " + size
		detail += " · by you"
	}
	done, err := s.Downloads.Refuse(ctx, d, reason, byHand)
	if !done {
		if err != nil {
			s.Log.Warn("a download its profile refuses at its real size wasn't removed", "download_id", d.ID, "title", d.Title, "err", err)
			return fmt.Errorf("remove the download: %w", err)
		}
		return nil // it finished or was removed meanwhile
	}
	words := removedWords(byHand, err) + ". It is " + size
	if !byHand {
		words += ", and " + why
	}
	e := Entry{Area: AreaSize, ItemKind: d.ItemKind, ItemID: d.ItemID, DownloadID: idp(d.ID), Title: title,
		Action: ActRefused, Reason: words + ".", Detail: detail}
	if err != nil {
		e.Outcome, e.Detail = Failed, e.Detail+" · "+err.Error()
	}
	s.note(ctx, e)
	s.drop(ctx, sizeKey(d.ID))
	if err != nil {
		s.unremoved(ctx, AreaSize, d, title, err)
	}
	return nil
}

// askSize pauses the download and asks in Needs you: remove it, or keep
// downloading?
func (s *Service) askSize(ctx context.Context, d dbgen.Download, title string, rs acquire.RealSize) {
	paused := "It is paused in the download client until you choose."
	if err := s.Downloads.SetPaused(ctx, d.ID, true); err != nil {
		paused = "It couldn't be paused, so it is still downloading: " + err.Error() + "."
	}
	s.unguard(ctx, d)
	size := realSizeWords(rs.Release.Candidate.Size, rs.Was)
	why := refusedWords(rs)
	detail := upper(why) + ". " + d.Title + ". "
	if rs.Note != "" {
		detail += rs.Note + " "
	}
	s.raise(ctx, Card{Key: sizeKey(d.ID), Area: AreaSize, ItemKind: d.ItemKind, ItemID: d.ItemID, DownloadID: idp(d.ID),
		Title:  title + " is " + size,
		Detail: detail + paused,
		NextStep: "Remove it: it is deleted from the download client, the release is blocklisted so it isn't grabbed again, " +
			"and the title is searched again. Or keep downloading it: it is then taken at this size, and replaces your file only if it is an upgrade.",
		Choices: []Choice{{Action: "remove", Label: "Remove and search again", Primary: true}, {Action: "keep", Label: "Keep downloading"}}})
	s.note(ctx, Entry{Area: AreaSize, ItemKind: d.ItemKind, ItemID: d.ItemID, DownloadID: idp(d.ID), Title: title,
		Action: ActAsked, Outcome: Waiting, Reason: "It is " + size + ", and " + why + ".", Detail: d.Title})
}

// resolveSize acts on a size card's button.
func (s *Service) resolveSize(ctx context.Context, c Card, action string) error {
	if c.DownloadID == nil {
		s.drop(ctx, c.Key)
		return nil
	}
	d, err := s.DB.Q.GetDownload(ctx, *c.DownloadID)
	if err != nil || (d.Status != "queued" && d.Status != "downloading" && d.Status != "paused") {
		s.drop(ctx, c.Key) // it finished or was removed meanwhile
		return nil
	}
	title := s.titleOf(ctx, d)
	size := strings.TrimPrefix(c.Title, title+" is ")
	switch action {
	case "remove":
		if err := s.refuseSize(ctx, d, title, size, "", true); err != nil {
			return err
		}
	case "keep":
		// The choice is kept with the release, so neither this check nor
		// the import asks again (decision.OwnerAccepted) unless it turns out
		// bigger still.
		if err := s.keepSize(ctx, d); err != nil {
			return err
		}
		reason := "You chose to keep downloading it at " + size + ". Its import takes it at that size without asking again; " +
			"whether it replaces your file still depends on it being an upgrade."
		waits, err := s.startAgain(ctx, d)
		if err != nil {
			return err
		}
		if waits {
			reason += " The VPN is down, so it starts once the VPN is back."
		}
		s.drop(ctx, c.Key)
		s.note(ctx, Entry{Area: AreaSize, ItemKind: d.ItemKind, ItemID: d.ItemID, DownloadID: idp(d.ID), Title: title,
			Action: ActKept, Reason: reason, Detail: d.Title})
	}
	return nil
}

// unguard takes a download the size check paused out of the VPN guard's
// list of torrents it paused, so the guard doesn't start it again when the
// VPN is back while the card waits for the owner.
func (s *Service) unguard(ctx context.Context, d dbgen.Download) {
	if d.Protocol != "torrent" {
		return
	}
	if err := s.DB.Q.DeleteVPNPaused(ctx, dbgen.DeleteVPNPausedParams{ClientID: d.ClientID, Hash: strings.ToLower(d.DownloadID)}); err != nil {
		s.Log.Warn("take a download the size check paused from the VPN guard's list", "download_id", d.ID, "err", err)
	}
}

// startAgain starts a download the size check paused. While the VPN guard
// holds torrents paused (the VPN is down), it is left to the guard instead,
// which starts it with the rest once the VPN is back: waits says so.
func (s *Service) startAgain(ctx context.Context, d dbgen.Download) (waits bool, err error) {
	if d.Protocol == "torrent" && s.VPN().Down && s.Load(ctx).VPN.Mode == Auto {
		if err := s.DB.Q.AddVPNPaused(ctx, dbgen.AddVPNPausedParams{ClientID: d.ClientID, Hash: strings.ToLower(d.DownloadID),
			Title: d.Title, PausedAt: s.Clock.Now().UnixMilli()}); err != nil {
			return false, fmt.Errorf("leave it to the VPN guard: %w", err)
		}
		return true, nil
	}
	if err := s.Downloads.SetPaused(ctx, d.ID, false); err != nil {
		return false, fmt.Errorf("resume the download: %w", err)
	}
	return false, nil
}

// keepSize records the owner's "Keep downloading" with the download's
// release (acquire.Service.KeepAtRealSize).
// The marker goes on first, whatever else follows; the refusals kept are
// written over the release as read, and read again if a judgment wrote it
// meanwhile.
func (s *Service) keepSize(ctx context.Context, d dbgen.Download) error {
	if _, err := s.DB.Q.MarkDownloadChosen(ctx, dbgen.MarkDownloadChosenParams{ID: d.ID, Now: s.Clock.Now().UnixMilli()}); err != nil {
		return fmt.Errorf("record that you're keeping it: %w", err)
	}
	if s.KeepRealSize == nil {
		return nil
	}
	for try := 0; try < 3; try++ {
		cur, err := s.DB.Q.GetDownload(ctx, d.ID)
		if err != nil {
			return fmt.Errorf("record that you're keeping it: %w", err)
		}
		kept, ok, err := s.KeepRealSize(ctx, cur)
		if err != nil {
			return fmt.Errorf("record that you're keeping it: %w", err)
		}
		if !ok {
			return nil
		}
		n, err := s.DB.Q.SetDownloadRelease(ctx, dbgen.SetDownloadReleaseParams{ID: d.ID, ReleaseJson: downloads.Release{Decision: kept, OwnerChose: true}.JSON(),
			CfScore: int64(kept.Score), Now: s.Clock.Now().UnixMilli(), Was: cur.ReleaseJson})
		if err != nil {
			return fmt.Errorf("record that you're keeping it: %w", err)
		}
		if n > 0 || (cur.Status != "queued" && cur.Status != "downloading" && cur.Status != "paused") {
			return nil
		}
	}
	return nil
}

// tidySize closes the size cards whose download has left the queue another
// way (it finished, or a person removed it). A card about a removal still
// owed goes once that is done (tidyUnremoved).
func (s *Service) tidySize(ctx context.Context) {
	cs, err := s.DB.Q.ListAutopilotCards(ctx)
	if err != nil {
		return
	}
	for _, c := range cs {
		if c.Area != AreaSize || c.DownloadID == nil || strings.HasPrefix(c.CardKey, unremovedPrefix) {
			continue
		}
		d, err := s.DB.Q.GetDownload(ctx, *c.DownloadID)
		switch {
		case errors.Is(err, sql.ErrNoRows):
		case err != nil:
			// Can't be told: the card stays, else a paused download would be
			// left with nothing asking about it.
			s.Log.Warn("read the download a size card asks about; the card stays", "card", c.CardKey, "download_id", *c.DownloadID, "err", err)
			continue
		case d.Status == "queued" || d.Status == "downloading" || d.Status == "paused":
			continue
		}
		s.drop(ctx, c.CardKey)
	}
}

// lower starts a reason inside a sentence with a small letter: "Scores
// -10000" reads "scores -10000"; a name ("WEBDL-1080p") stays as it is.
func lower(s string) string {
	if len(s) < 2 || s[1] < 'a' || s[1] > 'z' {
		return s
	}
	return strings.ToLower(s[:1]) + s[1:]
}

// upper starts a sentence with a capital letter.
func upper(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}
