package subtitles

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/mediainfo"
)

// SettingsKey is the settings document for subtitles.
const SettingsKey = "subtitles"

// Settings are the subtitle options (Settings · Media management).
type Settings struct {
	// DefaultProfileID is used by quality profiles that don't name one
	// (0 = no subtitles wanted).
	DefaultProfileID int64 `json:"defaultProfileId"`
	SearchOnImport   bool  `json:"searchOnImport"`
	// Sync runs the sync tool (alass) after each download.
	Sync bool `json:"sync"`
	// OffsetCheck treats a sync that moved the subtitle by more than
	// MaxOffsetS seconds as failed (the unsynced file is kept).
	OffsetCheck bool `json:"offsetCheck"`
	MaxOffsetS  int  `json:"maxOffsetS"`
	// UpgradeDays: downloads that weren't an exact (hash) match are
	// searched again for this many days in case a better one appears.
	UpgradeDays int `json:"upgradeDays"`
	// Embedded counts tracks inside the video (seen by ffprobe) as "have".
	Embedded bool `json:"embedded"`
	// DefaultsApplied records that the "English" profile was created once.
	DefaultsApplied bool `json:"defaultsApplied"`
}

// DefaultSettings are the factory options.
func DefaultSettings() Settings {
	return Settings{SearchOnImport: true, Sync: true, OffsetCheck: false, MaxOffsetS: 60, UpgradeDays: 7, Embedded: true}
}

// Validate checks the options.
func (s Settings) Validate() error {
	switch {
	case s.MaxOffsetS < 1 || s.MaxOffsetS > 3600:
		return errors.New("the largest offset must be between 1 and 3600 seconds")
	case s.UpgradeDays < 0 || s.UpgradeDays > 90:
		return errors.New("look for better subtitles for 0 to 90 days")
	}
	return nil
}

// LoadSettings returns the options with defaults filled in.
func (s *Service) LoadSettings(ctx context.Context) (Settings, error) {
	st := DefaultSettings()
	err := s.Settings.LoadJSON(ctx, SettingsKey, &st)
	return st, err
}

// SaveSettings validates and stores the options.
func (s *Service) SaveSettings(ctx context.Context, st Settings) error {
	if err := st.Validate(); err != nil {
		return err
	}
	if st.DefaultProfileID != 0 {
		if _, err := s.DB.Q.GetSubtitleProfile(ctx, st.DefaultProfileID); err != nil {
			return errors.New("that default subtitle profile doesn't exist")
		}
	}
	return s.Settings.SaveJSON(ctx, SettingsKey, st)
}

// Profile is a subtitle profile.
type Profile struct {
	ID              int64    `json:"id"`
	Name            string   `json:"name"`
	Languages       []string `json:"languages"`
	Forced          string   `json:"forced"`          // no | also | only | foreign (ForcedByAudio)
	HearingImpaired string   `json:"hearingImpaired"` // avoid | prefer | only
	MinScore        int      `json:"minScore"`
}

// ForcedByAudio is "Only what I can't understand" (field notes item 115,
// the owner's rule): forced parts for a file spoken in one of the
// profile's languages, full subtitles for one spoken in another. Stored as
// forced 'only' with by_audio = 1.
const ForcedByAudio = "foreign"

func toProfile(r dbgen.SubtitleProfile) Profile {
	p := Profile{ID: r.ID, Name: r.Name, Forced: r.Forced, HearingImpaired: r.HearingImpaired, MinScore: int(r.MinScore)}
	if r.Forced == "only" && r.ByAudio == 1 {
		p.Forced = ForcedByAudio
	}
	_ = json.Unmarshal([]byte(r.LanguagesJson), &p.Languages)
	if p.Languages == nil {
		p.Languages = []string{}
	}
	return p
}

// Want is one subtitle a profile asks for.
type Want struct {
	Lang   string `json:"lang"`
	Forced bool   `json:"forced"`
}

// forcedColumns is how p.Forced is stored: (forced, by_audio).
func (p Profile) forcedColumns() (string, int64) {
	if p.Forced == ForcedByAudio {
		return "only", 1
	}
	return p.Forced, 0
}

// For is p as it applies to one file: "Only what I can't understand"
// becomes forced only or full subtitles, by the file's speech.
func (p Profile) For(r FileRef) Profile {
	return p.forSpeech(mediainfo.Decode(r.MediaInfo), r.OriginalLang)
}

func (p Profile) forSpeech(f mediainfo.Facts, original string) Profile {
	if p.Forced != ForcedByAudio {
		return p
	}
	q := p
	q.Forced = "no"
	if understands(p.Languages, f, original) {
		q.Forced = "only"
	}
	return q
}

// understands says whether a file is spoken in one of langs: any audio
// track in one of them (the default, or the English half of an ITA.ENG
// release; a commentary doesn't count), else TMDB's original language. A
// file nothing says anything about counts as understood: forced parts
// only, as the profile asked before.
func understands(langs []string, f mediainfo.Facts, original string) bool {
	tagged := false
	for _, a := range f.AudioTracks {
		l := Normalize(a.Lang)
		if a.Commentary || l == "" || l == "und" {
			continue
		}
		tagged = true
		if slices.Contains(langs, l) {
			return true
		}
	}
	if tagged {
		return false
	}
	if o := Normalize(original); o != "" && o != "und" {
		return slices.Contains(langs, o)
	}
	return true
}

// Wants lists the subtitles p asks for, in its language order. For
// "Only what I can't understand" it's the forced ones: use For(file) first.
func (p Profile) Wants() []Want {
	var out []Want
	for _, l := range p.Languages {
		if p.Forced != "only" && p.Forced != ForcedByAudio {
			out = append(out, Want{Lang: l})
		}
		if p.Forced == "also" || p.Forced == "only" || p.Forced == ForcedByAudio {
			out = append(out, Want{Lang: l, Forced: true})
		}
	}
	return out
}

// Validate checks and normalises p.
func (p *Profile) Validate() error {
	p.Name = strings.TrimSpace(p.Name)
	if p.Name == "" {
		return errors.New("give the profile a name")
	}
	seen := map[string]bool{}
	var langs []string
	for _, l := range p.Languages {
		c := Normalize(l)
		if c == "" {
			return fmt.Errorf("%q isn't a language StayArrwhile knows", l)
		}
		if !seen[c] {
			seen[c] = true
			langs = append(langs, c)
		}
	}
	if len(langs) == 0 {
		return errors.New("pick at least one language")
	}
	p.Languages = langs
	switch p.Forced {
	case "":
		p.Forced = "no"
	case "no", "also", "only", ForcedByAudio:
	default:
		return errors.New(`forced must be "no", "also", "only" or "foreign"`)
	}
	switch p.HearingImpaired {
	case "":
		p.HearingImpaired = "avoid"
	case "avoid", "prefer", "only":
	default:
		return errors.New(`hearing-impaired must be "avoid", "prefer" or "only"`)
	}
	if p.MinScore < 0 || p.MinScore > 100 {
		return errors.New("the minimum score is between 0 and 100")
	}
	return nil
}

// EnsureDefaults creates the "English" profile on a fresh install and makes
// it the default, once.
func (s *Service) EnsureDefaults(ctx context.Context) error {
	st, err := s.LoadSettings(ctx)
	if err != nil {
		return err
	}
	if st.DefaultsApplied {
		return nil
	}
	n, err := s.DB.Q.CountSubtitleProfiles(ctx)
	if err != nil {
		return fmt.Errorf("count subtitle profiles: %w", err)
	}
	if n == 0 {
		p, err := s.CreateProfile(ctx, Profile{Name: "English", Languages: []string{"en"}, MinScore: 40})
		if err != nil {
			return err
		}
		st.DefaultProfileID = p.ID
	}
	st.DefaultsApplied = true
	return s.Settings.SaveJSON(ctx, SettingsKey, st)
}

// ListProfiles returns every profile.
func (s *Service) ListProfiles(ctx context.Context) ([]Profile, error) {
	rows, err := s.DB.Q.ListSubtitleProfiles(ctx)
	if err != nil {
		return nil, fmt.Errorf("list subtitle profiles: %w", err)
	}
	out := make([]Profile, 0, len(rows))
	for _, r := range rows {
		out = append(out, toProfile(r))
	}
	return out, nil
}

// GetProfile returns one profile.
func (s *Service) GetProfile(ctx context.Context, id int64) (Profile, error) {
	r, err := s.DB.Q.GetSubtitleProfile(ctx, id)
	if err != nil {
		return Profile{}, err
	}
	return toProfile(r), nil
}

// ErrNameTaken means another profile has that name.
var ErrNameTaken = errors.New("another subtitle profile already has that name")

// CreateProfile validates and stores a new profile.
func (s *Service) CreateProfile(ctx context.Context, p Profile) (Profile, error) {
	if err := p.Validate(); err != nil {
		return p, err
	}
	if _, err := s.DB.Q.GetSubtitleProfileByName(ctx, p.Name); err == nil {
		return p, ErrNameTaken
	}
	lj, _ := json.Marshal(p.Languages)
	forced, byAudio := p.forcedColumns()
	r, err := s.DB.Q.CreateSubtitleProfile(ctx, dbgen.CreateSubtitleProfileParams{Name: p.Name, LanguagesJson: string(lj),
		Forced: forced, ByAudio: byAudio, HearingImpaired: p.HearingImpaired, MinScore: int64(p.MinScore), Now: s.Clock.Now().UnixMilli()})
	if err != nil {
		return p, fmt.Errorf("save subtitle profile: %w", err)
	}
	return toProfile(r), nil
}

// UpdateProfile changes a profile.
func (s *Service) UpdateProfile(ctx context.Context, p Profile) (Profile, error) {
	if err := p.Validate(); err != nil {
		return p, err
	}
	if other, err := s.DB.Q.GetSubtitleProfileByName(ctx, p.Name); err == nil && other.ID != p.ID {
		return p, ErrNameTaken
	}
	lj, _ := json.Marshal(p.Languages)
	forced, byAudio := p.forcedColumns()
	if err := s.DB.Q.UpdateSubtitleProfile(ctx, dbgen.UpdateSubtitleProfileParams{ID: p.ID, Name: p.Name, LanguagesJson: string(lj),
		Forced: forced, ByAudio: byAudio, HearingImpaired: p.HearingImpaired, MinScore: int64(p.MinScore), Now: s.Clock.Now().UnixMilli()}); err != nil {
		return p, fmt.Errorf("save subtitle profile: %w", err)
	}
	return s.GetProfile(ctx, p.ID)
}

// DeleteProfile removes a profile; whatever used it falls back to its
// quality profile's (or the default).
func (s *Service) DeleteProfile(ctx context.Context, id int64) error {
	st, err := s.LoadSettings(ctx)
	if err != nil {
		return err
	}
	if err := s.DB.Q.DeleteSubtitleProfile(ctx, id); err != nil {
		return fmt.Errorf("delete subtitle profile: %w", err)
	}
	if st.DefaultProfileID == id {
		st.DefaultProfileID = 0
		return s.Settings.SaveJSON(ctx, SettingsKey, st)
	}
	return nil
}

// Assignment modes.
const (
	ModeInherit = "inherit" // film/series: the quality profile's; quality profile: the default
	ModeNone    = "none"
	ModeProfile = "profile"
)

// Assign sets which subtitle profile a quality profile, film or series uses.
func (s *Service) Assign(ctx context.Context, kind string, id int64, mode string, profileID int64) error {
	switch kind {
	case "quality_profile", "film", "series":
	default:
		return fmt.Errorf("can't assign a subtitle profile to %q", kind)
	}
	switch mode {
	case ModeInherit:
		return s.DB.Q.ClearSubtitleAssignment(ctx, dbgen.ClearSubtitleAssignmentParams{TargetKind: kind, TargetID: id})
	case ModeNone:
		return s.DB.Q.SetSubtitleAssignment(ctx, dbgen.SetSubtitleAssignmentParams{TargetKind: kind, TargetID: id})
	case ModeProfile:
		if _, err := s.DB.Q.GetSubtitleProfile(ctx, profileID); err != nil {
			return errors.New("that subtitle profile doesn't exist")
		}
		return s.DB.Q.SetSubtitleAssignment(ctx, dbgen.SetSubtitleAssignmentParams{TargetKind: kind, TargetID: id, ProfileID: &profileID})
	}
	return fmt.Errorf("unknown mode %q", mode)
}

// Assignment says where an item's subtitle profile comes from.
type Assignment struct {
	Mode      string   `json:"mode"`   // what the item itself says: inherit | none | profile
	Source    string   `json:"source"` // where the effective profile came from: item | quality | default | none
	Profile   *Profile `json:"profile,omitempty"`
	ProfileID int64    `json:"profileId"`
}

// assignment reads one row: (mode, profile id).
func (s *Service) assignment(ctx context.Context, kind string, id int64) (string, int64) {
	a, err := s.DB.Q.GetSubtitleAssignment(ctx, dbgen.GetSubtitleAssignmentParams{TargetKind: kind, TargetID: id})
	switch {
	case errors.Is(err, sql.ErrNoRows), err != nil:
		return ModeInherit, 0
	case a.ProfileID == nil:
		return ModeNone, 0
	}
	return ModeProfile, *a.ProfileID
}

// QualityProfileMode is what a quality profile says (inherit = the default).
func (s *Service) QualityProfileMode(ctx context.Context, qualityProfileID int64) (string, int64) {
	return s.assignment(ctx, "quality_profile", qualityProfileID)
}

// Resolve finds the profile a film or series uses: its own, else its
// quality profile's, else the default.
func (s *Service) Resolve(ctx context.Context, kind string, id, qualityProfileID int64) Assignment {
	mode, pid := s.assignment(ctx, kind, id)
	a := Assignment{Mode: mode}
	load := func(pid int64, source string) Assignment {
		if p, err := s.GetProfile(ctx, pid); err == nil {
			a.Source, a.Profile, a.ProfileID = source, &p, pid
		} else {
			a.Source = "none"
		}
		return a
	}
	switch mode {
	case ModeNone:
		a.Source = "none"
		return a
	case ModeProfile:
		return load(pid, "item")
	}
	if qm, qid := s.assignment(ctx, "quality_profile", qualityProfileID); qm == ModeNone {
		a.Source = "none"
		return a
	} else if qm == ModeProfile {
		return load(qid, "quality")
	}
	st, _ := s.LoadSettings(ctx)
	if st.DefaultProfileID == 0 {
		a.Source = "none"
		return a
	}
	return load(st.DefaultProfileID, "default")
}
