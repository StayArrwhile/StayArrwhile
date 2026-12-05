// Package sonarrfmt translates Sonarr's custom-format conditions to the
// Radarr shape StayArrwhile stores, and back: the Sonarr API and the *arr
// import both use it.
package sonarrfmt

// Sonarr's custom-format source values against Radarr's.
var (
	sourceToRadarr = map[int]int{0: 0, 1: 6, 2: 6, 3: 7, 4: 8, 5: 5, 6: 9, 7: 9}
	sourceToSonarr = map[int]int{0: 0, 6: 1, 7: 3, 8: 4, 5: 5, 9: 6, 1: 0, 2: 0, 3: 0, 4: 0}
)

func asList(v any) []any {
	l, _ := v.([]any)
	return l
}

// Sonarr's sources include the raw ones (Television Raw 2, Bluray Raw 7),
// which Radarr, and so StayArrwhile, express as a quality modifier on a
// source (Raw-HD 3, Remux 5). Mapping Bluray Raw to Bluray made a remux
// format match every Bluray encode, and Sonarr's Bluray (no remuxes) match
// remuxes; and it read back as Bluray, so Recyclarr saw a change on every
// sync (field notes item 133, R9-7). Required conditions translate exactly
// both ways; a non-required raw source still maps to its plain source.
const (
	sonarrTV, sonarrTVRaw, sonarrBluray, sonarrBlurayRaw = 1, 2, 6, 7
	radarrTV, radarrBluray                               = 6, 9
	modRawHD, modRemux                                   = 3, 5
	specSource, specModifier                             = "SourceSpecification", "QualityModifierSpecification"
)

func specValue(m map[string]any) (int, bool) {
	for _, f := range asList(m["fields"]) {
		if fm, ok := f.(map[string]any); ok && (fm["name"] == "value" || fm["name"] == nil) {
			if n, ok := fm["value"].(float64); ok {
				return int(n), true
			}
		}
	}
	return 0, false
}

func setSpecValue(m map[string]any, v int) {
	for _, f := range asList(m["fields"]) {
		if fm, ok := f.(map[string]any); ok && (fm["name"] == "value" || fm["name"] == nil) {
			fm["value"] = float64(v)
		}
	}
}

func flag(m map[string]any, k string) bool { b, _ := m[k].(bool); return b }

// SpecsToRadarr translates a Sonarr format's conditions for storing.
func SpecsToRadarr(specs []any) []any {
	out := make([]any, 0, len(specs))
	for _, s := range specs {
		m, ok := s.(map[string]any)
		v, has := specValue(m)
		if !ok || m["implementation"] != specSource || !has {
			out = append(out, s)
			continue
		}
		req, neg := flag(m, "required"), flag(m, "negate")
		switch {
		case req && (v == sonarrBlurayRaw || v == sonarrTVRaw):
			// Every remux is a Bluray, and every Raw-HD a TV source: the
			// modifier alone says it.
			m["implementation"] = specModifier
			setSpecValue(m, map[int]int{sonarrBlurayRaw: modRemux, sonarrTVRaw: modRawHD}[v])
			out = append(out, m)
		case req && !neg && (v == sonarrBluray || v == sonarrTV):
			// Sonarr's Bluray (or Television) leaves out the raw ones.
			setSpecValue(m, sourceToRadarr[v])
			mod, what := modRemux, "remux"
			if v == sonarrTV {
				mod, what = modRawHD, "Raw-HD"
			}
			name, _ := m["name"].(string)
			out = append(out, m, map[string]any{"name": name + " (not " + what + ")", "implementation": specModifier,
				"negate": true, "required": true, "fields": []any{map[string]any{"name": "value", "value": float64(mod)}}})
		default:
			setSpecValue(m, sourceToRadarr[v])
			out = append(out, m)
		}
	}
	return out
}

// SpecsToSonarr translates stored conditions back to Sonarr's shape: the
// reverse of SpecsToRadarr, so a format reads back as it was sent.
func SpecsToSonarr(specs []any) []any {
	requiredSource := map[int]bool{}
	for _, s := range specs {
		if m, ok := s.(map[string]any); ok && m["implementation"] == specSource && flag(m, "required") && !flag(m, "negate") {
			if v, ok := specValue(m); ok {
				requiredSource[v] = true
			}
		}
	}
	out := make([]any, 0, len(specs))
	for _, s := range specs {
		m, ok := s.(map[string]any)
		v, has := specValue(m)
		if !ok || !has {
			out = append(out, s)
			continue
		}
		switch m["implementation"] {
		case specSource:
			setSpecValue(m, sourceToSonarr[v])
		case specModifier:
			switch {
			case flag(m, "required") && flag(m, "negate") && ((v == modRemux && requiredSource[radarrBluray]) || (v == modRawHD && requiredSource[radarrTV])):
				continue // the "not remux" half of Sonarr's Bluray
			case flag(m, "required") && (v == modRemux || v == modRawHD):
				m["implementation"] = specSource
				setSpecValue(m, map[int]int{modRemux: sonarrBlurayRaw, modRawHD: sonarrTVRaw}[v])
			}
		}
		out = append(out, m)
	}
	return out
}
