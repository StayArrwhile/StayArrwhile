package testfakes

import (
	"fmt"
	"strconv"
	"time"
)

func hours(n int) time.Duration { return time.Duration(n) * time.Hour }

// AlbumSpec describes a fake album download: synthetic FLAC files with
// tags, named "01 - Title.flac".
type AlbumSpec struct {
	Artist, Album string
	Year          int
	Tracks        []MBTrack
	SampleRate    int // default 44100
	BitDepth      int // default 16
	// Edit changes one track's tags or length before it is written
	// (mislabelled or wrong-edition downloads).
	Edit func(i int, t *MBTrack, tags []AudioTag) []AudioTag
	// Folder puts the files under a sub-folder (e.g. "CD1").
	Folder string
}

// AlbumFiles returns the torrent files of an album download.
func AlbumFiles(s AlbumSpec) []TorrentFile {
	out := make([]TorrentFile, 0, len(s.Tracks))
	for i, t := range s.Tracks {
		tags := []AudioTag{{"TITLE", t.Title}, {"ARTIST", s.Artist}, {"ALBUMARTIST", s.Artist}, {"ALBUM", s.Album},
			{"TRACKNUMBER", strconv.Itoa(i + 1)}, {"TRACKTOTAL", strconv.Itoa(len(s.Tracks))}, {"DISCNUMBER", "1"},
			{"DATE", strconv.Itoa(s.Year)}}
		if s.Edit != nil {
			tags = s.Edit(i, &t, tags)
		}
		title := t.Title
		for _, tg := range tags {
			if tg.Key == "TITLE" {
				title = tg.Value
			}
		}
		data := FLAC(FLACSpec{SampleRate: s.SampleRate, BitsPerSample: s.BitDepth, DurationMs: t.TrackMs(), Tags: tags})
		p := fmt.Sprintf("%02d - %s.flac", i+1, safeName(title))
		if s.Folder != "" {
			p = s.Folder + "/" + p
		}
		out = append(out, TorrentFile{Path: p, Size: int64(len(data)), Content: data})
	}
	return out
}

func safeName(s string) string {
	b := []rune{}
	for _, r := range s {
		switch r {
		case '/', '\\', ':', '*', '?', '"', '<', '>', '|':
			continue
		}
		b = append(b, r)
	}
	return string(b)
}

// AlbumReleases are the dev fakes' music releases (phase 8): Brightwater
// in 24/96 (imports 11/11), a Glass Weather whose files are another
// album's (low confidence → Needs you), a discography pack (rejected) and
// Nightswimmer, out Wed 25 Nov.
func AlbumReleases() []Release {
	bright := AlbumFiles(AlbumSpec{Artist: "Brightwater", Album: "Brightwater", Year: 2026, Tracks: BrightwaterTracks, SampleRate: 96000, BitDepth: 24})
	// Glass Weather's name, Tidewater's tracks: the titles and lengths don't line up.
	wrong := AlbumFiles(AlbumSpec{Artist: "The Northern Arc", Album: "Glass Weather", Year: 2022, Tracks: tideTracks})
	night := AlbumFiles(AlbumSpec{Artist: "The Northern Arc", Album: "Nightswimmer", Year: 2026, Tracks: nightTracks})
	return []Release{
		{Title: "Brightwater-Brightwater-24BIT-96KHZ-WEB-FLAC-2026-GRP", Size: 1800 << 20, Age: hours(3), Seeders: 25, Category: 3040, Files: bright},
		{Title: "Brightwater-Brightwater-WEB-2026-GRP", Size: 110 << 20, Age: hours(5), Seeders: 40, Category: 3010,
			Files: []TorrentFile{{Path: "01 - Brightwater.mp3", Size: 9 << 20}}},
		{Title: "The Northern Arc - Glass Weather (2022) [FLAC]", Size: 290 << 20, Age: hours(200), Seeders: 8, Category: 3040, Files: wrong},
		{Title: "The Northern Arc - Discography 2016-2024 (Lowland Static, Copper Wire Hymns, Tidewater, Glass Weather, Live at Pier Hall) [FLAC]", Size: 2200 << 20, Age: hours(900), Seeders: 30, Category: 3040},
		{Title: "The_Northern_Arc-Nightswimmer-WEB-FLAC-2026-GRP", Size: 310 << 20, Age: hours(1), Seeders: 50, Category: 3040, Files: night},
		// The rest of the fixture library (dev and e2e scenes): keep these after
		// the five above, which tests index.
		{Title: "The Northern Arc - Lowland Static (2016) [FLAC 16-44] [CD]", Size: 290 << 20, Age: hours(4000), Seeders: 12, Category: 3040,
			Files: AlbumFiles(AlbumSpec{Artist: "The Northern Arc", Album: "Lowland Static", Year: 2016, Tracks: lowlandTracks})},
		{Title: "The_Northern_Arc-Copper_Wire_Hymns-CD-FLAC-2018-GRP", Size: 310 << 20, Age: hours(3000), Seeders: 9, Category: 3040,
			Files: AlbumFiles(AlbumSpec{Artist: "The Northern Arc", Album: "Copper Wire Hymns", Year: 2018, Tracks: copperTracks})},
		{Title: "The Northern Arc - Glass Weather (2022) [FLAC 24-96] [WEB]", Size: 1100 << 20, Age: hours(2000), Seeders: 21, Category: 3040,
			Files: AlbumFiles(AlbumSpec{Artist: "The Northern Arc", Album: "Glass Weather", Year: 2022, Tracks: glassTracks, SampleRate: 96000, BitDepth: 24})},
		{Title: "The Northern Arc - Tidewater (2020) [MP3 320]", Size: 85 << 20, Age: hours(2500), Seeders: 30, Category: 3010,
			Files: albumMP3("The Northern Arc", "Tidewater", tideTracks)},
		{Title: "Moth & Lantern - Moth & Lantern (2026) [FLAC 16-44]", Size: 410 << 20, Age: hours(200), Seeders: 18, Category: 3040,
			Files: AlbumFiles(AlbumSpec{Artist: "Moth & Lantern", Album: "Moth & Lantern", Year: 2026, Tracks: mothTracks})},
	}
}

// albumMP3 makes an MP3 320 album of silent CBR files (full length, about
// 9.6 MB a track).
func albumMP3(artist, album string, ts []MBTrack) []TorrentFile {
	out := make([]TorrentFile, 0, len(ts))
	for i, t := range ts {
		data := MP3(MP3Spec{Kbps: 320, DurationMs: t.TrackMs(), Tags: []AudioTag{{"TIT2", t.Title}, {"TPE1", artist}, {"TPE2", artist},
			{"TALB", album}, {"TRCK", strconv.Itoa(i+1) + "/" + strconv.Itoa(len(ts))}}})
		out = append(out, TorrentFile{Path: fmt.Sprintf("%02d - %s.mp3", i+1, safeName(t.Title)), Size: int64(len(data)), Content: data})
	}
	return out
}
