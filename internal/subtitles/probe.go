package subtitles

import (
	"context"

	"github.com/stayarrwhile/stayarrwhile/internal/mediainfo"
)

// Since v0.3.2 the ffprobe runner, its parse and the stored shape live in
// internal/mediainfo, shared with the file facts: one runner, one shape,
// and one reader and writer (FactsReader) for media_files.mediainfo_json.
// The names below are kept for the code and tests that grew up with them.

// Track is an embedded subtitle track.
type Track = mediainfo.Track

// Probe is what ffprobe says about a video.
type Probe = mediainfo.Facts

// Prober reads a video's streams.
type Prober = mediainfo.Prober

// ErrToolMissing means ffprobe or the sync tool isn't installed.
var ErrToolMissing = mediainfo.ErrToolMissing

// FFprobe runs the ffprobe binary.
type FFprobe = mediainfo.FFprobe

// ParseFFprobe reads "ffprobe -print_format json -show_streams -show_format".
func ParseFFprobe(b []byte) (Probe, error) { return mediainfo.Parse(b) }

// FactsReader makes sure a library file's stored facts are the file's own
// and returns them (filefacts.Service): it reads the file with ffprobe
// unless it was read as it is now, and stores what it found. A file ffprobe
// can't read comes back with ProbeError set, not as an error; the error is
// ErrToolMissing when ffprobe isn't installed.
type FactsReader interface {
	Read(ctx context.Context, mediaFileID int64) (mediainfo.Facts, error)
}
