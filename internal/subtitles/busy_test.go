package subtitles

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/itemlock"
	"github.com/stayarrwhile/stayarrwhile/internal/mediainfo"
)

// englishInside is a FactsReader whose every file has an English track.
type englishInside struct{ size int64 }

func (f englishInside) Read(context.Context, int64) (mediainfo.Facts, error) {
	return mediainfo.Facts{V: mediainfo.Version, ProbedAt: 1, Size: f.size,
		Subtitles: []Track{{Index: 2, Lang: "en", Codec: "subrip", Title: "English"}}}, nil
}

// TestABusyTitleCountsWhatItHas: a file's sidecars are recorded only in
// its title's turn (item 156 M-2), and a search doesn't wait for it: the
// import that queued the search may still hold it, or a move. Over the
// class (rule 8), every early return of refresh: what it reports is all
// the file has, so nothing it has is searched for (v0.4.4 step 3's CI: an
// embedded English track this refresh had just recorded was left out of
// what it reported, and searched for); and nothing beside the video is
// recorded until the turn is free.
func TestABusyTitleCountsWhatItHas(t *testing.T) {
	for _, tc := range []struct {
		name string
		has  func(t *testing.T, w *world, r FileRef)
		// rows is how many subtitle rows the busy refresh leaves.
		rows int
	}{
		{"an embedded track this refresh reads", func(t *testing.T, w *world, r FileRef) {
			st, err := os.Stat(r.Path)
			if err != nil {
				t.Fatal(err)
			}
			w.s.Facts = englishInside{size: st.Size()}
		}, 1},
		{"a sidecar not yet recorded", func(t *testing.T, w *world, r FileRef) {
			if err := os.WriteFile(strings.TrimSuffix(r.Path, ".mkv")+".en.srt", []byte("1\n00:00:01,000 --> 00:00:02,000\nAhoy\n\n"), 0o644); err != nil { //nolint:gosec // a test sidecar
				t.Fatal(err)
			}
		}, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			w := newWorld(t)
			w.s.Items, w.s.TurnWait = &itemlock.Locks{}, 200*time.Millisecond
			r := w.addFilm(t, "Bravo", 1)
			tc.has(t, w, r)

			kind, id := r.itemKind()
			unlock := w.s.Items.Lock(kind, id)
			out, err := w.s.process(ctx, r, processOpts{reason: "import"})
			unlock()
			if err != nil || out.Missing != 0 || out.Downloaded != 0 {
				t.Fatalf("with the title busy: %+v, %v", out, err)
			}
			if n := w.prov.nSearches("Bravo"); n != 0 {
				t.Fatalf("with the title busy, the provider was asked %d times for what the file has", n)
			}
			rows, err := w.d.Q.ListSubtitleFiles(ctx, r.MediaFileID)
			if err != nil || len(rows) != tc.rows {
				t.Fatalf("with the title busy, %d rows recorded (want %d): %+v, %v", len(rows), tc.rows, rows, err)
			}

			// Its turn free, the next run records it, and still asks nothing.
			if _, err := w.s.process(ctx, r, processOpts{reason: "schedule"}); err != nil {
				t.Fatal(err)
			}
			rows, _ = w.d.Q.ListSubtitleFiles(ctx, r.MediaFileID)
			if len(rows) != 1 || rows[0].Lang != "en" || w.prov.nSearches("Bravo") != 0 {
				t.Fatalf("with the title free: rows %+v, %d searches", rows, w.prov.nSearches("Bravo"))
			}
		})
	}
}
