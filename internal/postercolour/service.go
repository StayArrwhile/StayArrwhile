package postercolour

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"image"
	"image/color"
	_ "image/jpeg" // TMDB posters
	_ "image/png"
	"log/slog"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/clock"
	"github.com/stayarrwhile/stayarrwhile/internal/db"
	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/jobs"
)

// JobKind works out one poster's colour in the background.
const JobKind = "poster_colour"

// Images fetches artwork into the local cache (metadata/images.Cache).
type Images interface {
	Path(ctx context.Context, size, name string) (string, error)
}

// Service looks up and works out poster colours, once per poster.
type Service struct {
	DB     *db.DB
	Images Images
	Jobs   *jobs.Queue
	Clock  clock.Clock
	Log    *slog.Logger

	mu    sync.Mutex
	asked map[string]time.Time // posters queued lately, so a poster that can't be fetched isn't queued on every Overview load
}

// askAgain is how long a queued poster waits before it is queued again.
const askAgain = 10 * time.Minute

// Tint is a poster's accent, ready for the Overview.
type Tint struct {
	Accent string // #rrggbb, '' = the poster has no usable colour
	Light  string
}

// Register adds the background job.
func (s *Service) Register(q *jobs.Queue) {
	q.Register(jobs.Kind{Name: JobKind, Label: "Poster colour", Pool: "metadata", Handler: s.run})
}

// shouldAsk reports whether the poster's job should be queued now.
func (s *Service) shouldAsk(name string) bool {
	now := s.Clock.Now()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.asked == nil {
		s.asked = map[string]time.Time{}
	}
	if at, ok := s.asked[name]; ok && now.Sub(at) < askAgain {
		return false
	}
	if len(s.asked) > 1000 { // a long-running install: forget the old ones
		s.asked = map[string]time.Time{}
	}
	s.asked[name] = now
	return true
}

// Lookup returns the stored colour of a poster (a TMDB path such as
// /abc.jpg). When it hasn't been worked out yet it queues the job and
// returns false; the Overview picks it up on its next load.
func (s *Service) Lookup(ctx context.Context, poster string) (Tint, bool) {
	name := strings.TrimPrefix(poster, "/")
	if name == "" {
		return Tint{}, false
	}
	row, err := s.DB.Q.GetPosterColour(ctx, name)
	if err == nil {
		return Tint{Accent: row.Accent, Light: row.Light}, true
	}
	if !errors.Is(err, sql.ErrNoRows) {
		s.Log.Warn("read poster colour", "poster", name, "err", err)
		return Tint{}, false
	}
	if s.Jobs != nil && s.shouldAsk(name) {
		if _, _, err := s.Jobs.Enqueue(ctx, JobKind, map[string]string{"poster": name}, jobs.EnqueueOptions{Trigger: jobs.TriggerSystem}); err != nil {
			s.Log.Warn("queue poster colour", "poster", name, "err", err)
		}
	}
	return Tint{}, false
}

func (s *Service) run(ctx context.Context, run *jobs.Run) error {
	var args struct {
		Poster string `json:"poster"`
	}
	if err := run.Args(&args); err != nil {
		return jobs.Permanent(err)
	}
	t, err := s.Work(ctx, args.Poster)
	if err != nil {
		return err
	}
	if t.Accent == "" {
		run.Progress(ctx, 1, "The poster has no clear colour; the house accent stays")
	} else {
		run.Progress(ctx, 1, "Accent "+t.Accent)
	}
	return nil
}

// Work fetches the poster (small size, from the image cache), works out its
// colour and stores it.
func (s *Service) Work(ctx context.Context, name string) (Tint, error) {
	p, err := s.Images.Path(ctx, "w185", name)
	if err != nil {
		return Tint{}, fmt.Errorf("fetch the poster: %w", err)
	}
	t := Tint{}
	if c, ok := decode(p); ok {
		a, l := Clamp(c)
		t = Tint{Accent: Hex(a), Light: Hex(l)}
	}
	if err := s.DB.Q.SavePosterColour(ctx, dbgen.SavePosterColourParams{Path: name, Accent: t.Accent, Light: t.Light,
		At: s.Clock.Now().UnixMilli()}); err != nil {
		return t, fmt.Errorf("save the poster colour: %w", err)
	}
	return t, nil
}

// decode reads the poster's dominant colour; a file that isn't a JPEG or
// PNG, or has no clear colour, gives false.
func decode(path string) (color.RGBA, bool) {
	f, err := os.Open(path) //nolint:gosec // a file in the image cache
	if err != nil {
		return color.RGBA{}, false
	}
	defer func() { _ = f.Close() }()
	img, _, err := image.Decode(f)
	if err != nil {
		return color.RGBA{}, false
	}
	return Dominant(img)
}
