package library

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/decision"
	"github.com/stayarrwhile/stayarrwhile/internal/quality"
)

// Release types a metadata profile can include (phase 8). album, ep and
// single are MusicBrainz primary types; live and compilation secondary
// ones; other stands for every other secondary type (soundtrack, remix,
// demo, spoken word, DJ mix…) and the primary types broadcast and other.
var ReleaseTypes = []string{"album", "ep", "single", "live", "compilation", "other"}

// MetadataProfile says which release types an artist's albums include.
type MetadataProfile struct {
	ID    int64    `json:"id"`
	Name  string   `json:"name"`
	Types []string `json:"types"`
	// ArtistCount is how many artists use it.
	ArtistCount int  `json:"artistCount"`
	Default     bool `json:"default"`
}

// DefaultMetadataProfile is the name new artists get.
const DefaultMetadataProfile = "Albums + EPs"

var defaultMetadataProfiles = []MetadataProfile{
	{Name: DefaultMetadataProfile, Types: []string{"album", "ep"}},
	{Name: "Albums only", Types: []string{"album"}},
	{Name: "Albums, EPs and live", Types: []string{"album", "ep", "live"}},
	{Name: "Everything", Types: slices.Clone(ReleaseTypes)},
}

// metadataTarget maps the phase 3 import's preset values to profile names.
var metadataTarget = map[string]string{"albums": "Albums only", "albums-eps": DefaultMetadataProfile, "everything": "Everything"}

// MetadataProfileFor returns the profile name a phase 3 preset maps to.
func MetadataProfileFor(preset string) string {
	if n, ok := metadataTarget[preset]; ok {
		return n
	}
	return DefaultMetadataProfile
}

// TypesMatch reports whether a release group with these MusicBrainz types
// belongs in a profile with types.
func TypesMatch(types []string, primary string, secondary []string) bool {
	has := func(t string) bool { return slices.Contains(types, t) }
	p := strings.ToLower(primary)
	switch p {
	case "album", "ep", "single":
		if !has(p) {
			return false
		}
	case "":
		if !has("album") {
			return false
		}
	default: // broadcast, other
		if !has("other") {
			return false
		}
	}
	for _, s := range secondary {
		switch k := strings.ToLower(s); k {
		case "live", "compilation":
			if !has(k) {
				return false
			}
		default:
			if !has("other") {
				return false
			}
		}
	}
	return true
}

func metadataFromRow(r dbgen.MetadataProfile) MetadataProfile {
	m := MetadataProfile{ID: r.ID, Name: r.Name, Types: []string{}, Default: r.Name == DefaultMetadataProfile}
	_ = json.Unmarshal([]byte(r.TypesJson), &m.Types)
	return m
}

// ensureMusicDefaults seeds metadata profiles, music size limits, the
// music custom formats and the music quality profiles. It never
// overwrites the owner's edits.
func (p *Profiles) ensureMusicDefaults(ctx context.Context) error {
	mps, err := p.DB.Q.ListMetadataProfiles(ctx)
	if err != nil {
		return fmt.Errorf("list metadata profiles: %w", err)
	}
	if len(mps) == 0 {
		for _, m := range defaultMetadataProfiles {
			tj, _ := json.Marshal(m.Types)
			if _, err := p.DB.Q.CreateMetadataProfile(ctx, dbgen.CreateMetadataProfileParams{Name: m.Name, TypesJson: string(tj), Now: p.Clock.Now().UnixMilli()}); err != nil {
				return fmt.Errorf("seed metadata profile: %w", err)
			}
		}
	}
	defs, err := p.DB.Q.ListMusicQualityDefinitions(ctx)
	if err != nil {
		return fmt.Errorf("list music sizes: %w", err)
	}
	have := map[int64]bool{}
	for _, d := range defs {
		have[d.QualityID] = true
	}
	for _, d := range decision.DefaultMusicDefinitions() {
		if have[int64(d.QualityID)] {
			continue
		}
		if err := p.DB.Q.UpsertMusicQualityDefinition(ctx, dbgen.UpsertMusicQualityDefinitionParams{
			QualityID: int64(d.QualityID), Title: d.Title, MinSize: d.MinSize, PreferredSize: d.PreferredSize, MaxSize: d.MaxSize,
		}); err != nil {
			return fmt.Errorf("seed music size: %w", err)
		}
	}
	music, err := p.DB.Q.ListQualityProfilesByKind(ctx, "music")
	if err != nil {
		return fmt.Errorf("list music profiles: %w", err)
	}
	if len(music) > 0 {
		return p.upgradeFactoryMusic(ctx, music)
	}
	// Formats first (by name, so an imported format of the same name is used).
	ids := map[string]int{}
	existing, err := p.Formats(ctx)
	if err != nil {
		return err
	}
	for _, f := range existing {
		ids[strings.ToLower(f.Name)] = f.ID
	}
	for _, f := range decision.DefaultMusicFormats() {
		if _, ok := ids[strings.ToLower(f.Name)]; ok {
			continue
		}
		saved, err := p.SaveFormat(ctx, f)
		if err != nil {
			return fmt.Errorf("seed music format %s: %w", f.Name, err)
		}
		ids[strings.ToLower(f.Name)] = saved.ID
	}
	profiles, scores := decision.DefaultMusicProfiles()
	for _, pr := range profiles {
		pr.FormatScores = map[int]int{}
		for name, sc := range scores[pr.Name] {
			if id, ok := ids[strings.ToLower(name)]; ok {
				pr.FormatScores[id] = sc
			}
		}
		if _, err := p.DB.Q.GetQualityProfileByName(ctx, pr.Name); err == nil {
			continue // a film profile already has the name
		}
		if _, err := p.Save(ctx, pr); err != nil {
			return fmt.Errorf("seed music profile %s: %w", pr.Name, err)
		}
	}
	return nil
}

// upgradeFactoryMusic gives the lossless default profiles, where they are
// still as seeded before v0.4.3, the minimum score that lets vinyl rips
// through, ranked lower (audit R1-11). A profile the owner changed is left
// alone.
func (p *Profiles) upgradeFactoryMusic(ctx context.Context, rows []dbgen.QualityProfile) error {
	formats, err := p.Formats(ctx)
	if err != nil {
		return err
	}
	names := map[int]string{}
	for _, f := range formats {
		names[f.ID] = strings.ToLower(f.Name)
	}
	profiles, scores := decision.DefaultMusicProfiles()
	for _, factory := range profiles {
		if factory.MinFormatScore == 0 {
			continue
		}
		for _, r := range rows {
			if r.Name != factory.Name {
				continue
			}
			cur, err := p.Get(ctx, r.ID)
			if err != nil {
				return err
			}
			if !sameFactoryMusic(cur, factory, scores[factory.Name], names) {
				continue
			}
			cur.MinFormatScore = factory.MinFormatScore
			if _, err := p.Save(ctx, cur); err != nil {
				return fmt.Errorf("let vinyl rips through %s: %w", cur.Name, err)
			}
		}
	}
	return nil
}

// sameFactoryMusic reports whether a saved music profile still has the
// settings a default profile was seeded with before v0.4.3.
func sameFactoryMusic(cur, factory decision.Profile, scores map[string]int, names map[int]string) bool {
	ci, _ := json.Marshal(cur.Items)
	fi, _ := json.Marshal(factory.Items)
	if string(ci) != string(fi) || cur.Cutoff != factory.Cutoff || cur.UpgradeAllowed != factory.UpgradeAllowed ||
		cur.MinFormatScore != 0 || cur.CutoffFormatScore != factory.CutoffFormatScore || len(cur.RequiredFormats) != 0 {
		return false
	}
	have := 0
	for id, sc := range cur.FormatScores {
		if sc == 0 {
			continue
		}
		want, ok := 0, false
		for name, s := range scores {
			if strings.ToLower(name) == names[id] {
				want, ok = s, true
			}
		}
		if !ok || want != sc {
			return false
		}
		have++
	}
	return have == len(scores)
}

// MetadataProfiles lists metadata profiles with usage counts.
func (p *Profiles) MetadataProfiles(ctx context.Context) ([]MetadataProfile, error) {
	rows, err := p.DB.Q.ListMetadataProfiles(ctx)
	if err != nil {
		return nil, fmt.Errorf("list metadata profiles: %w", err)
	}
	out := make([]MetadataProfile, 0, len(rows))
	for _, r := range rows {
		m := metadataFromRow(r)
		n, _ := p.DB.Q.CountArtistsWithMetadataProfile(ctx, r.ID)
		m.ArtistCount = int(n)
		out = append(out, m)
	}
	return out, nil
}

// MetadataProfile loads one.
func (p *Profiles) MetadataProfile(ctx context.Context, id int64) (MetadataProfile, error) {
	r, err := p.DB.Q.GetMetadataProfile(ctx, id)
	if err != nil {
		return MetadataProfile{}, notFound(err)
	}
	return metadataFromRow(r), nil
}

// DefaultMetadataProfileID returns the "Albums + EPs" profile (or the first).
func (p *Profiles) DefaultMetadataProfileID(ctx context.Context) (int64, error) {
	if r, err := p.DB.Q.GetMetadataProfileByName(ctx, DefaultMetadataProfile); err == nil {
		return r.ID, nil
	}
	rows, err := p.DB.Q.ListMetadataProfiles(ctx)
	if err != nil || len(rows) == 0 {
		return 0, problem(422, "No metadata profile", "There's no metadata profile to use.", "Create one under Profiles · Music.")
	}
	return rows[0].ID, nil
}

// SaveMetadataProfile creates (ID 0) or updates a metadata profile.
func (p *Profiles) SaveMetadataProfile(ctx context.Context, m MetadataProfile) (MetadataProfile, error) {
	m.Name = strings.TrimSpace(m.Name)
	if m.Name == "" || len(m.Name) > 60 {
		return m, &Problem{Status: 422, Title: "Name the profile", Detail: "A metadata profile needs a name of 1 to 60 characters.", Fix: "Type a name such as Albums + EPs.", Field: "name"}
	}
	var types []string
	for _, t := range m.Types {
		t = strings.ToLower(strings.TrimSpace(t))
		if !slices.Contains(ReleaseTypes, t) {
			return m, &Problem{Status: 422, Title: "Unknown release type", Detail: fmt.Sprintf("%q isn't a release type.", t), Fix: "Pick from album, EP, single, live, compilation and other.", Field: "types"}
		}
		if !slices.Contains(types, t) {
			types = append(types, t)
		}
	}
	if !slices.Contains(types, "album") && !slices.Contains(types, "ep") && !slices.Contains(types, "single") {
		return m, &Problem{Status: 422, Title: "Nothing to monitor", Detail: "Include at least albums, EPs or singles, or no release would ever be added.", Fix: "Switch on albums.", Field: "types"}
	}
	tj, _ := json.Marshal(types)
	if m.ID == 0 {
		row, err := p.DB.Q.CreateMetadataProfile(ctx, dbgen.CreateMetadataProfileParams{Name: m.Name, TypesJson: string(tj), Now: p.Clock.Now().UnixMilli()})
		if err != nil {
			if strings.Contains(err.Error(), "UNIQUE") {
				return m, &Problem{Status: 409, Title: "Name taken", Detail: fmt.Sprintf("A metadata profile called %s already exists.", m.Name), Fix: "Pick another name.", Field: "name"}
			}
			return m, fmt.Errorf("create metadata profile: %w", err)
		}
		return metadataFromRow(row), nil
	}
	if _, err := p.DB.Q.GetMetadataProfile(ctx, m.ID); err != nil {
		return m, notFound(err)
	}
	if err := p.DB.Q.UpdateMetadataProfile(ctx, dbgen.UpdateMetadataProfileParams{ID: m.ID, Name: m.Name, TypesJson: string(tj)}); err != nil {
		return m, fmt.Errorf("update metadata profile: %w", err)
	}
	return p.MetadataProfile(ctx, m.ID)
}

// DeleteMetadataProfile removes a profile no artist uses.
func (p *Profiles) DeleteMetadataProfile(ctx context.Context, id int64) error {
	n, err := p.DB.Q.CountArtistsWithMetadataProfile(ctx, id)
	if err != nil {
		return err
	}
	if n > 0 {
		return problem(409, "Still in use", fmt.Sprintf("%d artists use this metadata profile.", n), "Move them to another profile first.")
	}
	return p.DB.Q.DeleteMetadataProfile(ctx, id)
}

// MusicDefinitions returns the music size limits keyed by quality.
func (p *Profiles) MusicDefinitions(ctx context.Context) (map[int]decision.QualityDefinition, error) {
	rows, err := p.DB.Q.ListMusicQualityDefinitions(ctx)
	if err != nil {
		return nil, fmt.Errorf("list music sizes: %w", err)
	}
	out := make(map[int]decision.QualityDefinition, len(rows))
	for _, r := range rows {
		out[int(r.QualityID)] = decision.QualityDefinition{QualityID: int(r.QualityID), Title: r.Title, MinSize: r.MinSize,
			PreferredSize: r.PreferredSize, MaxSize: r.MaxSize}
	}
	return out, nil
}

// MusicDefinitionList returns the music limits in ladder order.
func (p *Profiles) MusicDefinitionList(ctx context.Context) ([]decision.QualityDefinition, error) {
	m, err := p.MusicDefinitions(ctx)
	if err != nil {
		return nil, err
	}
	out := []decision.QualityDefinition{}
	for _, q := range append([]quality.Quality{quality.Unknown}, quality.Music...) {
		if d, ok := m[q.ID]; ok {
			out = append(out, d)
		}
	}
	return out, nil
}

// SaveMusicDefinition updates one music size limit.
func (p *Profiles) SaveMusicDefinition(ctx context.Context, d decision.QualityDefinition) error {
	q, ok := quality.ByID(d.QualityID)
	if !ok || (q.Source != quality.SourceAudio && q.ID != quality.Unknown.ID) {
		return problem(422, "Unknown quality", fmt.Sprintf("There's no music quality with id %d.", d.QualityID), "Use an id from the music quality list.")
	}
	if d.MinSize < 0 || (d.MaxSize > 0 && d.MaxSize < d.MinSize) || d.PreferredSize < 0 {
		return problem(422, "Size limits don't fit", fmt.Sprintf("%s: the minimum must be at most the maximum.", q.Name), "Lower the minimum or raise the maximum (0 means no maximum).")
	}
	if d.Title == "" {
		d.Title = q.Name
	}
	return p.DB.Q.UpsertMusicQualityDefinition(ctx, dbgen.UpsertMusicQualityDefinitionParams{
		QualityID: int64(d.QualityID), Title: d.Title, MinSize: d.MinSize, PreferredSize: d.PreferredSize, MaxSize: d.MaxSize,
	})
}

// MusicProfiles lists the music quality profiles.
func (p *Profiles) MusicProfiles(ctx context.Context) ([]decision.Profile, error) {
	rows, err := p.DB.Q.ListQualityProfilesByKind(ctx, "music")
	if err != nil {
		return nil, fmt.Errorf("list music profiles: %w", err)
	}
	scores, err := p.DB.Q.ListAllProfileScores(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]decision.Profile, 0, len(rows))
	for _, r := range rows {
		pr, err := p.fromRow(r, scores)
		if err != nil {
			return nil, err
		}
		out = append(out, pr)
	}
	return out, nil
}

// MusicContext builds an album's decision context: its music profile, the
// music size limits (Context picks them by the profile's kind) and the
// profile's fallback when the album uses it (F16; albumID 0: none).
func (p *Profiles) MusicContext(ctx context.Context, profileID, albumID int64, search string) (*decision.Context, error) {
	dctx, err := p.Context(ctx, profileID, search)
	if err != nil {
		return nil, err
	}
	p.applyFallback(ctx, dctx, "album", albumID)
	return dctx, nil
}

// VideoFormats lists the custom formats for films and series: every one
// but the music formats, which the Radarr and Sonarr compat APIs (and
// Recyclarr) never see.
func (p *Profiles) VideoFormats(ctx context.Context) ([]decision.CustomFormat, error) {
	all, err := p.Formats(ctx)
	if err != nil {
		return nil, err
	}
	out := all[:0:0]
	for _, f := range all {
		if !decision.IsMusicFormat(f) {
			out = append(out, f)
		}
	}
	return out, nil
}
