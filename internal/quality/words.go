package quality

import "fmt"

// Words says a quality in plain words: "1080p web", "4K Blu-ray",
// "720p TV" (field notes items 103 and 92, and F19's digest). A name it
// doesn't know is returned as it is; an empty name stays empty.
//
// web/src/lib/qualityWords.ts says the same; both are tested against
// testdata/quality-words.json.
func Words(name string) string {
	if name == "" {
		return ""
	}
	q, ok := ByName(name)
	if !ok {
		return name
	}
	switch q.Modifier {
	case ModBRDisk:
		return "Blu-ray disc"
	case ModRawHD:
		return "Raw HD TV"
	case ModScreener:
		return "DVD screener"
	case ModRegional:
		return "Regional DVD"
	}
	switch q.Source {
	case SourceCam:
		return "Cam"
	case SourceTelesync:
		return "Telesync"
	case SourceTelecine:
		return "Telecine"
	case SourceWorkprint:
		return "Workprint"
	case SourceDVD:
		if q.Modifier == ModRemux {
			return "DVD disc"
		}
		return "DVD"
	case SourceTV:
		if q.Resolution <= 480 {
			return "SD TV"
		}
		return res(q.Resolution) + " TV"
	case SourceWebDL, SourceWebRip:
		return res(q.Resolution) + " web"
	case SourceBluray:
		if q.Modifier == ModRemux {
			return res(q.Resolution) + " Blu-ray remux"
		}
		return res(q.Resolution) + " Blu-ray"
	}
	return "Unknown quality"
}

func res(r int) string {
	if r >= 2160 {
		return "4K"
	}
	return fmt.Sprintf("%dp", r)
}
