package autopilot

import (
	"context"
	"encoding/json"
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
	mode := ""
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
			mode = s.Load(ctx).Size.Mode
		}
		s.judgeSize(ctx, mode, d, it.Size)
	}
	s.tidySize(ctx)
}

// judgeSize judges one download at its real size and acts on the verdict.
func (s *Service) judgeSize(ctx context.Context, mode string, d dbgen.Download, size int64) {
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
	rel, err := json.Marshal(rs.Release)
	if err != nil {
		return
	}
	n, err := s.DB.Q.SetDownloadRelease(ctx, dbgen.SetDownloadReleaseParams{ID: d.ID, ReleaseJson: string(rel),
		CfScore: int64(rs.Release.Score), Now: s.Clock.Now().UnixMilli()})
	if err != nil || n == 0 {
		return // finished or removed meanwhile: the import guard has it
	}
	if len(rs.Misfits) == 0 {
		return
	}
	title := s.titleOf(ctx, d)
	s.Log.Info("a download is a size its profile refuses", "download_id", d.ID, "title", d.Title, "size", size, "grabbed_on", rs.Was, "mode", mode)
	switch mode {
	case Ask:
		s.askSize(ctx, d, title, rs)
	case Auto:
		s.refuseSize(ctx, d, title, realSizeWords(size, rs.Was), refusedWords(rs), false)
	}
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
// blocklists the release and searches again.
func (s *Service) refuseSize(ctx context.Context, d dbgen.Download, title, size, why string, byHand bool) {
	cur, err := s.DB.Q.GetDownload(ctx, d.ID)
	if err != nil {
		return
	}
	reason := "Refused at its real size, " + size + ": " + why
	words := "Removed with its data, blocklisted and searched again. It is " + size + ", and " + why
	detail := d.Title
	if byHand {
		reason = "Refused at its real size by you, " + size
		words = "Removed by you from Needs you, blocklisted and searched again. It is " + size
		detail += " · by you"
	}
	done, err := s.Downloads.Refuse(ctx, cur, reason)
	if !done {
		return // it finished or was removed meanwhile
	}
	e := Entry{Area: AreaSize, ItemKind: d.ItemKind, ItemID: d.ItemID, DownloadID: idp(d.ID), Title: title,
		Action: ActRefused, Reason: words + ".", Detail: detail}
	if err != nil {
		e.Outcome, e.Detail = Failed, e.Detail+" · "+err.Error()
	}
	s.note(ctx, e)
	s.drop(ctx, sizeKey(d.ID))
}

// askSize pauses the download and asks in Needs you: remove it, or keep
// downloading?
func (s *Service) askSize(ctx context.Context, d dbgen.Download, title string, rs acquire.RealSize) {
	paused := "It is paused in the download client until you choose."
	if err := s.Downloads.SetPaused(ctx, d.ID, true); err != nil {
		paused = "It couldn't be paused, so it is still downloading: " + err.Error() + "."
	}
	size := realSizeWords(rs.Release.Candidate.Size, rs.Was)
	why := refusedWords(rs)
	s.raise(ctx, Card{Key: sizeKey(d.ID), Area: AreaSize, ItemKind: d.ItemKind, ItemID: d.ItemID, DownloadID: idp(d.ID),
		Title:  title + " is " + size,
		Detail: upper(why) + ". " + d.Title + ". " + paused,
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
		s.refuseSize(ctx, d, title, size, "", true)
	case "keep":
		// The choice is kept with the release, so neither this check nor
		// the import asks again (decision.OwnerAccepted) unless it turns out
		// bigger still.
		if err := s.keepSize(ctx, d); err != nil {
			return err
		}
		if err := s.Downloads.SetPaused(ctx, d.ID, false); err != nil {
			return fmt.Errorf("resume the download: %w", err)
		}
		s.drop(ctx, c.Key)
		s.note(ctx, Entry{Area: AreaSize, ItemKind: d.ItemKind, ItemID: d.ItemID, DownloadID: idp(d.ID), Title: title,
			Action: ActKept, Reason: "You chose to keep downloading it at " + size + ". Its import takes it at that size without asking again; " +
				"whether it replaces your file still depends on it being an upgrade.", Detail: d.Title})
	}
	return nil
}

// keepSize records the owner's "Keep downloading" with the download's
// release (acquire.Service.KeepAtRealSize).
func (s *Service) keepSize(ctx context.Context, d dbgen.Download) error {
	if s.KeepRealSize == nil {
		return nil
	}
	kept, ok, err := s.KeepRealSize(ctx, d)
	if err != nil {
		return fmt.Errorf("record that you're keeping it: %w", err)
	}
	if !ok {
		return nil
	}
	rel, err := json.Marshal(kept)
	if err != nil {
		return fmt.Errorf("record that you're keeping it: %w", err)
	}
	if _, err := s.DB.Q.SetDownloadRelease(ctx, dbgen.SetDownloadReleaseParams{ID: d.ID, ReleaseJson: string(rel),
		CfScore: int64(kept.Score), Now: s.Clock.Now().UnixMilli()}); err != nil {
		return fmt.Errorf("record that you're keeping it: %w", err)
	}
	return nil
}

// tidySize closes the size cards whose download has left the queue another
// way (it finished, or a person removed it).
func (s *Service) tidySize(ctx context.Context) {
	cs, err := s.DB.Q.ListAutopilotCards(ctx)
	if err != nil {
		return
	}
	for _, c := range cs {
		if c.Area != AreaSize || c.DownloadID == nil {
			continue
		}
		d, err := s.DB.Q.GetDownload(ctx, *c.DownloadID)
		if err == nil && (d.Status == "queued" || d.Status == "downloading" || d.Status == "paused") {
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
