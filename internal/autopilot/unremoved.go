package autopilot

import (
	"context"
	"database/sql"
	"errors"
	"strconv"
	"strings"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/downloads"
)

// A download the autopilot stops (refused at its real size, or rescued as
// stuck, by itself or at the owner's word) is failed, blocklisted and
// searched again before its download client is asked to remove it. When
// the client doesn't remove it (it is restarting, a dropped connection),
// the removal is owed: each poll tries it again once the client answers
// (downloads.RemovalOwed), and a card says so until it lands. It was
// written down as removed, with no card, while it went on downloading.

const unremovedPrefix = "unremoved:"

func unremovedKey(downloadID int64) string {
	return unremovedPrefix + strconv.FormatInt(downloadID, 10)
}

// unremoved raises the card about download d, which its client didn't
// remove (why: Rescue's or Refuse's error), in area (size or stalled).
func (s *Service) unremoved(ctx context.Context, area string, d dbgen.Download, title string, why error) {
	s.raise(ctx, Card{Key: unremovedKey(d.ID), Area: area, ItemKind: d.ItemKind, ItemID: d.ItemID, DownloadID: idp(d.ID),
		Title:  title + " is still in the download client",
		Detail: "It was blocklisted and searched again, but " + why.Error() + ". " + d.Title + ".",
		NextStep: "StayArrwhile removes it with its data as soon as the download client answers, trying at every poll, " +
			"and this card goes once it's gone. Or remove it in the download client yourself.",
		Choices: []Choice{{Action: "retry", Label: "Try again now", Primary: true}, {Action: "leave", Label: "I'll remove it myself"}}})
}

// resolveUnremoved acts on such a card's button.
func (s *Service) resolveUnremoved(ctx context.Context, c Card, action string) error {
	if c.DownloadID == nil {
		s.drop(ctx, c.Key)
		return nil
	}
	switch action {
	case "retry":
		if err := s.Downloads.RemoveOwed(ctx, *c.DownloadID); err != nil {
			return err // the card stays, and the poll goes on trying
		}
		s.tidyUnremoved(ctx)
	case "leave":
		if err := s.Downloads.LeaveToOwner(ctx, *c.DownloadID); err != nil {
			return err
		}
		if s.drop(ctx, c.Key) {
			s.note(ctx, Entry{Area: c.Area, ItemKind: c.ItemKind, ItemID: c.ItemID, DownloadID: c.DownloadID, Title: strings.TrimSuffix(c.Title, " is still in the download client"),
				Action: ActResolved, Reason: "You chose to remove it in the download client yourself, so StayArrwhile no longer tries."})
		}
	}
	return nil
}

// tidyUnremoved closes the cards about removals still owed once nothing is
// owed: the client removed it at a later poll or no longer has it (the log
// says which), or the same release was grabbed again.
func (s *Service) tidyUnremoved(ctx context.Context) {
	cs, err := s.DB.Q.ListAutopilotCards(ctx)
	if err != nil {
		return
	}
	for _, c := range cs {
		if !strings.HasPrefix(c.CardKey, unremovedPrefix) || c.DownloadID == nil {
			continue
		}
		d, err := s.DB.Q.GetDownload(ctx, *c.DownloadID)
		switch {
		case errors.Is(err, sql.ErrNoRows):
			s.drop(ctx, c.CardKey)
		case err != nil, downloads.RemovalOwed(d):
			// Still owed, or can't be told: the card stays.
		default:
			if s.drop(ctx, c.CardKey) {
				s.note(ctx, Entry{Area: c.Area, ItemKind: d.ItemKind, ItemID: d.ItemID, DownloadID: idp(d.ID), Title: s.titleOf(ctx, d),
					Action: ActResolved, Reason: d.CleanupNote + ".", Detail: d.Title})
			}
		}
	}
}

// removedWords says what Rescue or Refuse did, for the log: removed with its
// data, or (err) only failed, with the removal owed.
func removedWords(byHand bool, err error) string {
	switch {
	case err != nil && byHand:
		return "Blocklisted and searched again at your word from Needs you, but not removed from the download client yet: it is tried again at every poll"
	case err != nil:
		return "Blocklisted and searched again, but not removed from the download client yet: it is tried again at every poll"
	case byHand:
		return "Removed by you from Needs you, blocklisted and searched again"
	}
	return "Removed with its data, blocklisted and searched again"
}
