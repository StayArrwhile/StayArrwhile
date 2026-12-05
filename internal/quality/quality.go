// Package quality is the catalogue of release qualities shared by the
// parser and the decision engine. IDs and names follow Radarr so profiles
// synced by Recyclarr and imported from Radarr line up; Sonarr's names are
// accepted as aliases.
package quality

import "strings"

// Source is where a release came from.
type Source string

// Sources, lowest fidelity first.
const (
	SourceUnknown   Source = "unknown"
	SourceCam       Source = "cam"
	SourceTelesync  Source = "telesync"
	SourceTelecine  Source = "telecine"
	SourceWorkprint Source = "workprint"
	SourceDVD       Source = "dvd"
	SourceTV        Source = "tv"
	SourceWebDL     Source = "webdl"
	SourceWebRip    Source = "webrip"
	SourceBluray    Source = "bluray"
)

// Modifier refines a source.
type Modifier string

// Modifiers.
const (
	ModNone     Modifier = ""
	ModRegional Modifier = "regional"
	ModScreener Modifier = "screener"
	ModRawHD    Modifier = "rawhd"
	ModBRDisk   Modifier = "brdisk"
	ModRemux    Modifier = "remux"
)

// Quality is one entry of the catalogue.
type Quality struct {
	ID         int      `json:"id"`
	Name       string   `json:"name"`
	Source     Source   `json:"source"`
	Resolution int      `json:"resolution"`
	Modifier   Modifier `json:"modifier"`
}

// The catalogue (Radarr IDs).
var (
	Unknown     = Quality{0, "Unknown", SourceUnknown, 0, ModNone}
	SDTV        = Quality{1, "SDTV", SourceTV, 480, ModNone}
	DVD         = Quality{2, "DVD", SourceDVD, 480, ModNone}
	WEBDL1080p  = Quality{3, "WEBDL-1080p", SourceWebDL, 1080, ModNone}
	HDTV720p    = Quality{4, "HDTV-720p", SourceTV, 720, ModNone}
	WEBDL720p   = Quality{5, "WEBDL-720p", SourceWebDL, 720, ModNone}
	Bluray720p  = Quality{6, "Bluray-720p", SourceBluray, 720, ModNone}
	Bluray1080p = Quality{7, "Bluray-1080p", SourceBluray, 1080, ModNone}
	WEBDL480p   = Quality{8, "WEBDL-480p", SourceWebDL, 480, ModNone}
	HDTV1080p   = Quality{9, "HDTV-1080p", SourceTV, 1080, ModNone}
	RawHD       = Quality{10, "Raw-HD", SourceTV, 1080, ModRawHD}
	WEBRip480p  = Quality{12, "WEBRip-480p", SourceWebRip, 480, ModNone}
	WEBRip720p  = Quality{14, "WEBRip-720p", SourceWebRip, 720, ModNone}
	WEBRip1080p = Quality{15, "WEBRip-1080p", SourceWebRip, 1080, ModNone}
	HDTV2160p   = Quality{16, "HDTV-2160p", SourceTV, 2160, ModNone}
	WEBRip2160p = Quality{17, "WEBRip-2160p", SourceWebRip, 2160, ModNone}
	WEBDL2160p  = Quality{18, "WEBDL-2160p", SourceWebDL, 2160, ModNone}
	Bluray2160p = Quality{19, "Bluray-2160p", SourceBluray, 2160, ModNone}
	Bluray480p  = Quality{20, "Bluray-480p", SourceBluray, 480, ModNone}
	Bluray576p  = Quality{21, "Bluray-576p", SourceBluray, 576, ModNone}
	BRDisk      = Quality{22, "BR-DISK", SourceBluray, 1080, ModBRDisk}
	DVDR        = Quality{23, "DVD-R", SourceDVD, 480, ModRemux}
	Workprint   = Quality{24, "WORKPRINT", SourceWorkprint, 0, ModNone}
	Cam         = Quality{25, "CAM", SourceCam, 0, ModNone}
	Telesync    = Quality{26, "TELESYNC", SourceTelesync, 0, ModNone}
	Telecine    = Quality{27, "TELECINE", SourceTelecine, 0, ModNone}
	DVDSCR      = Quality{28, "DVDSCR", SourceDVD, 480, ModScreener}
	Regional    = Quality{29, "REGIONAL", SourceDVD, 480, ModRegional}
	Remux1080p  = Quality{30, "Remux-1080p", SourceBluray, 1080, ModRemux}
	Remux2160p  = Quality{31, "Remux-2160p", SourceBluray, 2160, ModRemux}
)

// All lists every quality in the default ranking order (worst first).
var All = []Quality{
	Unknown, Workprint, Cam, Telesync, Telecine, Regional, DVDSCR, SDTV, DVD, DVDR,
	WEBDL480p, WEBRip480p, Bluray480p, Bluray576p,
	HDTV720p, WEBDL720p, WEBRip720p, Bluray720p,
	HDTV1080p, WEBDL1080p, WEBRip1080p, Bluray1080p, Remux1080p,
	HDTV2160p, WEBDL2160p, WEBRip2160p, Bluray2160p, Remux2160p,
	BRDisk, RawHD,
}

var (
	byID   = map[int]Quality{}
	byName = map[string]Quality{}
)

func init() {
	for _, q := range All {
		byID[q.ID] = q
		byName[strings.ToLower(q.Name)] = q
	}
	// Sonarr's names for the same qualities.
	for alias, q := range map[string]Quality{
		"bluray-1080p remux": Remux1080p, "bluray-2160p remux": Remux2160p,
		"rawhd": RawHD, "brdisk": BRDisk, "dvdr": DVDR, "ts": Telesync, "tc": Telecine,
	} {
		byName[alias] = q
	}
}

// ByID returns the quality with id.
func ByID(id int) (Quality, bool) {
	q, ok := byID[id]
	return q, ok
}

// ByName returns the quality with name (Radarr or Sonarr spelling, any case).
func ByName(name string) (Quality, bool) {
	q, ok := byName[strings.ToLower(strings.TrimSpace(name))]
	return q, ok
}

// Find returns the quality for a source, resolution and modifier.
func Find(src Source, res int, mod Modifier) Quality {
	for _, q := range All {
		if q.Source == src && q.Resolution == res && q.Modifier == mod {
			return q
		}
	}
	return Unknown
}

// Revision is a release's version and proper/repack/real markers.
type Revision struct {
	Version  int  `json:"version"`
	Real     int  `json:"real"`
	IsRepack bool `json:"isRepack"`
}

// Compare orders revisions: higher version first, then real.
func (r Revision) Compare(o Revision) int {
	switch {
	case r.Version != o.Version:
		return sign(r.Version - o.Version)
	case r.Real != o.Real:
		return sign(r.Real - o.Real)
	}
	return 0
}

func sign(n int) int {
	switch {
	case n > 0:
		return 1
	case n < 0:
		return -1
	}
	return 0
}
