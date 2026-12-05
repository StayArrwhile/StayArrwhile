package library

import (
	"context"
	"strconv"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
)

// An artist MusicBrainz no longer has (merged into another artist, or
// removed) is a fact about the artist, not a refresh that failed: it was
// logged as an error at every refresh, the scheduled one asked again every
// night, and the artist's page said nothing. Now it's noted once (the
// refresh job logs it at WARN), the scheduled refresh leaves the artist
// alone, the artist's page says so, and the artist's own Refresh asks
// MusicBrainz again (and clears the note when it answers).

// GoneNote is what the artist's page says while MusicBrainz no longer has it.
const GoneNote = "MusicBrainz no longer has this artist, so its albums aren't refreshed. " +
	"If it was merged into another artist, add that one and remove this one; Refresh asks MusicBrainz again."

// mbGone is the note, kept per artist in settings (no migration): the
// MusicBrainz id it was about, so a re-added artist starts clean.
type mbGone struct {
	MBID string `json:"mbid"`
	At   int64  `json:"at"`
}

func goneKey(artistID int64) string { return "music.gone." + strconv.FormatInt(artistID, 10) }

// Gone reports whether MusicBrainz no longer had the artist when last asked.
func (m *Music) Gone(ctx context.Context, ar dbgen.Artist) bool {
	var g mbGone
	if err := m.Settings.LoadJSON(ctx, goneKey(ar.ID), &g); err != nil {
		return false
	}
	return g.MBID != "" && g.MBID == ar.Mbid
}

// MarkGone notes that MusicBrainz no longer has the artist. news is false
// when it was noted already.
func (m *Music) MarkGone(ctx context.Context, ar dbgen.Artist) (news bool, err error) {
	if m.Gone(ctx, ar) {
		return false, nil
	}
	return true, m.Settings.SaveJSON(ctx, goneKey(ar.ID), mbGone{MBID: ar.Mbid, At: m.Clock.Now().UnixMilli()})
}

// ClearGone forgets the note: MusicBrainz answered for the artist again.
func (m *Music) ClearGone(ctx context.Context, ar dbgen.Artist) error {
	if !m.Gone(ctx, ar) {
		return nil
	}
	return m.Settings.SaveJSON(ctx, goneKey(ar.ID), mbGone{})
}
