package app_test

import (
	"strings"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/library"
	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
)

// An artist MusicBrainz no longer has (merged into another, or removed)
// failed its refresh job with an ERROR at every refresh, the nightly one
// asked MusicBrainz again every night, and the artist's page said nothing
// (CI's lanes logged one such ERROR a second for the fixture library's
// artists). It's a fact about the artist: noted once at WARN, the job is
// done, the nightly refresh leaves the artist alone, the page says so, and
// the artist's own Refresh asks again and clears it when MusicBrainz has
// the artist once more.
func TestAnArtistMusicBrainzNoLongerHas(t *testing.T) {
	t.Parallel()
	w := newMusicWorld(t, nil)
	mbid := testfakes.ArtistMBID(2)
	ar := w.addArtist(t, mbid, map[string]any{"search": false})
	id := ar["id"].(float64)
	w.waitArtistReady(t, id, 30*time.Second)
	const warned = "MusicBrainz no longer has this artist"
	warnings := func() int { return strings.Count(w.h.logs.String(), warned) }
	asked := func() int {
		n := 0
		for _, q := range w.mb.Requests() {
			if strings.HasSuffix(q.Path, "/artist/"+mbid) {
				n++
			}
		}
		return n
	}
	summary := func() string { s, _ := w.artist(t, id)["summary"].(string); return s }

	w.mb.Remove(mbid)
	w.clock.Advance(7 * time.Hour) // past the metadata cache
	w.refreshArtist(t, id)         // waitJob fails the test if the job failed
	if n := warnings(); n != 1 {
		t.Fatalf("%d warnings for the artist MusicBrainz no longer has, want 1\n%s", n, filterLogs(w.h.logs))
	}
	if strings.Contains(w.h.logs.String(), `"level":"ERROR"`) {
		t.Errorf("an ERROR was logged for it:\n%s", filterLogs(w.h.logs))
	}
	if s := summary(); !strings.HasPrefix(s, library.GoneNote) {
		t.Errorf("the artist's page says %q, want it to start %q", s, library.GoneNote)
	}

	// The nightly refresh leaves it alone: no question, no second warning.
	before := asked()
	w.clock.Advance(25 * time.Hour)
	w.runJob(t, "refresh_metadata")
	if n := asked() - before; n != 0 || warnings() != 1 {
		t.Errorf("the nightly refresh asked MusicBrainz for it %d times and warned %d times, want 0 and still 1", n, warnings())
	}
	// Its own Refresh asks again; still gone, it says nothing new.
	w.clock.Advance(7 * time.Hour)
	w.refreshArtist(t, id)
	if asked() == before || warnings() != 1 {
		t.Errorf("Refresh: asked %v, %d warnings; want it asked and still one warning", asked() > before, warnings())
	}

	// Back on MusicBrainz: Refresh finds it, and the page's note goes.
	w.mb.Restore(mbid)
	w.clock.Advance(7 * time.Hour)
	w.refreshArtist(t, id)
	if s := summary(); strings.Contains(s, library.GoneNote) {
		t.Errorf("after MusicBrainz has it again the page still says %q", s)
	}
}
