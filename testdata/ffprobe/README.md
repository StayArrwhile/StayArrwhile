# Recorded ffprobe output

What `ffprobe -v error -print_format json -show_format -show_streams -- FILE` prints for the kinds of
file StayArrwhile has to tell apart. The parser tests (`internal/mediainfo`) assert each one's facts, and
the fake ffprobe used by development, the integration tests and the e2e suite answers with them
(`internal/mediainfo/fakeprobe`, `cmd/stayarrwhile/faketools.go`).

**No real media was read to make these.** They were written by hand in ffprobe's output shape (field
names and values as ffprobe 6.1 prints them: `codec_name`, `profile`, `pix_fmt`, `color_transfer`,
`color_primaries`, `channel_layout`, `disposition`, `side_data_list` with its "DOVI configuration
record", and string-typed `duration`, `size` and `bits_per_raw_sample`). The titles, paths, sizes and
tags are made up. Never record from the owner's library.

| File | What it is | The facts it must give |
|---|---|---|
| `sdr-1080p-h264.json` | A 1080p WEB-DL | H.264, 8-bit, SDR, DD+ 5.1, no subtitles |
| `hdr10-2160p-hevc.json` | A 2160p Blu-ray encode, 3840×1608 | HEVC, 10-bit, HDR10 (PQ in BT.2020), DTS-HD MA 5.1, PGS English |
| `dv-profile5-2160p.json` | A 2160p WEB-DL in Dolby Vision profile 5 | Dolby Vision only (no HDR10 base layer), DD+ 5.1 Atmos, SRT English and English SDH |
| `dv-profile8-2160p.json` | A 2160p remux in Dolby Vision profile 8.1 | Dolby Vision and HDR10, TrueHD 7.1 Atmos and DD 5.1, PGS English and a forced track |
| `truehd-atmos-1080p.json` | A 1080p remux | H.264, SDR, TrueHD 7.1 Atmos, a DD 2.0 commentary |
| `multi-audio.json` | A 1080p Blu-ray encode with many tracks | DTS-HD MA 5.1 English, DD 5.1 French and German, an AAC 2.0 commentary; forced, plain and SDH English subtitles, French, forced German, an untagged ASS track; cover art that isn't the picture |
| `broken.json` | A file ffprobe can't read | Not ffprobe's JSON: a record of its exit code, stdout and stderr (`{path}` stands for the file) |

`embed.go` makes the recordings available to the fake ffprobe (the `ffprobedata` package); it holds no
code beyond that.

Add a file here when a new kind of file needs telling apart; the corpus only grows.
