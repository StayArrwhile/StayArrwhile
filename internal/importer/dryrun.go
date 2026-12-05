package importer

import (
	"context"
	"fmt"
	"path/filepath"

	"github.com/stayarrwhile/stayarrwhile/internal/audio"
	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
)

// AlbumFolder is a folder of audio files read the way an album import reads
// them, for a dry run (phase 8): names, tags and lengths only. Reading opens
// files read-only and never changes, moves or writes anything.
type AlbumFolder struct {
	Dir      string
	files    []audioFile // readable ones
	Problems []string    // unreadable files and why
	All      int         // audio files seen
}

// ReadAlbumFolder reads the audio files under dir with reader.
func ReadAlbumFolder(ctx context.Context, reader audio.Reader, dir string) (*AlbumFolder, error) {
	files, _, err := (&Importer{Audio: reader}).audioFiles(ctx, dir)
	if err != nil {
		return nil, err
	}
	af := &AlbumFolder{Dir: dir, All: len(files)}
	for _, f := range files {
		if f.err != nil {
			af.Problems = append(af.Problems, fmt.Sprintf("%s (%v)", filepath.Base(f.path), f.err))
			continue
		}
		af.files = append(af.files, f)
	}
	return af, nil
}

// Infos returns what was read from each readable file.
func (a *AlbumFolder) Infos() []audio.Info {
	out := make([]audio.Info, 0, len(a.files))
	for _, f := range a.files {
		out = append(out, f.info)
	}
	return out
}

// Candidate is one edition (a MusicBrainz release with its tracks) to match
// the folder against. Track IDs must be unique across candidates.
type Candidate struct {
	Release dbgen.AlbumRelease
	Tracks  []dbgen.Track
}

// DryRun is how an import would see the folder.
type DryRun struct {
	Match AlbumMatch `json:"match"`
	// WouldImport: the best edition clears the thresholds an import needs to
	// go ahead on its own (else it would wait in Needs you).
	WouldImport bool `json:"wouldImport"`
	Weakest     int  `json:"weakest"` // the weakest track's score
	Editions    int  `json:"editions"`
}

// Match scores the folder against every candidate with the import's own
// matcher and keeps the edition the files fit best. ok is false when there
// are no readable files or no candidate with tracks.
func (a *AlbumFolder) Match(cands []Candidate) (DryRun, bool) {
	if len(a.files) == 0 {
		return DryRun{}, false
	}
	var best *releaseMatch
	n := 0
	for _, c := range cands {
		if len(c.Tracks) == 0 {
			continue
		}
		n++
		m := matchRelease(a.files, c.Release, c.Tracks)
		if best == nil || m.conf > best.conf {
			mc := m
			best = &mc
		}
	}
	if best == nil {
		return DryRun{Editions: n}, false
	}
	low := best.conf < MatchThreshold || best.weakest < TrackThreshold || len(best.pairs) == 0
	return DryRun{Match: best.compare(a.files, a.Dir), WouldImport: !low, Weakest: best.weakest, Editions: n}, true
}
