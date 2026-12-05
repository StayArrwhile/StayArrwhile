// Package audio reads what music files say about themselves: codec,
// duration, sample rate, bit depth and tags (title, artist, album, track
// and disc numbers, MusicBrainz ids). It only ever reads: tags are never
// written. Production uses ffprobe (no cgo); a small pure-Go reader for
// FLAC and MP3 (ID3v2/ID3v1) stands in when ffprobe isn't installed and
// in tests.
package audio

import (
	"context"
	"errors"
	"strconv"
	"strings"
)

// Tags are the tags the importer uses.
type Tags struct {
	Title            string `json:"title,omitempty"`
	Artist           string `json:"artist,omitempty"`
	AlbumArtist      string `json:"albumArtist,omitempty"`
	Album            string `json:"album,omitempty"`
	Track            int    `json:"track,omitempty"`
	TrackTotal       int    `json:"trackTotal,omitempty"`
	Disc             int    `json:"disc,omitempty"`
	DiscTotal        int    `json:"discTotal,omitempty"`
	Date             string `json:"date,omitempty"`
	MBTrackID        string `json:"mbTrackId,omitempty"`
	MBRecordingID    string `json:"mbRecordingId,omitempty"`
	MBReleaseID      string `json:"mbReleaseId,omitempty"`
	MBReleaseGroupID string `json:"mbReleaseGroupId,omitempty"`
	MBArtistID       string `json:"mbArtistId,omitempty"`
}

// Info is what a reader found.
type Info struct {
	Codec      string `json:"codec"` // flac | mp3 | aac | alac | vorbis | opus | wav | ape | wavpack | wma
	DurationMs int64  `json:"durationMs"`
	SampleRate int    `json:"sampleRate,omitempty"`
	BitDepth   int    `json:"bitDepth,omitempty"`
	Channels   int    `json:"channels,omitempty"`
	BitRate    int64  `json:"bitRate,omitempty"` // bits per second
	Tags       Tags   `json:"tags"`
	Reader     string `json:"reader"` // ffprobe | native
}

// Reader reads a file's audio facts.
type Reader interface {
	Read(ctx context.Context, path string) (Info, error)
}

// ErrUnsupported means the native reader doesn't know the format.
var ErrUnsupported = errors.New("this audio format needs ffprobe")

// Auto uses ffprobe when it is installed, and the native reader when it
// isn't (or when ffprobe can't read the file).
type Auto struct {
	FF     *FFprobe
	Native Native
}

// Read implements Reader.
func (a Auto) Read(ctx context.Context, path string) (Info, error) {
	if a.FF != nil {
		info, err := a.FF.Read(ctx, path)
		if err == nil {
			return info, nil
		}
		if n, nerr := a.Native.Read(ctx, path); nerr == nil {
			return n, nil
		}
		return Info{}, err
	}
	return a.Native.Read(ctx, path)
}

// setTag applies one key/value in any of the spellings FLAC (Vorbis
// comments), ID3 (TXXX descriptions) and ffprobe use.
func (t *Tags) setTag(key, value string) {
	v := strings.TrimSpace(value)
	if v == "" {
		return
	}
	k := strings.ToLower(strings.TrimSpace(key))
	k = strings.NewReplacer(" ", "_", "-", "_").Replace(k)
	switch k {
	case "title", "tit2":
		t.Title = v
	case "artist", "tpe1":
		t.Artist = v
	case "album_artist", "albumartist", "tpe2":
		t.AlbumArtist = v
	case "album", "talb":
		t.Album = v
	case "track", "tracknumber", "trck":
		t.Track, t.TrackTotal = numberPair(v, t.TrackTotal)
	case "tracktotal", "totaltracks":
		t.TrackTotal = atoi(v)
	case "disc", "discnumber", "tpos":
		t.Disc, t.DiscTotal = numberPair(v, t.DiscTotal)
	case "disctotal", "totaldiscs":
		t.DiscTotal = atoi(v)
	case "date", "year", "tdrc", "tyer", "originaldate":
		if t.Date == "" || k == "date" || k == "tdrc" {
			t.Date = v
		}
	case "musicbrainz_releasetrackid", "musicbrainz_release_track_id":
		t.MBTrackID = v
	case "musicbrainz_trackid", "musicbrainz_track_id", "musicbrainz_recordingid":
		// Picard writes the recording id as MUSICBRAINZ_TRACKID.
		t.MBRecordingID = v
	case "musicbrainz_albumid", "musicbrainz_album_id":
		t.MBReleaseID = v
	case "musicbrainz_releasegroupid", "musicbrainz_release_group_id":
		t.MBReleaseGroupID = v
	case "musicbrainz_artistid", "musicbrainz_artist_id":
		t.MBArtistID = v
	}
}

// numberPair reads "3", "3/11" or "03 of 11".
func numberPair(v string, total int) (int, int) {
	v = strings.TrimSpace(v)
	a, b, ok := strings.Cut(v, "/")
	if !ok {
		a, b, ok = strings.Cut(strings.ToLower(v), " of ")
	}
	n := atoi(a)
	if ok {
		if t := atoi(b); t > 0 {
			total = t
		}
	}
	return n, total
}

func atoi(s string) int {
	n, _ := strconv.Atoi(strings.TrimLeft(strings.TrimSpace(s), "0+"))
	if n == 0 {
		n, _ = strconv.Atoi(strings.TrimSpace(s))
	}
	return n
}
