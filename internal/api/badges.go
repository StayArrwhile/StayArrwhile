package api

import (
	"fmt"
	"time"

	apigen "github.com/stayarrwhile/stayarrwhile/internal/api/gen"
)

// The poster badge vocabulary (field notes item 107). A badge says where a
// title stands, in the same word wherever it appears: the library's rows,
// Home and Discover. What just happened to it (it docked, it was upgraded)
// is not a badge: it is the line under the poster, in the rows that are
// about time. testdata/badge-words.json lists the words for the web's
// tests and this package's.
//
//	● Here            the library has it
//	◐ At sea 62%      downloading
//	◐ Unloading       being imported
//	◐ Partly here     some of it is here (an artist's tracks)
//	○ / ◐ Asked       asked for, waiting for a yes / on its way
//	▲ Wanted          followed and missing, or an upgrade is wanted
//	▲ Needs you       something only a person can settle
//	○ Out 3 Feb       not out yet, with its date
//	○ Not out yet     not out yet, no date known
//	○ Not followed    in the library, but not followed
//
// In the library's own rows "● Here" is left off (the usual case is quiet),
// so only what someone would act on or wait for is said; Discover and
// search, which mix in titles the library doesn't have, say it.
type badge struct {
	tone apigen.LibraryCardTone
	word string
}

var (
	badgeHere        = badge{"ok", "Here"}
	badgeUnloading   = badge{"progress", "Unloading"}
	badgePartlyHere  = badge{"progress", "Partly here"}
	badgeAsked       = badge{"idle", "Asked"}
	badgeAskedMoving = badge{"progress", "Asked"}
	badgeWanted      = badge{"warn", "Wanted"}
	badgeNeedsYou    = badge{"warn", "Needs you"}
	badgeNotOutYet   = badge{"idle", "Not out yet"}
	badgeNotFollowed = badge{"idle", "Not followed"}
)

// badgeAtSea is "At sea 62%", or "At sea" before the client says how far.
func badgeAtSea(progress float64) badge {
	if progress > 0 {
		return badge{"progress", fmt.Sprintf("At sea %d%%", int(progress*100+0.5))}
	}
	return badge{"progress", "At sea"}
}

// badgeOut is "Out 26 Nov" (short enough for a phone poster's badge), or
// "Not out yet" when the date isn't known.
func badgeOut(atMs int64, zone *time.Location) badge {
	if atMs <= 0 {
		return badgeNotOutYet
	}
	return badge{"idle", "Out " + time.UnixMilli(atMs).In(zone).Format("2 Jan")}
}

// say sets a card's badge from the vocabulary.
func say(c *apigen.LibraryCard, b badge) {
	c.Tone, c.Badge = b.tone, b.word
}

// sayCount is a collection's count ("All 3", "2 of 3"): not a state, so
// not from the vocabulary.
func sayCount(c *apigen.LibraryCard, tone apigen.LibraryCardTone, words string) {
	c.Tone, c.Badge = tone, words
}

// quiet takes "● Here" off the cards of the library's own rows: the usual
// case says nothing, and only what is wanted, moving or not out yet does.
func quiet(cards []apigen.LibraryCard) []apigen.LibraryCard {
	for i := range cards {
		if cards[i].Badge == badgeHere.word {
			cards[i].Badge = ""
		}
	}
	return cards
}
