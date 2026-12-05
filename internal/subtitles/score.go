package subtitles

import (
	"sort"
	"strings"

	"github.com/stayarrwhile/stayarrwhile/internal/parser"
	"github.com/stayarrwhile/stayarrwhile/internal/quality"
)

// Score weights. A hash match is the exact file, so it scores 100 on its
// own. Otherwise the parts add up, and each tier outweighs everything below
// it put together: release group (45) > source + resolution (15 + 15) >
// title (10). The most a subtitle can score without a hash match is 85.
const (
	ScoreHash       = 100
	ScoreGroup      = 45
	ScoreSource     = 15
	ScoreResolution = 15
	ScoreTitle      = 10
	// Machine-translated subtitles lose this much.
	PenaltyMachine = 20
)

// Target is the library file a subtitle is scored against.
type Target struct {
	Kind    string // film | episode
	Title   string
	Year    int
	Season  int
	Episode int
	// Release is the file's scene name (or file name), parsed.
	Release parser.Release
}

// NewTarget parses the file's release name (the scene name when known,
// otherwise the file name).
func NewTarget(kind, title string, year, season, episode int, release string) Target {
	t := Target{Kind: kind, Title: title, Year: year, Season: season, Episode: episode}
	if kind == "episode" {
		t.Release = parser.ParseEpisode(release)
	} else {
		t.Release = parser.ParseFilm(release)
	}
	return t
}

func sourceFamily(s quality.Source) string {
	switch s {
	case quality.SourceWebDL, quality.SourceWebRip:
		return "web"
	case quality.SourceBluray:
		return "bluray"
	case quality.SourceTV:
		return "tv"
	case quality.SourceDVD:
		return "dvd"
	}
	return ""
}

// Score fills c.Score and c.Matched (plain words for the UI).
func Score(c *Candidate, t Target) {
	c.Matched = c.Matched[:0]
	var rel parser.Release
	if t.Kind == "episode" {
		rel = parser.ParseEpisode(c.Release)
	} else {
		rel = parser.ParseFilm(c.Release)
	}
	group := rel.ReleaseGroup
	if group == "" && t.Kind == "episode" {
		group = parser.ParseEpisodeReleaseGroup(c.Release)
	}
	score := 0
	if c.HashMatch {
		c.Score = ScoreHash
		c.Matched = append(c.Matched, "exact file (hash)")
		if c.AI {
			c.Score -= PenaltyMachine
			c.Matched = append(c.Matched, "machine-translated −20")
		}
		return
	}
	if g := t.Release.ReleaseGroup; g != "" && strings.EqualFold(g, group) {
		score += ScoreGroup
		c.Matched = append(c.Matched, "release group "+g)
	}
	ws, cs := sourceFamily(t.Release.Quality.Quality.Source), sourceFamily(rel.Quality.Quality.Source)
	if ws != "" && ws == cs {
		score += ScoreSource
		c.Matched = append(c.Matched, "source "+sourceWord(ws))
	}
	if r := t.Release.Quality.Quality.Resolution; r > 0 && r == rel.Quality.Quality.Resolution {
		score += ScoreResolution
		c.Matched = append(c.Matched, itoa(r)+"p")
	}
	if titleMatches(t, rel) {
		score += ScoreTitle
		c.Matched = append(c.Matched, "title")
	}
	if c.AI {
		score -= PenaltyMachine
		c.Matched = append(c.Matched, "machine-translated −20")
	}
	c.Score = max(score, 0)
}

func sourceWord(f string) string {
	return map[string]string{"web": "WEB", "bluray": "Blu-ray", "tv": "TV", "dvd": "DVD"}[f]
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [12]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}

func titleMatches(t Target, rel parser.Release) bool {
	if rel.Title == "" || parser.CleanTitle(rel.Title) != parser.CleanTitle(t.Title) {
		return false
	}
	if t.Kind == "episode" {
		if rel.Season != 0 && rel.Season != t.Season {
			return false
		}
		if len(rel.Episodes) > 0 {
			for _, e := range rel.Episodes {
				if e == t.Episode {
					return true
				}
			}
			return false
		}
		return true
	}
	return rel.Year == 0 || t.Year == 0 || rel.Year == t.Year
}

// Rank orders scored candidates best first: score, then the profile's
// hearing-impaired preference, then not machine-translated, trusted
// uploaders, and downloads.
func Rank(cs []Candidate, hiPref string) {
	pref := func(c Candidate) int {
		switch {
		case hiPref == "prefer" && c.HI, hiPref != "prefer" && !c.HI:
			return 1
		}
		return 0
	}
	sort.SliceStable(cs, func(i, j int) bool {
		a, b := cs[i], cs[j]
		if a.Score != b.Score {
			return a.Score > b.Score
		}
		if pa, pb := pref(a), pref(b); pa != pb {
			return pa > pb
		}
		if a.AI != b.AI {
			return !a.AI
		}
		if a.FromTrust != b.FromTrust {
			return a.FromTrust
		}
		return a.Downloads > b.Downloads
	})
}
