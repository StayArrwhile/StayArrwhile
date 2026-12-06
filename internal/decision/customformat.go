package decision

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/dlclark/regexp2"

	"github.com/stayarrwhile/stayarrwhile/internal/parser"
	"github.com/stayarrwhile/stayarrwhile/internal/quality"
)

// Spec implementations, named as in Radarr and the TRaSH guides.
const (
	SpecReleaseTitle    = "ReleaseTitleSpecification"
	SpecReleaseGroup    = "ReleaseGroupSpecification"
	SpecSource          = "SourceSpecification"
	SpecResolution      = "ResolutionSpecification"
	SpecQualityModifier = "QualityModifierSpecification"
	SpecLanguage        = "LanguageSpecification"
	SpecEdition         = "EditionSpecification"
	SpecIndexerFlag     = "IndexerFlagSpecification"
	SpecSize            = "SizeSpecification"
	SpecYear            = "YearSpecification"
)

// SpecImplementations lists every supported implementation.
var SpecImplementations = []string{
	SpecReleaseTitle, SpecReleaseGroup, SpecSource, SpecResolution, SpecQualityModifier,
	SpecLanguage, SpecEdition, SpecIndexerFlag, SpecSize, SpecYear,
	SpecBitDepth, SpecSampleRate, SpecAudioSource, SpecReleaseFlag,
}

// FormatSpec is one condition of a custom format.
type FormatSpec struct {
	Name           string  `json:"name"`
	Implementation string  `json:"implementation"`
	Negate         bool    `json:"negate"`
	Required       bool    `json:"required"`
	Value          string  `json:"value,omitempty"` // regex, enum number or language id
	Min            float64 `json:"min,omitempty"`
	Max            float64 `json:"max,omitempty"`
	ExceptLanguage bool    `json:"exceptLanguage,omitempty"`

	re *regexp2.Regexp
}

// CustomFormat is a named set of conditions with a score per profile.
type CustomFormat struct {
	ID                  int          `json:"id"`
	Name                string       `json:"name"`
	IncludeWhenRenaming bool         `json:"includeCustomFormatWhenRenaming"`
	Specs               []FormatSpec `json:"specifications"`
}

// Radarr enum values used by SourceSpecification and friends.
var (
	sourceEnum = map[quality.Source]int{
		quality.SourceUnknown: 0, quality.SourceCam: 1, quality.SourceTelesync: 2, quality.SourceTelecine: 3,
		quality.SourceWorkprint: 4, quality.SourceDVD: 5, quality.SourceTV: 6, quality.SourceWebDL: 7,
		quality.SourceWebRip: 8, quality.SourceBluray: 9,
	}
	modifierEnum = map[quality.Modifier]int{
		quality.ModNone: 0, quality.ModRegional: 1, quality.ModScreener: 2, quality.ModRawHD: 3,
		quality.ModBRDisk: 4, quality.ModRemux: 5,
	}
)

// Indexer flags (Radarr's bit values).
const (
	FlagFreeleech      = 1
	FlagHalfleech      = 2
	FlagDoubleUpload   = 4
	FlagPTPGolden      = 8
	FlagPTPApproved    = 16
	FlagHDBInternal    = 32
	FlagAHDInternal    = 64
	FlagScene          = 128
	FlagFreeleech75    = 256
	FlagFreeleech25    = 512
	FlagAHDUserRelease = 1024
)

// Validate compiles regexes and checks implementations, in plain words.
func (cf *CustomFormat) Validate() error {
	if strings.TrimSpace(cf.Name) == "" {
		return fmt.Errorf("give the custom format a name")
	}
	for i := range cf.Specs {
		s := &cf.Specs[i]
		known := false
		for _, k := range SpecImplementations {
			if s.Implementation == k {
				known = true
			}
		}
		if !known {
			return fmt.Errorf("condition %q uses %q, which StayArrwhile doesn't support", s.Name, s.Implementation)
		}
		switch s.Implementation {
		case SpecReleaseTitle, SpecReleaseGroup, SpecEdition:
			if err := s.compile(); err != nil {
				return fmt.Errorf("condition %q: the pattern doesn't compile: %w", s.Name, err)
			}
		case SpecAudioSource:
			ok := false
			for _, v := range AudioSources {
				if strings.EqualFold(strings.TrimSpace(s.Value), v) {
					ok = true
				}
			}
			if !ok {
				return fmt.Errorf("condition %q: the source must be one of %s", s.Name, strings.Join(AudioSources, ", "))
			}
		case SpecReleaseFlag:
			if !knownReleaseFlag(s.Value) {
				return fmt.Errorf("condition %q: the flag must be one of %s", s.Name, strings.Join(ReleaseFlags, ", "))
			}
		}
	}
	return nil
}

func (s *FormatSpec) compile() error {
	if s.re != nil {
		return nil
	}
	r, err := regexp2.Compile(s.Value, regexp2.IgnoreCase)
	if err != nil {
		return err
	}
	r.MatchTimeout = 250 * time.Millisecond
	s.re = r
	return nil
}

// FormatInput is what custom formats look at.
type FormatInput struct {
	Title     string
	Parsed    parser.Release
	Quality   quality.Quality
	Languages []string
	// OriginalLanguage is the title's original language ("" when unknown):
	// what a language condition's "Original" (-2) means (audit R1-1).
	OriginalLanguage string
	Size             int64
	IndexerFlags     int
}

// matchesRaw evaluates a spec without negation.
func (s *FormatSpec) matchesRaw(in FormatInput) bool {
	if m, ok := musicSpecMatch(s, in); ok {
		return m
	}
	switch s.Implementation {
	case SpecReleaseTitle:
		return s.regexMatch(in.Title)
	case SpecReleaseGroup:
		return in.Parsed.ReleaseGroup != "" && s.regexMatch(in.Parsed.ReleaseGroup)
	case SpecEdition:
		return in.Parsed.Edition != "" && s.regexMatch(in.Parsed.Edition)
	case SpecSource:
		v, _ := strconv.Atoi(s.Value)
		return sourceEnum[in.Quality.Source] == v
	case SpecResolution:
		v, _ := strconv.Atoi(s.Value)
		return in.Quality.Resolution == v
	case SpecQualityModifier:
		v, _ := strconv.Atoi(s.Value)
		return modifierEnum[in.Quality.Modifier] == v
	case SpecLanguage:
		id, _ := strconv.Atoi(s.Value)
		name := LanguageName(id)
		if id == languageOriginal {
			// "Original" is the title's own original language, as in Radarr
			// (audit R1-1). Unknown, it can't be judged either way: neither
			// "Original" nor "Not Original" matches.
			if in.OriginalLanguage == "" {
				return s.Negate
			}
			name = in.OriginalLanguage
		}
		has := false
		for _, l := range in.Languages {
			if l == name {
				has = true
			}
		}
		if s.ExceptLanguage {
			// Matches when the release has any language other than this one.
			for _, l := range in.Languages {
				if l != name {
					return true
				}
			}
			return false
		}
		return has
	case SpecIndexerFlag:
		v, _ := strconv.Atoi(s.Value)
		return v != 0 && in.IndexerFlags&v == v
	case SpecSize:
		if in.Size <= 0 {
			// An unknown size can't be judged either way: neither "over 10
			// GB" nor "not over 10 GB" matches (checkSizeKnown refuses it
			// where a profile scores either).
			return s.Negate
		}
		gb := float64(in.Size) / (1 << 30)
		return gb > s.Min && (s.Max == 0 || gb <= s.Max)
	case SpecYear:
		y := float64(in.Parsed.Year)
		return y >= s.Min && (s.Max == 0 || y <= s.Max)
	case SpecReleaseFlag:
		return releaseFlag(s.Value, in)
	}
	return false
}

// maxFormatText is the most of a name a condition reads, as the parser
// reads at most 1,024 characters: a longer name can't stall a search, nor
// time a pattern out into "no match".
const maxFormatText = 1024

func (s *FormatSpec) regexMatch(text string) bool {
	if s.compile() != nil {
		return false
	}
	if len(text) > maxFormatText {
		text = strings.ToValidUTF8(text[:maxFormatText], "")
	}
	ok, err := s.re.MatchString(text)
	return err == nil && ok
}

// Matches applies the spec with negation.
func (s *FormatSpec) Matches(in FormatInput) bool {
	return s.matchesRaw(in) != s.Negate
}

// Matches applies Radarr's rule: within each implementation group no
// required spec may fail, and at least one spec must pass.
func (cf *CustomFormat) Matches(in FormatInput) bool {
	if len(cf.Specs) == 0 {
		return false
	}
	type group struct{ anyPass, requiredFail bool }
	groups := map[string]*group{}
	order := []string{}
	for i := range cf.Specs {
		s := &cf.Specs[i]
		g, ok := groups[s.Implementation]
		if !ok {
			g = &group{}
			groups[s.Implementation] = g
			order = append(order, s.Implementation)
		}
		pass := s.Matches(in)
		if pass {
			g.anyPass = true
		} else if s.Required {
			g.requiredFail = true
		}
	}
	for _, k := range order {
		g := groups[k]
		if g.requiredFail || !g.anyPass {
			return false
		}
	}
	return true
}

// TitleSpans returns the byte ranges of title matched by the format's
// release-title conditions (for the score preview band).
func (cf *CustomFormat) TitleSpans(title string) [][2]int {
	var out [][2]int
	for i := range cf.Specs {
		s := &cf.Specs[i]
		if s.Implementation != SpecReleaseTitle || s.Negate || s.compile() != nil {
			continue
		}
		m, err := s.re.FindStringMatch(title)
		for err == nil && m != nil {
			// regexp2 indexes runes; convert to byte offsets.
			start := len(string([]rune(title)[:m.Index]))
			end := len(string([]rune(title)[:m.Index+m.Length]))
			if end > start {
				out = append(out, [2]int{start, end})
			}
			m, err = s.re.FindNextMatch(m)
		}
	}
	return out
}

// ScoreFormats returns the formats that match and the total score.
func ScoreFormats(formats []CustomFormat, p Profile, in FormatInput) ([]FormatMatch, int) {
	var out []FormatMatch
	total := 0
	for i := range formats {
		cf := &formats[i]
		if !cf.Matches(in) {
			continue
		}
		sc := p.FormatScores[cf.ID]
		out = append(out, FormatMatch{ID: cf.ID, Name: cf.Name, Score: sc})
		total += sc
	}
	return out, total
}

// --- TRaSH / Radarr JSON shapes ---

// field is Radarr's {name, value} pair.
type field struct {
	Name  string          `json:"name"`
	Value json.RawMessage `json:"value"`
}

type specJSON struct {
	ID             int             `json:"id,omitempty"`
	Name           string          `json:"name"`
	Implementation string          `json:"implementation"`
	Negate         bool            `json:"negate"`
	Required       bool            `json:"required"`
	Fields         json.RawMessage `json:"fields"`
}

type formatJSON struct {
	ID                  int        `json:"id,omitempty"`
	TrashID             string     `json:"trash_id,omitempty"`
	Name                string     `json:"name"`
	IncludeWhenRenaming bool       `json:"includeCustomFormatWhenRenaming"`
	Specs               []specJSON `json:"specifications"`
}

// ParseFormatJSON reads a custom format in either the TRaSH guide shape
// (fields as an object) or Radarr's API shape (fields as [{name,value}]).
func ParseFormatJSON(data []byte) (CustomFormat, error) {
	var fj formatJSON
	if err := json.Unmarshal(data, &fj); err != nil {
		return CustomFormat{}, fmt.Errorf("read custom format JSON: %w", err)
	}
	cf := CustomFormat{ID: fj.ID, Name: fj.Name, IncludeWhenRenaming: fj.IncludeWhenRenaming}
	for _, sj := range fj.Specs {
		s := FormatSpec{Name: sj.Name, Implementation: sj.Implementation, Negate: sj.Negate, Required: sj.Required}
		vals := map[string]json.RawMessage{}
		if len(sj.Fields) > 0 {
			switch sj.Fields[0] {
			case '{':
				if err := json.Unmarshal(sj.Fields, &vals); err != nil {
					return CustomFormat{}, fmt.Errorf("condition %q fields: %w", sj.Name, err)
				}
			case '[':
				var fs []field
				if err := json.Unmarshal(sj.Fields, &fs); err != nil {
					return CustomFormat{}, fmt.Errorf("condition %q fields: %w", sj.Name, err)
				}
				for _, f := range fs {
					vals[f.Name] = f.Value
				}
			}
		}
		s.Value = rawString(vals["value"])
		s.Min = rawFloat(vals["min"])
		s.Max = rawFloat(vals["max"])
		s.ExceptLanguage = rawBool(vals["exceptLanguage"])
		cf.Specs = append(cf.Specs, s)
	}
	return cf, cf.Validate()
}

func rawString(r json.RawMessage) string {
	if len(r) == 0 || string(r) == "null" {
		return ""
	}
	var s string
	if json.Unmarshal(r, &s) == nil {
		return s
	}
	var n json.Number
	if json.Unmarshal(r, &n) == nil {
		return n.String()
	}
	var b bool
	if json.Unmarshal(r, &b) == nil {
		return strconv.FormatBool(b)
	}
	return strings.Trim(string(r), `"`)
}

func rawFloat(r json.RawMessage) float64 {
	f, _ := strconv.ParseFloat(rawString(r), 64)
	return f
}

func rawBool(r json.RawMessage) bool {
	b, _ := strconv.ParseBool(rawString(r))
	return b
}

// RadarrFields renders a spec's fields in Radarr's API shape.
func (s FormatSpec) RadarrFields() []map[string]any {
	switch s.Implementation {
	case SpecSize, SpecYear, SpecBitDepth, SpecSampleRate:
		return []map[string]any{{"name": "min", "value": s.Min}, {"name": "max", "value": s.Max}}
	case SpecLanguage:
		v, _ := strconv.Atoi(s.Value)
		return []map[string]any{{"name": "value", "value": v}, {"name": "exceptLanguage", "value": s.ExceptLanguage}}
	case SpecSource, SpecResolution, SpecQualityModifier, SpecIndexerFlag:
		v, _ := strconv.Atoi(s.Value)
		return []map[string]any{{"name": "value", "value": v}}
	}
	return []map[string]any{{"name": "value", "value": s.Value}}
}
