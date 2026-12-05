// Package ffprobedata holds recorded ffprobe output (see README.md): what
// the parser tests assert and what the fake ffprobe answers with. No real
// media was read to make it.
package ffprobedata

import "embed"

// FS has every recording: "sdr-1080p-h264.json" and the rest.
//
//go:embed *.json
var FS embed.FS
