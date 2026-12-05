package sonarrv3

import (
	"encoding/json"

	"github.com/stayarrwhile/stayarrwhile/internal/compat/sonarrfmt"
	"github.com/stayarrwhile/stayarrwhile/internal/quality"
)

// Sonarr numbers four qualities differently from Radarr (StayArrwhile's
// catalogue); Radarr-only qualities get ids Sonarr never uses (1100+).
var toSonarr = map[int]int{
	quality.Bluray480p.ID: 13, quality.Bluray576p.ID: 22, quality.Remux1080p.ID: 20, quality.Remux2160p.ID: 21,
}

var sonarrQualities = map[int]bool{
	quality.Unknown.ID: true, quality.SDTV.ID: true, quality.DVD.ID: true, quality.WEBDL1080p.ID: true, quality.HDTV720p.ID: true,
	quality.WEBDL720p.ID: true, quality.Bluray720p.ID: true, quality.Bluray1080p.ID: true, quality.WEBDL480p.ID: true,
	quality.HDTV1080p.ID: true, quality.RawHD.ID: true, quality.WEBRip480p.ID: true, quality.Bluray480p.ID: true,
	quality.WEBRip720p.ID: true, quality.WEBRip1080p.ID: true, quality.HDTV2160p.ID: true, quality.WEBRip2160p.ID: true,
	quality.WEBDL2160p.ID: true, quality.Bluray2160p.ID: true, quality.Remux1080p.ID: true, quality.Remux2160p.ID: true,
	quality.Bluray576p.ID: true,
}

// SonarrID maps a quality to Sonarr's id.
func SonarrID(id int) int {
	if s, ok := toSonarr[id]; ok {
		return s
	}
	if !sonarrQualities[id] && id < 1000 {
		return 1100 + id
	}
	return id
}

// FromSonarrID maps Sonarr's id back.
func FromSonarrID(id int) int {
	for ours, s := range toSonarr {
		if s == id {
			return ours
		}
	}
	if id >= 1100 && id < 1200 {
		return id - 1100
	}
	return id
}

// sourceName is Sonarr's source for a quality.
func sourceName(q quality.Quality) string {
	switch {
	case q.Modifier == quality.ModRawHD:
		return "televisionRaw"
	case q.Modifier == quality.ModRemux && q.Source == quality.SourceBluray:
		return "blurayRaw"
	}
	switch q.Source {
	case quality.SourceTV:
		return "television"
	case quality.SourceWebDL:
		return "web"
	case quality.SourceWebRip:
		return "webRip"
	case quality.SourceDVD:
		return "dvd"
	case quality.SourceBluray:
		return "bluray"
	}
	return "unknown"
}

func qualityJSON(q quality.Quality) map[string]any {
	name := q.Name
	switch q.ID {
	case quality.Remux1080p.ID:
		name = "Bluray-1080p Remux"
	case quality.Remux2160p.ID:
		name = "Bluray-2160p Remux"
	}
	return map[string]any{"id": SonarrID(q.ID), "name": name, "source": sourceName(q), "resolution": q.Resolution}
}

func qualityModel(qid int64, rev quality.Revision) map[string]any {
	q, _ := quality.ByID(int(qid))
	return map[string]any{"quality": qualityJSON(q), "revision": map[string]any{"version": max(rev.Version, 1), "real": rev.Real, "isRepack": rev.IsRepack}}
}

// translate rewrites quality ids (and, for custom formats, source values)
// in a JSON document between Sonarr's numbering and StayArrwhile's.
func translate(body []byte, toRadarr, formats bool) []byte {
	var v any
	if len(body) == 0 || json.Unmarshal(body, &v) != nil {
		return body
	}
	mapID := SonarrID
	if toRadarr {
		mapID = FromSonarrID
	}
	var walk func(x any, parentKey string) any
	walk = func(x any, parentKey string) any {
		switch t := x.(type) {
		case map[string]any:
			if parentKey == "quality" {
				if id, ok := t["id"].(float64); ok {
					t["id"] = float64(mapID(int(id)))
				}
				if !toRadarr {
					if id, ok := t["id"].(float64); ok {
						if q, ok := quality.ByID(FromSonarrID(int(id))); ok {
							t["source"] = sourceName(q)
							delete(t, "modifier")
						}
					}
				}
			}
			if c, ok := t["cutoff"].(float64); ok && c < 1000 {
				t["cutoff"] = float64(mapID(int(c)))
			}
			if specs, ok := t["specifications"].([]any); ok && formats {
				if toRadarr {
					t["specifications"] = sonarrfmt.SpecsToRadarr(specs)
				} else {
					t["specifications"] = sonarrfmt.SpecsToSonarr(specs)
				}
			}
			for k, val := range t {
				t[k] = walk(val, k)
			}
			return t
		case []any:
			for i := range t {
				t[i] = walk(t[i], parentKey)
			}
			return t
		}
		return x
	}
	v = walk(v, "")
	out, err := json.Marshal(v)
	if err != nil {
		return body
	}
	return out
}
