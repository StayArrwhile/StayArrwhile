// Package library owns films (and later series and music), root folders,
// tags, quality profiles, custom formats and delay profiles. It turns
// database rows into decision-engine inputs.
package library

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/clock"
	"github.com/stayarrwhile/stayarrwhile/internal/db"
	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/decision"
	"github.com/stayarrwhile/stayarrwhile/internal/quality"
	"github.com/stayarrwhile/stayarrwhile/internal/settings"
)

// Problem is a user-facing error: what went wrong and how to fix it.
type Problem struct {
	Status int // HTTP status to use
	Title  string
	Detail string
	Fix    string
	Field  string
}

func (p *Problem) Error() string { return p.Title + ": " + p.Detail }

func problem(status int, title, detail, fix string) *Problem {
	return &Problem{Status: status, Title: title, Detail: detail, Fix: fix}
}

// ProfileFor checks that profile id exists and fits a title of kind
// (film, series or music): a music profile holds only music qualities, so a
// film given one rejects every release and stays wanted for good, with no
// word why (field notes item 131, R7-10).
func ProfileFor(ctx context.Context, q *dbgen.Queries, id int64, kind string) error {
	p, err := q.GetQualityProfile(ctx, id)
	if err != nil {
		return &Problem{Status: 422, Title: "Unknown profile", Detail: "That quality profile doesn't exist.", Fix: "Pick a profile from the list.", Field: "profileId"}
	}
	if (p.Kind == "music") != (kind == "music") {
		what := "films and series"
		if p.Kind == "music" {
			what = "music"
		}
		return &Problem{Status: 422, Title: "Wrong kind of profile", Detail: p.Name + " is a profile for " + what + ", so nothing found for this could pass it.",
			Fix: "Pick a " + map[bool]string{true: "music", false: "film or series"}[kind == "music"] + " profile.", Field: "profileId"}
	}
	return nil
}

// ErrNotFound is returned when a row doesn't exist.
var ErrNotFound = errors.New("not found")

func notFound(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	return err
}

func b2i(b bool) int64 {
	if b {
		return 1
	}
	return 0
}

// Profiles stores quality profiles, custom formats, quality definitions and
// delay profiles.
type Profiles struct {
	DB       *db.DB
	Clock    clock.Clock
	Settings *settings.Store
	// OnScoresChanged is told when a custom format or a profile's scores
	// change, so files can be scored again (audit R1-8). Optional.
	OnScoresChanged func(ctx context.Context)
}

// EnsureDefaults seeds definitions, profiles and the default delay profile
// on first run. It never overwrites the owner's edits.
func (p *Profiles) EnsureDefaults(ctx context.Context) error {
	defs, err := p.DB.Q.ListQualityDefinitions(ctx)
	if err != nil {
		return fmt.Errorf("list quality definitions: %w", err)
	}
	have := map[int64]bool{}
	for _, d := range defs {
		have[d.QualityID] = true
	}
	for _, d := range decision.DefaultDefinitions() {
		if have[int64(d.QualityID)] {
			continue
		}
		if err := p.DB.Q.UpsertQualityDefinition(ctx, dbgen.UpsertQualityDefinitionParams{
			QualityID: int64(d.QualityID), Title: d.Title, MinSize: d.MinSize, PreferredSize: d.PreferredSize, MaxSize: d.MaxSize,
		}); err != nil {
			return fmt.Errorf("seed quality definition: %w", err)
		}
	}
	if err := p.ensureTVDefinitions(ctx); err != nil {
		return err
	}
	if err := p.ensureDefaultProfiles(ctx); err != nil {
		return err
	}
	// Music profiles (phase 8) come after the film ones, so a fresh install
	// gets both.
	if err := p.ensureMusicDefaults(ctx); err != nil {
		return err
	}
	delays, err := p.DB.Q.ListDelayProfiles(ctx)
	if err != nil {
		return fmt.Errorf("list delay profiles: %w", err)
	}
	if len(delays) == 0 {
		if _, err := p.SaveDelay(ctx, decision.DefaultDelayProfile()); err != nil {
			return err
		}
	}
	return nil
}

// Definitions returns the quality definitions keyed by quality ID.
func (p *Profiles) Definitions(ctx context.Context) (map[int]decision.QualityDefinition, error) {
	rows, err := p.DB.Q.ListQualityDefinitions(ctx)
	if err != nil {
		return nil, fmt.Errorf("list quality definitions: %w", err)
	}
	out := make(map[int]decision.QualityDefinition, len(rows))
	for _, r := range rows {
		out[int(r.QualityID)] = decision.QualityDefinition{
			QualityID: int(r.QualityID), Title: r.Title, MinSize: r.MinSize, PreferredSize: r.PreferredSize, MaxSize: r.MaxSize,
		}
	}
	return out, nil
}

// DefinitionList returns definitions in ladder order.
func (p *Profiles) DefinitionList(ctx context.Context) ([]decision.QualityDefinition, error) {
	m, err := p.Definitions(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]decision.QualityDefinition, 0, len(m))
	for _, q := range quality.All {
		if d, ok := m[q.ID]; ok {
			out = append(out, d)
		}
	}
	return out, nil
}

// SaveDefinition updates one definition's limits. The files are checked
// against them again.
func (p *Profiles) SaveDefinition(ctx context.Context, d decision.QualityDefinition) (err error) {
	defer func() {
		if err == nil {
			p.scoresChanged(ctx)
		}
	}()
	q, ok := quality.ByID(d.QualityID)
	if !ok {
		return problem(422, "Unknown quality", fmt.Sprintf("There's no quality with id %d.", d.QualityID), "Use an id from the quality definitions list.")
	}
	if d.MinSize < 0 || (d.MaxSize > 0 && d.MaxSize < d.MinSize) || d.PreferredSize < 0 {
		return problem(422, "Size limits don't fit", fmt.Sprintf("%s: the minimum must be at most the maximum.", q.Name), "Lower the minimum or raise the maximum (0 means no maximum).")
	}
	if d.Title == "" {
		d.Title = q.Name
	}
	return p.DB.Q.UpsertQualityDefinition(ctx, dbgen.UpsertQualityDefinitionParams{
		QualityID: int64(d.QualityID), Title: d.Title, MinSize: d.MinSize, PreferredSize: d.PreferredSize, MaxSize: d.MaxSize,
	})
}

func (p *Profiles) fromRow(r dbgen.QualityProfile, scores []dbgen.ProfileFormatScore) (decision.Profile, error) {
	out := decision.Profile{
		ID: int(r.ID), Name: r.Name, Kind: r.Kind, UpgradeAllowed: r.UpgradeAllowed != 0, Cutoff: int(r.Cutoff),
		MinFormatScore: int(r.MinFormatScore), CutoffFormatScore: int(r.CutoffFormatScore),
		MinUpgradeFormatScore: int(r.MinUpgradeFormatScore), Language: r.Language, FormatScores: map[int]int{}, MinSeeders: int(r.MinSeeders),
	}
	if err := json.Unmarshal([]byte(r.ItemsJson), &out.Items); err != nil {
		return out, fmt.Errorf("decode profile %s items: %w", r.Name, err)
	}
	if err := json.Unmarshal([]byte(r.RequiredFormatsJson), &out.RequiredFormats); err != nil {
		return out, fmt.Errorf("decode profile %s required formats: %w", r.Name, err)
	}
	out.Fallback = decision.SuggestFallback(out)
	if r.FallbackJson != "" {
		if err := json.Unmarshal([]byte(r.FallbackJson), &out.Fallback); err != nil {
			return out, fmt.Errorf("decode profile %s fallback: %w", r.Name, err)
		}
		out.Fallback.Suggested = false
	}
	if out.Fallback.Allow == nil {
		out.Fallback.Allow = []int{}
	}
	for _, s := range scores {
		if s.ProfileID == r.ID {
			out.FormatScores[int(s.CustomFormatID)] = int(s.Score)
		}
	}
	return out, nil
}

// Get loads a profile with its format scores.
func (p *Profiles) Get(ctx context.Context, id int64) (decision.Profile, error) {
	r, err := p.DB.Q.GetQualityProfile(ctx, id)
	if err != nil {
		return decision.Profile{}, notFound(err)
	}
	scores, err := p.DB.Q.ListProfileScores(ctx, id)
	if err != nil {
		return decision.Profile{}, fmt.Errorf("list profile scores: %w", err)
	}
	return p.fromRow(r, scores)
}

// List loads every film and series profile (music profiles: MusicProfiles).
func (p *Profiles) List(ctx context.Context) ([]decision.Profile, error) {
	rows, err := p.DB.Q.ListQualityProfiles(ctx)
	if err != nil {
		return nil, fmt.Errorf("list profiles: %w", err)
	}
	scores, err := p.DB.Q.ListAllProfileScores(ctx)
	if err != nil {
		return nil, fmt.Errorf("list profile scores: %w", err)
	}
	out := make([]decision.Profile, 0, len(rows))
	for _, r := range rows {
		if r.Kind == "music" {
			continue
		}
		pr, err := p.fromRow(r, scores)
		if err != nil {
			return nil, err
		}
		out = append(out, pr)
	}
	return out, nil
}

// ValidateProfile checks a profile in plain words.
func ValidateProfile(pr decision.Profile) error {
	if strings.TrimSpace(pr.Name) == "" || len(pr.Name) > 60 {
		return &Problem{Status: 422, Title: "Name the profile", Detail: "A profile needs a name of 1 to 60 characters.", Fix: "Type a name such as HD-1080p.", Field: "name"}
	}
	if len(pr.Items) == 0 {
		return &Problem{Status: 422, Title: "No qualities", Detail: "The profile lists no qualities.", Fix: "Allow at least one quality.", Field: "items"}
	}
	seen := map[int]bool{}
	allowed := false
	cutoffOK := false
	for _, it := range pr.Items {
		for _, q := range it.Members() {
			if _, ok := quality.ByID(q); !ok {
				return &Problem{Status: 422, Title: "Unknown quality", Detail: fmt.Sprintf("Quality id %d doesn't exist.", q), Fix: "Use ids from the quality definitions.", Field: "items"}
			}
			if q != quality.Unknown.ID && quality.IsMusic(q) != (pr.Kind == "music") {
				what := map[bool]string{true: "a music profile", false: "a film or series profile"}[pr.Kind == "music"]
				return &Problem{Status: 422, Title: "Wrong kind of quality", Detail: fmt.Sprintf("%s can't be in %s.", qualityName(q), what), Fix: "Use the qualities listed for this kind of profile.", Field: "items"}
			}
			if seen[q] {
				return &Problem{Status: 422, Title: "Quality listed twice", Detail: fmt.Sprintf("%s appears more than once.", qualityName(q)), Fix: "List each quality once.", Field: "items"}
			}
			seen[q] = true
		}
		if it.Allowed {
			allowed = true
			if (it.ID != 0 && it.ID == pr.Cutoff) || (it.ID == 0 && it.QualityID == pr.Cutoff) {
				cutoffOK = true
			}
			for _, q := range it.Qualities {
				if q == pr.Cutoff {
					cutoffOK = true
				}
			}
		}
	}
	if !allowed {
		return &Problem{Status: 422, Title: "Nothing allowed", Detail: "The profile doesn't allow any quality, so nothing could ever be grabbed.", Fix: "Switch on at least one quality.", Field: "items"}
	}
	if !cutoffOK {
		return &Problem{Status: 422, Title: "Cutoff isn't allowed", Detail: "The cutoff must be one of the allowed qualities.", Fix: "Pick an allowed quality as the cutoff.", Field: "cutoff"}
	}
	if pr.MinSeeders < 0 || pr.MinSeeders > 1000 {
		return &Problem{Status: 422, Title: "Minimum seeders out of range", Detail: "The minimum seeders must be between 0 and 1000.", Fix: "Use 0 to rely on the indexer and Media management minimums, or a number such as 20.", Field: "minSeeders"}
	}
	if err := validateFallback(pr); err != nil {
		return err
	}
	switch strings.ToLower(pr.Language) {
	case "any", "original", "":
	default:
		if decision.LanguageID(pr.Language) <= 0 {
			return &Problem{Status: 422, Title: "Unknown language", Detail: fmt.Sprintf("%q isn't a language StayArrwhile knows.", pr.Language), Fix: "Pick a language from the list, Original or Any.", Field: "language"}
		}
	}
	return nil
}

func qualityName(id int) string {
	q, _ := quality.ByID(id)
	return q.Name
}

// Save creates (ID 0) or updates a profile and its format scores.
func (p *Profiles) Save(ctx context.Context, pr decision.Profile) (_ decision.Profile, err error) {
	defer func() {
		if err == nil {
			p.scoresChanged(ctx)
		}
	}()
	pr.Name = strings.TrimSpace(pr.Name)
	if f := pr.Fallback; !f.Suggested && f.AfterDays == 0 && len(f.Allow) == 0 && f.MinSeeders == 0 {
		pr.Fallback.Suggested = true // none sent: the suggestion, which follows the profile
	}
	if pr.ID != 0 && pr.Kind == "" {
		if row, err := p.DB.Q.GetQualityProfile(ctx, int64(pr.ID)); err == nil {
			pr.Kind = row.Kind
		}
	}
	if pr.Kind == "" {
		pr.Kind = "film"
	}
	if pr.Language == "" {
		pr.Language = map[bool]string{true: "any", false: "original"}[pr.Kind == "music"]
	}
	if err := ValidateProfile(pr); err != nil {
		return pr, err
	}
	items, _ := json.Marshal(pr.Items)
	req := pr.RequiredFormats
	if req == nil {
		req = []int{}
	}
	reqJSON, _ := json.Marshal(req)
	now := p.Clock.Now().UnixMilli()
	tx, err := p.DB.SQL.BeginTx(ctx, nil)
	if err != nil {
		return pr, fmt.Errorf("begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	q := p.DB.Q.WithTx(tx)
	if pr.ID == 0 {
		row, err := q.CreateQualityProfile(ctx, dbgen.CreateQualityProfileParams{
			Name: pr.Name, Kind: pr.Kind, UpgradeAllowed: b2i(pr.UpgradeAllowed), Cutoff: int64(pr.Cutoff), ItemsJson: string(items),
			MinFormatScore: int64(pr.MinFormatScore), CutoffFormatScore: int64(pr.CutoffFormatScore),
			MinUpgradeFormatScore: int64(max(pr.MinUpgradeFormatScore, 1)), Language: pr.Language,
			RequiredFormatsJson: string(reqJSON), MinSeeders: int64(pr.MinSeeders), Now: now,
		})
		if err != nil {
			if strings.Contains(err.Error(), "UNIQUE") {
				return pr, &Problem{Status: 409, Title: "Name taken", Detail: fmt.Sprintf("A profile called %s already exists.", pr.Name), Fix: "Pick another name.", Field: "name"}
			}
			return pr, fmt.Errorf("create profile: %w", err)
		}
		pr.ID = int(row.ID)
	} else {
		if _, err := q.GetQualityProfile(ctx, int64(pr.ID)); err != nil {
			return pr, notFound(err)
		}
		if err := q.UpdateQualityProfile(ctx, dbgen.UpdateQualityProfileParams{
			ID: int64(pr.ID), Name: pr.Name, UpgradeAllowed: b2i(pr.UpgradeAllowed), Cutoff: int64(pr.Cutoff), ItemsJson: string(items),
			MinFormatScore: int64(pr.MinFormatScore), CutoffFormatScore: int64(pr.CutoffFormatScore),
			MinUpgradeFormatScore: int64(max(pr.MinUpgradeFormatScore, 1)), Language: pr.Language,
			RequiredFormatsJson: string(reqJSON), MinSeeders: int64(pr.MinSeeders), Now: now,
		}); err != nil {
			if strings.Contains(err.Error(), "UNIQUE") {
				return pr, &Problem{Status: 409, Title: "Name taken", Detail: fmt.Sprintf("A profile called %s already exists.", pr.Name), Fix: "Pick another name.", Field: "name"}
			}
			return pr, fmt.Errorf("update profile: %w", err)
		}
		if err := q.ClearProfileScores(ctx, int64(pr.ID)); err != nil {
			return pr, fmt.Errorf("clear scores: %w", err)
		}
	}
	fb := ""
	if !pr.Fallback.Suggested {
		pr.Fallback.Allow = fallbackAllow(pr)
		raw, _ := json.Marshal(decision.Fallback{Allow: pr.Fallback.Allow, AfterDays: pr.Fallback.AfterDays, MinSeeders: pr.Fallback.MinSeeders})
		fb = string(raw)
	}
	if err := q.SetQualityProfileFallback(ctx, dbgen.SetQualityProfileFallbackParams{ID: int64(pr.ID), FallbackJson: fb}); err != nil {
		return pr, fmt.Errorf("set fallback: %w", err)
	}
	for cf, score := range pr.FormatScores {
		if score == 0 {
			continue
		}
		if err := q.SetProfileScore(ctx, dbgen.SetProfileScoreParams{ProfileID: int64(pr.ID), CustomFormatID: int64(cf), Score: int64(score)}); err != nil {
			return pr, fmt.Errorf("set score: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return pr, fmt.Errorf("commit profile: %w", err)
	}
	return p.Get(ctx, int64(pr.ID))
}

// --- Custom formats ---

func formatFromRow(r dbgen.CustomFormat) (decision.CustomFormat, error) {
	cf := decision.CustomFormat{ID: int(r.ID), Name: r.Name, IncludeWhenRenaming: r.IncludeWhenRenaming != 0}
	if err := json.Unmarshal([]byte(r.SpecsJson), &cf.Specs); err != nil {
		return cf, fmt.Errorf("decode custom format %s: %w", r.Name, err)
	}
	return cf, nil
}

// Formats lists every custom format.
func (p *Profiles) Formats(ctx context.Context) ([]decision.CustomFormat, error) {
	rows, err := p.DB.Q.ListCustomFormats(ctx)
	if err != nil {
		return nil, fmt.Errorf("list custom formats: %w", err)
	}
	out := make([]decision.CustomFormat, 0, len(rows))
	for _, r := range rows {
		cf, err := formatFromRow(r)
		if err != nil {
			return nil, err
		}
		out = append(out, cf)
	}
	return out, nil
}

// Format loads one custom format.
func (p *Profiles) Format(ctx context.Context, id int64) (decision.CustomFormat, error) {
	r, err := p.DB.Q.GetCustomFormat(ctx, id)
	if err != nil {
		return decision.CustomFormat{}, notFound(err)
	}
	return formatFromRow(r)
}

// SaveFormat creates (ID 0) or updates a custom format.
func (p *Profiles) SaveFormat(ctx context.Context, cf decision.CustomFormat) (_ decision.CustomFormat, err error) {
	defer func() {
		if err == nil {
			p.scoresChanged(ctx)
		}
	}()
	cf.Name = strings.TrimSpace(cf.Name)
	if err := cf.Validate(); err != nil {
		return cf, &Problem{Status: 422, Title: "Custom format can't be saved", Detail: err.Error(), Fix: "Fix the condition and save again."}
	}
	specs, _ := json.Marshal(cf.Specs)
	now := p.Clock.Now().UnixMilli()
	if cf.ID == 0 {
		r, err := p.DB.Q.CreateCustomFormat(ctx, dbgen.CreateCustomFormatParams{Name: cf.Name, IncludeWhenRenaming: b2i(cf.IncludeWhenRenaming), SpecsJson: string(specs), Now: now})
		if err != nil {
			if strings.Contains(err.Error(), "UNIQUE") {
				return cf, &Problem{Status: 409, Title: "Name taken", Detail: fmt.Sprintf("A custom format called %s already exists.", cf.Name), Fix: "Pick another name, or edit the existing one.", Field: "name"}
			}
			return cf, fmt.Errorf("create custom format: %w", err)
		}
		cf.ID = int(r.ID)
		return cf, nil
	}
	if _, err := p.DB.Q.GetCustomFormat(ctx, int64(cf.ID)); err != nil {
		return cf, notFound(err)
	}
	if err := p.DB.Q.UpdateCustomFormat(ctx, dbgen.UpdateCustomFormatParams{ID: int64(cf.ID), Name: cf.Name, IncludeWhenRenaming: b2i(cf.IncludeWhenRenaming), SpecsJson: string(specs), Now: now}); err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			return cf, &Problem{Status: 409, Title: "Name taken", Detail: fmt.Sprintf("A custom format called %s already exists.", cf.Name), Fix: "Pick another name.", Field: "name"}
		}
		return cf, fmt.Errorf("update custom format: %w", err)
	}
	return cf, nil
}

// DeleteFormat removes a custom format (and its scores).
func (p *Profiles) DeleteFormat(ctx context.Context, id int64) (err error) {
	defer func() {
		if err == nil {
			p.scoresChanged(ctx)
		}
	}()
	return p.DB.Q.DeleteCustomFormat(ctx, id)
}

// ImportFormats imports TRaSH JSON (one object or an array), replacing
// formats with the same name. It returns the saved formats.
func (p *Profiles) ImportFormats(ctx context.Context, data []byte) (_ []decision.CustomFormat, err error) {
	defer func() {
		if err == nil {
			p.scoresChanged(ctx)
		}
	}()
	var raws []json.RawMessage
	trimmed := strings.TrimSpace(string(data))
	if strings.HasPrefix(trimmed, "[") {
		if err := json.Unmarshal(data, &raws); err != nil {
			return nil, &Problem{Status: 422, Title: "Not custom format JSON", Detail: err.Error(), Fix: "Paste the JSON from the TRaSH guide or a Radarr export."}
		}
	} else {
		raws = []json.RawMessage{data}
	}
	existing, err := p.Formats(ctx)
	if err != nil {
		return nil, err
	}
	byName := map[string]int{}
	for _, e := range existing {
		byName[strings.ToLower(e.Name)] = e.ID
	}
	var out []decision.CustomFormat
	for _, raw := range raws {
		cf, err := decision.ParseFormatJSON(raw)
		if err != nil {
			return nil, &Problem{Status: 422, Title: "Custom format can't be imported", Detail: err.Error(), Fix: "Check the JSON against the TRaSH guide."}
		}
		cf.ID = byName[strings.ToLower(cf.Name)]
		saved, err := p.SaveFormat(ctx, cf)
		if err != nil {
			return nil, err
		}
		out = append(out, saved)
	}
	return out, nil
}

// --- Delay profiles ---

func delayFromRow(r dbgen.DelayProfile) decision.DelayProfile {
	d := decision.DelayProfile{
		ID: int(r.ID), Order: int(r.Ord), PreferredProtocol: decision.Protocol(r.PreferredProtocol),
		UsenetDelay: time.Duration(r.UsenetDelayMin) * time.Minute, TorrentDelay: time.Duration(r.TorrentDelayMin) * time.Minute,
		BypassIfHighestQuality: r.BypassIfHighestQuality != 0, BypassIfScoreAbove: int(r.BypassIfScoreAbove),
	}
	_ = json.Unmarshal([]byte(r.TagsJson), &d.Tags)
	return d
}

// Delays lists delay profiles in order.
func (p *Profiles) Delays(ctx context.Context) ([]decision.DelayProfile, error) {
	rows, err := p.DB.Q.ListDelayProfiles(ctx)
	if err != nil {
		return nil, fmt.Errorf("list delay profiles: %w", err)
	}
	out := make([]decision.DelayProfile, 0, len(rows))
	for _, r := range rows {
		out = append(out, delayFromRow(r))
	}
	return out, nil
}

// SaveDelay creates (ID 0) or updates a delay profile.
func (p *Profiles) SaveDelay(ctx context.Context, d decision.DelayProfile) (decision.DelayProfile, error) {
	if d.PreferredProtocol != decision.Usenet && d.PreferredProtocol != decision.Torrent {
		d.PreferredProtocol = decision.Usenet
	}
	if d.UsenetDelay < 0 || d.TorrentDelay < 0 {
		return d, problem(422, "Delay can't be negative", "Use 0 minutes for no delay.", "Set the delay to 0 or more minutes.")
	}
	tags := d.Tags
	if tags == nil {
		tags = []int{}
	}
	sort.Ints(tags)
	tj, _ := json.Marshal(tags)
	if d.ID == 0 {
		r, err := p.DB.Q.CreateDelayProfile(ctx, dbgen.CreateDelayProfileParams{
			Ord: int64(d.Order), PreferredProtocol: string(d.PreferredProtocol), UsenetDelayMin: int64(d.UsenetDelay / time.Minute),
			TorrentDelayMin: int64(d.TorrentDelay / time.Minute), BypassIfHighestQuality: b2i(d.BypassIfHighestQuality),
			BypassIfScoreAbove: int64(d.BypassIfScoreAbove), TagsJson: string(tj),
		})
		if err != nil {
			return d, fmt.Errorf("create delay profile: %w", err)
		}
		return delayFromRow(r), nil
	}
	err := p.DB.Q.UpdateDelayProfile(ctx, dbgen.UpdateDelayProfileParams{
		ID: int64(d.ID), Ord: int64(d.Order), PreferredProtocol: string(d.PreferredProtocol), UsenetDelayMin: int64(d.UsenetDelay / time.Minute),
		TorrentDelayMin: int64(d.TorrentDelay / time.Minute), BypassIfHighestQuality: b2i(d.BypassIfHighestQuality),
		BypassIfScoreAbove: int64(d.BypassIfScoreAbove), TagsJson: string(tj),
	})
	if err != nil {
		return d, fmt.Errorf("update delay profile: %w", err)
	}
	return d, nil
}

// DeleteDelay removes a delay profile.
func (p *Profiles) DeleteDelay(ctx context.Context, id int64) error {
	return p.DB.Q.DeleteDelayProfile(ctx, id)
}

// EngineSettings derives decision settings from Media management.
func EngineSettings(m settings.MediaManagement) decision.Settings {
	return decision.Settings{
		MinSeeders: m.MinSeeders, RetentionDays: m.RetentionDays, FreeSpaceFloor: int64(m.FreeSpaceFloorGB) << 30,
		BlockHardSubs: m.BlockHardSubs, PropersAndRepacks: m.PropersAndRepacks,
	}
}

// Context builds a decision context for a saved profile.
func (p *Profiles) Context(ctx context.Context, profileID int64, search string) (*decision.Context, error) {
	pr, err := p.Get(ctx, profileID)
	if err != nil {
		return nil, fmt.Errorf("load profile %d: %w", profileID, err)
	}
	return p.ContextFor(ctx, pr, search)
}

// ContextFor builds a decision context for any profile, saved or not (the
// Profiles screen previews unsaved edits through it).
func (p *Profiles) ContextFor(ctx context.Context, pr decision.Profile, search string) (*decision.Context, error) {
	if pr.FormatScores == nil {
		pr.FormatScores = map[int]int{}
	}
	defs, err := p.Definitions(ctx)
	if pr.Kind == "music" {
		defs, err = p.MusicDefinitions(ctx)
	}
	if err != nil {
		return nil, err
	}
	formats, err := p.Formats(ctx)
	if err != nil {
		return nil, err
	}
	delays, err := p.Delays(ctx)
	if err != nil {
		return nil, err
	}
	mm, err := p.Settings.MediaManagement(ctx)
	if err != nil {
		return nil, err
	}
	return &decision.Context{
		Now: p.Clock.Now(), Profile: pr, Definitions: defs, Formats: formats, DelayProfiles: delays,
		Settings: EngineSettings(mm), Search: search, FreeSpace: -1,
	}, nil
}
