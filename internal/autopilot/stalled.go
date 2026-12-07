package autopilot

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/downloads"
	"github.com/stayarrwhile/stayarrwhile/internal/downloads/client"
)

// The rules a stuck torrent can break (downloads.stall_kind).
const (
	StallNoSeeders = "no_seeders"
	StallMetadata  = "metadata"
	StallSlow      = "slow"
)

// Rescue states (downloads.rescue).
const (
	rescueNone   = ""
	rescueAsked  = "asked"
	rescueKept   = "kept"
	rescueGaveUp = "gave_up"
)

// triesWindow is how far back a title's rescues count towards MaxTries.
const triesWindow = 30 * 24 * time.Hour

// AfterPoll applies the stalled-download rules to what the clients said in
// a poll (downloads.Service.AfterPoll), and judges again the downloads
// whose real size the clients now report (realsize.go).
func (s *Service) AfterPoll(ctx context.Context, seen []downloads.Seen) {
	st := s.Load(ctx).Stalled
	now := s.Clock.Now()
	down := s.VPN().Down
	for _, x := range seen {
		s.judge(ctx, st, now, down, x)
	}
	s.tidyStalled(ctx)
	s.sizeCheck(ctx, seen)
	s.tidyUnremoved(ctx)
}

// tidyStalled closes the stalled cards whose download has left the queue
// another way (it finished, or a person removed it). A card about a
// removal still owed goes once that is done (tidyUnremoved).
func (s *Service) tidyStalled(ctx context.Context) {
	cs, err := s.DB.Q.ListAutopilotCards(ctx)
	if err != nil {
		return
	}
	for _, c := range cs {
		if c.Area != AreaStalled || c.DownloadID == nil || strings.HasPrefix(c.CardKey, unremovedPrefix) {
			continue
		}
		d, err := s.DB.Q.GetDownload(ctx, *c.DownloadID)
		if err == nil && (d.Status == "queued" || d.Status == "downloading" || d.Status == "paused") {
			continue
		}
		s.drop(ctx, c.CardKey)
	}
}

// breaking says which rule a torrent breaks now, if any.
func breaking(st Stalled, it client.Item) string {
	switch {
	case it.Fault, it.Progress >= 1:
		return ""
	case it.Metadata:
		if st.MetadataMin > 0 {
			return StallMetadata
		}
		return ""
	case it.State != client.Downloading && it.State != client.Warning:
		// Paused, queued in the client's own queue, finished or moving.
		return ""
	case it.Seeders == 0 && st.NoSeedersMin > 0:
		return StallNoSeeders
	case st.SlowKBps > 0 && st.SlowMin > 0 && it.SpeedBps < int64(st.SlowKBps)*1024:
		return StallSlow
	}
	return ""
}

// limit is how long a rule lets a torrent break it.
func limit(st Stalled, kind string) time.Duration {
	switch kind {
	case StallNoSeeders:
		return time.Duration(st.NoSeedersMin) * time.Minute
	case StallMetadata:
		return time.Duration(st.MetadataMin) * time.Minute
	case StallSlow:
		return time.Duration(st.SlowMin) * time.Minute
	}
	return 0
}

// ruleWords names a rule as it is broken: "No seeders", "Below 20 KB/s".
func ruleWords(st Stalled, kind string) string {
	switch kind {
	case StallNoSeeders:
		return "No seeders"
	case StallMetadata:
		return "Still fetching its metadata"
	case StallSlow:
		return "Below " + strconv.Itoa(st.SlowKBps) + " KB/s"
	}
	return "Stuck"
}

// judge applies the rules to one download.
func (s *Service) judge(ctx context.Context, st Stalled, now time.Time, vpnDown bool, x downloads.Seen) {
	d := x.Download
	if d.Protocol != "torrent" || d.Rescue == rescueKept {
		return
	}
	kind := ""
	private := st.SkipPrivate && (d.Private != 0 || x.Item.Private)
	if x.Found && st.Mode != Off && !vpnDown && !private && (d.Status == "queued" || d.Status == "downloading") {
		kind = breaking(st, x.Item)
	}
	if kind == "" {
		s.clearStall(ctx, d)
		return
	}
	// A new download's clocks start once its grace is over.
	start := now
	if grace := time.UnixMilli(d.GrabbedAt).Add(time.Duration(st.GraceMin) * time.Minute); grace.After(start) {
		start = grace
	}
	if d.StallKind != kind || d.StallSince == 0 {
		if err := s.DB.Q.SetDownloadStall(ctx, dbgen.SetDownloadStallParams{ID: d.ID, StallKind: kind, StallSince: start.UnixMilli()}); err != nil {
			s.Log.Warn("record a stalled download", "download_id", d.ID, "err", err)
		}
		return
	}
	since := time.UnixMilli(d.StallSince)
	if now.Sub(since) < limit(st, kind) || d.Rescue != rescueNone {
		return
	}
	reason := fmt.Sprintf("%s for %s (your rule: %s)", ruleWords(st, kind), minutes(now.Sub(since)), minutes(limit(st, kind)))
	tries, _ := s.DB.Q.CountAutopilotActions(ctx, dbgen.CountAutopilotActionsParams{Area: AreaStalled, ItemKind: d.ItemKind,
		ItemID: d.ItemID, Action: ActRescued, Since: now.Add(-triesWindow).UnixMilli()})
	switch {
	case int(tries) >= st.MaxTries:
		s.giveUp(ctx, d, reason, int(tries))
	case st.Mode == Ask:
		s.ask(ctx, d, reason)
	default:
		_ = s.rescue(ctx, d, reason, fmt.Sprintf("try %d of %d", tries+1, st.MaxTries), false) // the next poll tries again
	}
}

// clearStall forgets a download's stall once it moves again, and closes a
// card that asked about it.
func (s *Service) clearStall(ctx context.Context, d dbgen.Download) {
	if d.StallKind == "" && d.StallSince == 0 && d.Rescue == rescueNone {
		return
	}
	if err := s.DB.Q.SetDownloadStall(ctx, dbgen.SetDownloadStallParams{ID: d.ID}); err != nil {
		s.Log.Warn("clear a stalled download", "download_id", d.ID, "err", err)
	}
	if d.Rescue == rescueAsked || d.Rescue == rescueGaveUp {
		if n, _ := s.DB.Q.SetDownloadRescue(ctx, dbgen.SetDownloadRescueParams{ID: d.ID, Rescue: rescueNone, FromRescue: d.Rescue}); n > 0 {
			if s.drop(ctx, stallKey(d.ID)) {
				s.note(ctx, Entry{Area: AreaStalled, ItemKind: d.ItemKind, ItemID: d.ItemID, DownloadID: idp(d.ID), Title: s.titleOf(ctx, d),
					Action: ActRecovered, Reason: "It picked up again, so the card asking about it is gone.", Detail: d.Title})
			}
		}
	}
}

func stallKey(downloadID int64) string { return "stalled:" + strconv.FormatInt(downloadID, 10) }

// rescue removes a stuck download, blocklists it and searches again. One
// its client didn't remove is still owed a removal, and a card says so
// (unremoved.go). One still in the queue and not rescued (it kept changing
// in its client) is an error: a card's Rescue now says so, and Automatic
// tries again at the next poll.
func (s *Service) rescue(ctx context.Context, d dbgen.Download, reason, detail string, byHand bool) error {
	done, err := s.Downloads.Rescue(ctx, d, rescuedWords(byHand)+": "+reason)
	if !done {
		if err != nil {
			s.Log.Warn("a stuck download wasn't rescued; it is still in the queue", "download_id", d.ID, "title", d.Title, "err", err)
			return fmt.Errorf("rescue it: %w", err)
		}
		return nil // it finished or was removed meanwhile
	}
	title := s.titleOf(ctx, d)
	e := Entry{Area: AreaStalled, ItemKind: d.ItemKind, ItemID: d.ItemID, DownloadID: idp(d.ID), Title: title,
		Action: ActRescued, Reason: reason, Detail: strings.TrimPrefix(d.Title+" · "+detail, " · ")}
	if err != nil {
		e.Outcome, e.Detail = Failed, e.Detail+" · "+err.Error()
		e.Reason += ". " + removedWords(byHand, err)
	}
	s.note(ctx, e)
	s.drop(ctx, stallKey(d.ID))
	if err != nil {
		s.unremoved(ctx, AreaStalled, d, title, err)
	}
	return nil
}

// rescuedWords is why a rescued download failed, as Activity, History and
// the blocklist keep it. It doesn't say it was removed: its client may not
// have removed it yet (the log and the card say what happened).
func rescuedWords(byHand bool) string {
	if byHand {
		return "Rescued by you from Needs you"
	}
	return "Rescued as stuck"
}

// ask raises a card: rescue it, or keep waiting?
func (s *Service) ask(ctx context.Context, d dbgen.Download, reason string) {
	if n, err := s.DB.Q.SetDownloadRescue(ctx, dbgen.SetDownloadRescueParams{ID: d.ID, Rescue: rescueAsked, FromRescue: rescueNone}); err != nil || n == 0 {
		return
	}
	title := s.titleOf(ctx, d)
	s.raise(ctx, Card{Key: stallKey(d.ID), Area: AreaStalled, ItemKind: d.ItemKind, ItemID: d.ItemID, DownloadID: idp(d.ID),
		Title:    title + " is stuck",
		Detail:   reason + ". " + d.Title + ".",
		NextStep: "Rescue it: remove it with its data, block this release and search again. Or keep waiting, and the rules leave it alone.",
		Choices:  []Choice{{Action: "rescue", Label: "Rescue now", Primary: true}, {Action: "keep", Label: "Keep waiting"}}})
	s.note(ctx, Entry{Area: AreaStalled, ItemKind: d.ItemKind, ItemID: d.ItemID, DownloadID: idp(d.ID), Title: title,
		Action: ActAsked, Outcome: Waiting, Reason: reason, Detail: d.Title})
}

// giveUp stops rescuing a title that keeps stalling and says what was
// tried.
func (s *Service) giveUp(ctx context.Context, d dbgen.Download, reason string, tries int) {
	if n, err := s.DB.Q.SetDownloadRescue(ctx, dbgen.SetDownloadRescueParams{ID: d.ID, Rescue: rescueGaveUp, FromRescue: rescueNone}); err != nil || n == 0 {
		return
	}
	title := s.titleOf(ctx, d)
	tried := s.rescuesOf(ctx, d)
	s.raise(ctx, Card{Key: stallKey(d.ID), Area: AreaStalled, ItemKind: d.ItemKind, ItemID: d.ItemID, DownloadID: idp(d.ID),
		Title:  title + " keeps getting stuck",
		Detail: fmt.Sprintf("%s. It was rescued %d %s in 30 days and every release got stuck, so it is left in the queue for you.", reason, tries, plural(tries, "time", "times")),
		NextStep: "Search by hand on its page and pick a release with more seeders, rescue it once more, or keep waiting " +
			"(the rules then leave this download alone).",
		Tried:   tried,
		Choices: []Choice{{Action: "search", Label: "Search by hand", Primary: true}, {Action: "rescue", Label: "Rescue once more"}, {Action: "keep", Label: "Keep waiting"}}})
	s.note(ctx, Entry{Area: AreaStalled, ItemKind: d.ItemKind, ItemID: d.ItemID, DownloadID: idp(d.ID), Title: title,
		Action: ActGaveUp, Outcome: Waiting, Reason: reason, Detail: fmt.Sprintf("%d rescues in 30 days", tries)})
}

// rescuesOf lists a title's recent rescues in words, oldest first.
func (s *Service) rescuesOf(ctx context.Context, d dbgen.Download) []string {
	rows, err := s.DB.Q.ListAutopilotLog(ctx, dbgen.ListAutopilotLogParams{Area: AreaStalled, Lim: 200})
	if err != nil {
		return []string{}
	}
	since := s.Clock.Now().Add(-triesWindow).UnixMilli()
	var out []string
	for i := len(rows) - 1; i >= 0; i-- {
		r := rows[i]
		if r.ItemKind != d.ItemKind || r.ItemID != d.ItemID || r.Action != ActRescued || r.At < since {
			continue
		}
		release, _, _ := strings.Cut(r.Detail, " · ")
		out = append(out, release+": "+r.Reason)
	}
	if out == nil {
		out = []string{}
	}
	return out
}

// resolveStalled acts on a stalled card's button.
func (s *Service) resolveStalled(ctx context.Context, c Card, action string) error {
	if c.DownloadID == nil {
		s.drop(ctx, c.Key)
		return nil
	}
	d, err := s.DB.Q.GetDownload(ctx, *c.DownloadID)
	if err != nil {
		s.drop(ctx, c.Key)
		return nil
	}
	title := s.titleOf(ctx, d)
	switch action {
	case "rescue":
		reason := strings.TrimSuffix(strings.SplitN(c.Detail, ". ", 2)[0], ".")
		_, _ = s.DB.Q.SetDownloadRescue(ctx, dbgen.SetDownloadRescueParams{ID: d.ID, Rescue: rescueNone, FromRescue: d.Rescue})
		return s.rescue(ctx, d, reason, "by you", true)
	case "keep":
		if _, err := s.DB.Q.SetDownloadRescue(ctx, dbgen.SetDownloadRescueParams{ID: d.ID, Rescue: rescueKept, FromRescue: d.Rescue}); err != nil {
			return fmt.Errorf("keep the download: %w", err)
		}
		_ = s.DB.Q.SetDownloadStall(ctx, dbgen.SetDownloadStallParams{ID: d.ID})
		s.drop(ctx, c.Key)
		s.note(ctx, Entry{Area: AreaStalled, ItemKind: d.ItemKind, ItemID: d.ItemID, DownloadID: idp(d.ID), Title: title,
			Action: ActKept, Reason: "You chose to keep waiting: the rescue rules leave this download alone.", Detail: d.Title})
	case "search":
		// The page opens in the browser; the card stays until the download
		// moves or is dealt with.
	}
	return nil
}

// Annotate adds the autopilot's view of a download to its queue item:
// what the rescue rules wait for and a held-up import it is retrying.
func (s *Service) Annotate(d dbgen.Download, q *downloads.QueueItem) {
	q.Watch = s.Watch(d)
	q.Heal = s.healOf(d)
}

// Watch says what the rules are waiting for on a download, for Activity.
func (s *Service) Watch(d dbgen.Download) string {
	if d.Protocol != "torrent" {
		return ""
	}
	switch d.Rescue {
	case rescueKept:
		return "Kept waiting at your word: the rescue rules leave it alone."
	case rescueAsked:
		return "Stuck: waiting for your decision in Needs you."
	case rescueGaveUp:
		return "Rescued too often: waiting for you in Needs you."
	}
	if d.StallKind == "" || d.StallSince == 0 {
		return ""
	}
	st := s.Load(context.Background()).Stalled
	if st.Mode == Off {
		return ""
	}
	now := s.Clock.Now()
	since := time.UnixMilli(d.StallSince)
	if since.After(now) {
		return ruleWords(st, d.StallKind) + ": a new download, so the rules wait until " + minutes(since.Sub(now)) + " from now."
	}
	at := minutes(limit(st, d.StallKind))
	what := "rescued (removed, blocklisted, searched again)"
	if st.Mode == Ask {
		what = "you're asked what to do"
	}
	return fmt.Sprintf("%s for %s: %s at %s if it doesn't pick up.", ruleWords(st, d.StallKind), minutes(now.Sub(since)), what, at)
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}
