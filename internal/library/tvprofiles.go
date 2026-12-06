package library

import (
	"context"
	"encoding/json"
	"fmt"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/decision"
	"github.com/stayarrwhile/stayarrwhile/internal/quality"
)

// ensureTVDefinitions seeds the series size limits; it never overwrites.
func (p *Profiles) ensureTVDefinitions(ctx context.Context) error {
	defs, err := p.DB.Q.ListTVQualityDefinitions(ctx)
	if err != nil {
		return fmt.Errorf("list series quality definitions: %w", err)
	}
	have := map[int64]bool{}
	for _, d := range defs {
		have[d.QualityID] = true
	}
	for _, d := range decision.DefaultTVDefinitions() {
		if have[int64(d.QualityID)] {
			continue
		}
		if err := p.DB.Q.UpsertTVQualityDefinition(ctx, dbgen.UpsertTVQualityDefinitionParams{
			QualityID: int64(d.QualityID), Title: d.Title, MinSize: d.MinSize, PreferredSize: d.PreferredSize, MaxSize: d.MaxSize,
		}); err != nil {
			return fmt.Errorf("seed series quality definition: %w", err)
		}
	}
	return nil
}

// TVDefinitions returns the series size limits keyed by quality ID.
func (p *Profiles) TVDefinitions(ctx context.Context) (map[int]decision.QualityDefinition, error) {
	rows, err := p.DB.Q.ListTVQualityDefinitions(ctx)
	if err != nil {
		return nil, fmt.Errorf("list series quality definitions: %w", err)
	}
	out := make(map[int]decision.QualityDefinition, len(rows))
	for _, r := range rows {
		out[int(r.QualityID)] = decision.QualityDefinition{
			QualityID: int(r.QualityID), Title: r.Title, MinSize: r.MinSize, PreferredSize: r.PreferredSize, MaxSize: r.MaxSize,
		}
	}
	return out, nil
}

// TVDefinitionList returns the series limits in ladder order.
func (p *Profiles) TVDefinitionList(ctx context.Context) ([]decision.QualityDefinition, error) {
	m, err := p.TVDefinitions(ctx)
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

// SaveTVDefinition updates one series size limit. The files are checked
// against it again.
func (p *Profiles) SaveTVDefinition(ctx context.Context, d decision.QualityDefinition) (err error) {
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
	return p.DB.Q.UpsertTVQualityDefinition(ctx, dbgen.UpsertTVQualityDefinitionParams{
		QualityID: int64(d.QualityID), Title: d.Title, MinSize: d.MinSize, PreferredSize: d.PreferredSize, MaxSize: d.MaxSize,
	})
}

// SeriesContext builds a decision context for a series: its profile with
// any temporary override, its fallback when the series uses it (F16), and
// the series size limits.
func (p *Profiles) SeriesContext(ctx context.Context, profileID, seriesID int64, search string) (*decision.Context, error) {
	dctx, err := p.Context(ctx, profileID, search)
	if err != nil {
		return nil, err
	}
	defs, err := p.TVDefinitions(ctx)
	if err != nil {
		return nil, err
	}
	dctx.Definitions = defs
	p.applyOverride(ctx, dctx, "series", seriesID)
	p.applyFallback(ctx, dctx, "series", seriesID)
	return dctx, nil
}

// ItemContext builds a film's decision context with its temporary profile
// override (a storm-warning fix), when one is set, and its fallback when the
// film uses it (F16).
func (p *Profiles) ItemContext(ctx context.Context, profileID int64, kind string, id int64, search string) (*decision.Context, error) {
	dctx, err := p.Context(ctx, profileID, search)
	if err != nil {
		return nil, err
	}
	p.applyOverride(ctx, dctx, kind, id)
	p.applyFallback(ctx, dctx, kind, id)
	return dctx, nil
}

// Override is a temporary widening of an item's profile.
type Override struct {
	Allow     []int  `json:"allow"`
	Reason    string `json:"reason"`
	CreatedAt int64  `json:"createdAt"`
	ExpiresAt int64  `json:"expiresAt"`
}

// GetOverride returns an item's override, if one is in force.
func (p *Profiles) GetOverride(ctx context.Context, kind string, id int64) (Override, bool) {
	r, err := p.DB.Q.GetProfileOverride(ctx, dbgen.GetProfileOverrideParams{ItemKind: kind, ItemID: id})
	if err != nil {
		return Override{}, false
	}
	if r.ExpiresAt > 0 && r.ExpiresAt < p.Clock.Now().UnixMilli() {
		return Override{}, false
	}
	o := Override{Reason: r.Reason, CreatedAt: r.CreatedAt, ExpiresAt: r.ExpiresAt}
	_ = json.Unmarshal([]byte(r.AllowJson), &o.Allow)
	return o, true
}

// SetOverride stores an item's override.
func (p *Profiles) SetOverride(ctx context.Context, kind string, id int64, o Override) error {
	aj, _ := json.Marshal(o.Allow)
	return p.DB.Q.UpsertProfileOverride(ctx, dbgen.UpsertProfileOverrideParams{
		ItemKind: kind, ItemID: id, AllowJson: string(aj), Reason: o.Reason, CreatedAt: p.Clock.Now().UnixMilli(), ExpiresAt: o.ExpiresAt,
	})
}

// ClearOverride removes an item's override.
func (p *Profiles) ClearOverride(ctx context.Context, kind string, id int64) error {
	return p.DB.Q.DeleteProfileOverride(ctx, dbgen.DeleteProfileOverrideParams{ItemKind: kind, ItemID: id})
}

// applyOverride allows the override's extra qualities. The cutoff is
// unchanged, so a file in a for-now quality stays below cutoff and
// upgrades continue.
func (p *Profiles) applyOverride(ctx context.Context, dctx *decision.Context, kind string, id int64) {
	if o, ok := p.GetOverride(ctx, kind, id); ok {
		dctx.Profile = WithAllowed(dctx.Profile, o.Allow)
	}
}

// WithAllowed returns a copy of pr that also allows the given qualities.
func WithAllowed(pr decision.Profile, allow []int) decision.Profile {
	items := make([]decision.ProfileItem, len(pr.Items))
	copy(items, pr.Items)
	for i, it := range items {
		for _, q := range it.Members() {
			for _, a := range allow {
				if q == a {
					items[i].Allowed = true
				}
			}
		}
	}
	pr.Items = items
	return pr
}
