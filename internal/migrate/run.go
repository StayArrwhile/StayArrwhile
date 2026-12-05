package migrate

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/clock"
	"github.com/stayarrwhile/stayarrwhile/internal/db"
	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/decision"
	"github.com/stayarrwhile/stayarrwhile/internal/library"
	"github.com/stayarrwhile/stayarrwhile/internal/parser"
	"github.com/stayarrwhile/stayarrwhile/internal/quality"
	"github.com/stayarrwhile/stayarrwhile/internal/secrets"
	"github.com/stayarrwhile/stayarrwhile/internal/settings"
)

// Runner executes a plan against the StayArrwhile database. It never
// touches the old apps (the plan was read earlier) and never opens a media
// file: films are linked where they sit.
type Runner struct {
	DB       *db.DB
	Secrets  *secrets.Store
	Settings *settings.Store
	Profiles *library.Profiles
	Clock    clock.Clock
	Log      *slog.Logger
	// ItemDelay slows each item down (tests use it to kill a run midway).
	ItemDelay time.Duration
}

// RunProgress reports how far a run has got.
type RunProgress struct {
	Done  int    `json:"done"`
	Total int    `json:"total"`
	Step  string `json:"step"`
}

type execution struct {
	r       *Runner
	runID   int64
	plan    *Plan
	keyRef  func(Kind) string
	done    map[LedgerKey]LedgerEntry
	report  func(RunProgress)
	prog    RunProgress
	tags    map[string]int64 // lower label → id
	roots   map[string]int64 // local path → root folder id
	formats map[string]int64 // lower name → id
	profile map[string]int64 // target name (lower) → id
	notes   []string
}

// Execute runs the plan. keyRef returns the secret ref of an app's API key
// (the Prowlarr key feeds indexers read through Prowlarr). It is safe to
// call again after an interruption: finished items are skipped.
func (r *Runner) Execute(ctx context.Context, runID int64, plan *Plan, keyRef func(Kind) string, report func(RunProgress)) ([]string, error) {
	if report == nil {
		report = func(RunProgress) {}
	}
	x := &execution{r: r, runID: runID, plan: plan, keyRef: keyRef, report: report,
		tags: map[string]int64{}, roots: map[string]int64{}, formats: map[string]int64{}, profile: map[string]int64{}}
	if err := x.loadLedger(ctx); err != nil {
		return nil, err
	}
	a := plan.Actions()
	x.prog.Total = len(a.Tags) + len(a.Formats) + len(a.Profiles) + len(a.Delays) + len(a.Indexers) + len(a.Clients) +
		len(a.Mappings) + len(a.Films) + len(a.Carry) + 3
	steps := []struct {
		name string
		fn   func(context.Context) error
	}{
		{"Tags", x.stepTags},
		{"Root folders", x.stepRoots},
		{"Custom formats", x.stepFormats},
		{"Quality sizes", x.stepDefinitions},
		{"Quality profiles", x.stepProfiles},
		{"Delay profiles", x.stepDelays},
		{"Naming", x.stepNaming},
		{"Indexers", x.stepIndexers},
		{"Download clients", x.stepClients},
		{"Films", x.stepFilms},
		{"Kept for later phases", x.stepCarry},
	}
	for _, s := range steps {
		if err := ctx.Err(); err != nil {
			return x.notes, err
		}
		x.prog.Step = s.name
		x.report(x.prog)
		if err := s.fn(ctx); err != nil {
			return x.notes, fmt.Errorf("%s: %w", strings.ToLower(s.name), err)
		}
	}
	x.prog.Done, x.prog.Step = x.prog.Total, "Done"
	x.report(x.prog)
	return x.notes, nil
}

func (x *execution) tick(ctx context.Context, msg string) {
	x.prog.Done++
	if msg != "" {
		x.prog.Step = msg
	}
	x.report(x.prog)
	if x.r.ItemDelay > 0 {
		t := time.NewTimer(x.r.ItemDelay)
		select {
		case <-ctx.Done():
		case <-t.C:
		}
		t.Stop()
	}
}

func (x *execution) loadLedger(ctx context.Context) error {
	rows, err := x.r.DB.Q.ListMigrateItemKeys(ctx)
	if err != nil {
		return fmt.Errorf("read the import ledger: %w", err)
	}
	x.done = make(map[LedgerKey]LedgerEntry, len(rows))
	for _, row := range rows {
		e := LedgerEntry{Outcome: row.Outcome}
		if row.TargetID != nil {
			e.TargetID = *row.TargetID
		}
		x.done[LedgerKey{row.Source, row.Kind, row.SourceID}] = e
	}
	return nil
}

// item is one ledger row.
type item struct {
	source, kind, sourceID string
	app                    Kind
	title                  string
	outcome                string
	target                 int64
	reason                 string
	payload                json.RawMessage
}

// record writes a ledger row inside q's transaction.
func (x *execution) record(ctx context.Context, q *dbgen.Queries, it item) error {
	var target *int64
	if it.target != 0 {
		target = &it.target
	}
	err := q.PutMigrateItem(ctx, dbgen.PutMigrateItemParams{
		Source: it.source, Kind: it.kind, SourceID: it.sourceID, RunID: x.runID, App: string(it.app), Title: it.title,
		Outcome: it.outcome, TargetID: target, Reason: it.reason, PayloadJson: string(it.payload), At: x.r.Clock.Now().UnixMilli(),
	})
	if err != nil {
		return fmt.Errorf("record %s %s: %w", it.kind, it.title, err)
	}
	x.done[LedgerKey{it.source, it.kind, it.sourceID}] = LedgerEntry{Outcome: it.outcome, TargetID: it.target}
	return nil
}

// recordAlone writes a ledger row in its own transaction.
func (x *execution) recordAlone(ctx context.Context, it item) error {
	return x.r.DB.Tx(ctx, func(q *dbgen.Queries) error { return x.record(ctx, q, it) })
}

func (x *execution) seen(source, kind string, id any) (LedgerEntry, bool) {
	e, ok := x.done[LedgerKey{source, kind, fmt.Sprint(id)}]
	return e, ok
}

// --- steps ---

func (x *execution) stepTags(ctx context.Context) error {
	existing, err := x.r.DB.Q.ListTags(ctx)
	if err != nil {
		return err
	}
	for _, t := range existing {
		x.tags[strings.ToLower(t.Label)] = t.ID
	}
	for _, label := range x.plan.Actions().Tags {
		if _, ok := x.tags[strings.ToLower(label)]; !ok {
			t, err := x.r.DB.Q.CreateTag(ctx, label)
			if err != nil {
				return fmt.Errorf("create tag %s: %w", label, err)
			}
			x.tags[strings.ToLower(label)] = t.ID
		}
		x.tick(ctx, "")
	}
	return nil
}

func (x *execution) tagIDs(labels []string) []int64 {
	var out []int64
	for _, l := range labels {
		if id, ok := x.tags[strings.ToLower(l)]; ok {
			out = append(out, id)
		}
	}
	return out
}

func (x *execution) stepRoots(ctx context.Context) error {
	existing, err := x.r.DB.Q.ListRootFolders(ctx)
	if err != nil {
		return err
	}
	for _, rf := range existing {
		x.roots[cleanPath(rf.Path)] = rf.ID
	}
	for _, row := range x.plan.Roots {
		if !row.Reachable {
			continue
		}
		if _, ok := x.roots[cleanPath(row.Local)]; ok {
			continue
		}
		rf, err := x.r.DB.Q.CreateRootFolder(ctx, dbgen.CreateRootFolderParams{Path: row.Local, Kind: row.Kind, Now: x.r.Clock.Now().UnixMilli()})
		if err != nil {
			return fmt.Errorf("add root folder %s: %w", row.Local, err)
		}
		x.roots[cleanPath(rf.Path)] = rf.ID
		x.r.Log.Info("root folder adopted from the import", "path", rf.Path, "kind", rf.Kind)
	}
	x.tick(ctx, "")
	return nil
}

func (x *execution) stepFormats(ctx context.Context) error {
	rows, err := x.r.DB.Q.ListCustomFormats(ctx)
	if err != nil {
		return err
	}
	for _, f := range rows {
		x.formats[strings.ToLower(f.Name)] = f.ID
	}
	for _, f := range x.plan.Actions().Formats {
		it := item{source: f.Source, kind: "custom_format", sourceID: strconv.Itoa(f.SourceID), app: f.App, title: f.Name}
		if _, ok := x.seen(it.source, it.kind, it.sourceID); ok {
			x.tick(ctx, "")
			continue
		}
		switch {
		case f.SameAs != "":
			it.outcome, it.target, it.reason = OutcomeMerged, x.formats[f.SameAs], "same format as Radarr's"
			if err := x.recordAlone(ctx, it); err != nil {
				return err
			}
		case f.ExistingID != 0:
			it.outcome, it.target, it.reason = OutcomeMerged, f.ExistingID, "a format with this name already exists; yours is kept"
			if err := x.recordAlone(ctx, it); err != nil {
				return err
			}
		default:
			cf, err := decision.ParseFormatJSON(f.Raw)
			if err == nil {
				cf.Name = f.Name
				err = cf.Validate()
			}
			if err != nil {
				it.outcome, it.reason = OutcomeFailed, "couldn't read its conditions: "+err.Error()
				if err := x.recordAlone(ctx, it); err != nil {
					return err
				}
				break
			}
			specs, _ := json.Marshal(cf.Specs)
			err = x.r.DB.Tx(ctx, func(q *dbgen.Queries) error {
				row, err := q.CreateCustomFormat(ctx, dbgen.CreateCustomFormatParams{Name: cf.Name, IncludeWhenRenaming: b2i(cf.IncludeWhenRenaming), SpecsJson: string(specs), Now: x.r.Clock.Now().UnixMilli()})
				if err != nil {
					return fmt.Errorf("create custom format %s: %w", cf.Name, err)
				}
				x.formats[strings.ToLower(cf.Name)] = row.ID
				it.outcome, it.target = OutcomeImported, row.ID
				return x.record(ctx, q, it)
			})
			if err != nil {
				return err
			}
		}
		x.tick(ctx, "")
	}
	return nil
}

func (x *execution) stepDefinitions(ctx context.Context) error {
	defs := x.plan.Actions().Definitions
	if len(defs) == 0 {
		x.tick(ctx, "")
		return nil
	}
	src := x.plan.sourceOf(Radarr)
	if _, ok := x.seen(src, "quality_definitions", "all"); ok {
		x.tick(ctx, "")
		return nil
	}
	err := x.r.DB.Tx(ctx, func(q *dbgen.Queries) error {
		for _, d := range defs {
			title := d.Title
			if title == "" {
				qq, _ := quality.ByID(d.QualityID)
				title = qq.Name
			}
			if err := q.UpsertQualityDefinition(ctx, dbgen.UpsertQualityDefinitionParams{
				QualityID: int64(d.QualityID), Title: title, MinSize: d.Min, PreferredSize: d.Preferred, MaxSize: d.Max,
			}); err != nil {
				return fmt.Errorf("quality size %s: %w", title, err)
			}
		}
		return x.record(ctx, q, item{source: src, kind: "quality_definitions", sourceID: "all", app: Radarr,
			title: "Radarr quality sizes", outcome: OutcomeImported, reason: fmt.Sprintf("%d sizes", len(defs))})
	})
	x.tick(ctx, "")
	return err
}

func (x *execution) stepProfiles(ctx context.Context) error {
	for _, p := range x.plan.Actions().Profiles {
		// Already done by an earlier attempt?
		var target int64
		for _, s := range p.Sources {
			if e, ok := x.seen(s.Source, "profile", s.SourceID); ok && e.TargetID != 0 {
				target = e.TargetID
			}
		}
		outcome, reason := OutcomeImported, ""
		if target == 0 {
			pr := p.Profile
			pr.FormatScores = map[int]int{}
			for name, score := range p.Scores {
				if id, ok := x.formats[name]; ok {
					pr.FormatScores[int(id)] = score
				}
			}
			switch {
			case p.ExistingID != 0 && !p.Replace:
				target, outcome, reason = p.ExistingID, OutcomeMerged, "a StayArrwhile profile with this name is in use; yours is kept"
			default:
				pr.ID = int(p.ExistingID)
				if p.Replace {
					outcome, reason = OutcomeMerged, "replaced StayArrwhile's unused profile of the same name"
					// Radarr and Sonarr have no minimum seeders per profile: keep
					// the replaced profile's (v0.2.1).
					if cur, err := x.r.Profiles.Get(ctx, p.ExistingID); err == nil {
						pr.MinSeeders = cur.MinSeeders
					}
				}
				saved, err := x.r.Profiles.Save(ctx, pr)
				if err != nil {
					for _, s := range p.Sources {
						if err := x.recordAlone(ctx, item{source: s.Source, kind: "profile", sourceID: strconv.Itoa(s.SourceID), app: s.App,
							title: s.Name, outcome: OutcomeFailed, reason: plainErr(err)}); err != nil {
							return err
						}
					}
					x.notes = append(x.notes, fmt.Sprintf("Profile %q couldn't be created (%s); its films use the first profile instead.", p.Target, plainErr(err)))
					x.tick(ctx, "")
					continue
				}
				target = int64(saved.ID)
				if p.Kind != "film" {
					if err := x.r.DB.Q.SetQualityProfileKind(ctx, dbgen.SetQualityProfileKindParams{Kind: p.Kind, ID: target}); err != nil {
						return err
					}
				}
			}
		}
		x.profile[strings.ToLower(p.Target)] = target
		for i, s := range p.Sources {
			if _, ok := x.seen(s.Source, "profile", s.SourceID); ok {
				continue
			}
			o, why := outcome, reason
			if i > 0 {
				o, why = OutcomeMerged, "combined into “"+p.Target+"”"
			}
			if err := x.recordAlone(ctx, item{source: s.Source, kind: "profile", sourceID: strconv.Itoa(s.SourceID), app: s.App,
				title: s.Name, outcome: o, target: target, reason: why}); err != nil {
				return err
			}
		}
		x.tick(ctx, "")
	}
	return nil
}

func (x *execution) stepDelays(ctx context.Context) error {
	existing, err := x.r.Profiles.Delays(ctx)
	if err != nil {
		return err
	}
	for _, d := range x.plan.Actions().Delays {
		it := item{source: d.Source, kind: "delay_profile", sourceID: strconv.Itoa(d.SourceID), app: Radarr, title: fmt.Sprintf("Delay profile %d", d.SourceID)}
		if _, ok := x.seen(it.source, it.kind, it.sourceID); ok {
			x.tick(ctx, "")
			continue
		}
		dp := decision.DelayProfile{
			Order: d.Delay.Order, PreferredProtocol: decision.Protocol(d.Delay.PreferredProtocol),
			UsenetDelay: time.Duration(d.Delay.UsenetDelay) * time.Minute, TorrentDelay: time.Duration(d.Delay.TorrentDelay) * time.Minute,
			BypassIfHighestQuality: d.Delay.BypassIfHighestQuality,
		}
		if d.Delay.BypassIfAboveCustomFormatScore {
			dp.BypassIfScoreAbove = d.Delay.MinimumCustomFormatScore
		}
		for _, id := range x.tagIDs(d.Tags) {
			dp.Tags = append(dp.Tags, int(id))
		}
		if d.Default {
			it.title = "Default delay profile"
			for _, e := range existing {
				if len(e.Tags) == 0 {
					dp.ID, dp.Order = e.ID, e.Order
				}
			}
		}
		saved, err := x.r.Profiles.SaveDelay(ctx, dp)
		if err != nil {
			it.outcome, it.reason = OutcomeFailed, plainErr(err)
		} else {
			it.outcome, it.target = OutcomeImported, int64(saved.ID)
			if dp.ID != 0 {
				it.outcome, it.target, it.reason = OutcomeMerged, int64(dp.ID), "replaced the default delay profile"
			}
		}
		if err := x.recordAlone(ctx, it); err != nil {
			return err
		}
		x.tick(ctx, "")
	}
	return nil
}

func (x *execution) stepNaming(ctx context.Context) error {
	n := x.plan.Actions().Naming
	defer x.tick(ctx, "")
	if n == nil {
		return nil
	}
	src := x.plan.sourceOf(Radarr)
	if src == "" {
		src = x.plan.sourceOf(Sonarr)
	}
	if _, ok := x.seen(src, "naming", "settings"); ok {
		return nil
	}
	mm, err := x.r.Settings.MediaManagement(ctx)
	if err != nil {
		return err
	}
	before := mm
	if n.FilmPattern != "" {
		mm.FilmPattern = n.FilmPattern
	}
	if n.SeriesPattern != "" {
		mm.SeriesPattern = n.SeriesPattern
	}
	if n.RenameFilms != nil {
		mm.RenameFilms = *n.RenameFilms
	}
	switch n.Colon {
	case "dash", "delete":
		mm.ColonReplacement = n.Colon
	case "spaceDash", "spaceDashSpace", "smart":
		mm.ColonReplacement = "spaceDash"
	}
	it := item{source: src, kind: "naming", sourceID: "settings", app: Radarr, title: "Naming", outcome: OutcomeImported}
	if err := x.r.Settings.SaveMediaManagement(ctx, nil, mm); err != nil {
		// Keep StayArrwhile's naming, but still try the parts that are fine.
		it.outcome, it.reason = OutcomeSkipped, "the old naming couldn't be used: "+plainErr(err)
		x.notes = append(x.notes, "Naming stays as it was: "+plainErr(err))
		if rerr := x.r.Settings.SaveMediaManagement(ctx, nil, before); rerr != nil {
			// Item 172: said, not silent.
			x.r.Log.Error("naming couldn't be put back after the import's naming failed", "err", rerr)
			x.notes = append(x.notes, "Check Media management's naming: it couldn't be put back ("+plainErr(rerr)+").")
		}
	}
	return x.recordAlone(ctx, it)
}

func (x *execution) stepIndexers(ctx context.Context) error {
	for _, ix := range x.plan.Actions().Indexers {
		it := item{source: ix.Source, kind: "indexer", sourceID: strconv.Itoa(ix.SourceID), app: ix.App, title: ix.Name}
		if _, ok := x.seen(it.source, it.kind, it.sourceID); ok {
			x.tick(ctx, "")
			continue
		}
		if ix.Merge {
			it.outcome, it.reason = OutcomeMerged, "an indexer with this name or address is already set up"
			if err := x.recordAlone(ctx, it); err != nil {
				return err
			}
			x.tick(ctx, "")
			continue
		}
		key := ""
		switch {
		case ix.KeyFromSource:
			key, _ = x.r.Secrets.Get(ctx, x.keyRef(Prowlarr))
		case ix.KeyRef != "":
			key, _ = x.r.Secrets.Get(ctx, ix.KeyRef)
		}
		enabled := ix.Enabled && key != ""
		tags := x.tagIDs(ix.Tags)
		if tags == nil {
			tags = []int64{}
		}
		tj, _ := json.Marshal(tags)
		protocol := "usenet"
		if ix.Kind == "torznab" {
			protocol = "torrent"
		}
		name := ix.Name
		err := x.r.DB.Tx(ctx, func(q *dbgen.Queries) error {
			row, err := q.CreateIndexer(ctx, dbgen.CreateIndexerParams{
				Name: name, Kind: ix.Kind, Url: ix.URL, ApiPath: ix.APIPath, CategoriesJson: "[2000]",
				Priority: int64(clamp(ix.Priority, 1, 50)), Enabled: b2i(enabled), EnableRss: b2i(enabled), EnableSearch: b2i(enabled),
				Protocol: protocol, MinSeeders: int64(max(ix.MinSeeders, 1)), TagsJson: string(tj), CapsJson: "{}", Now: x.r.Clock.Now().UnixMilli(),
			})
			if err != nil {
				return err
			}
			ref := "indexer." + strconv.FormatInt(row.ID, 10) + ".apikey"
			if err := x.r.Secrets.PutTx(ctx, q, ref, key); err != nil {
				return err
			}
			if err := q.SetIndexerSecretRef(ctx, dbgen.SetIndexerSecretRefParams{SecretRef: ref, ID: row.ID}); err != nil {
				return err
			}
			it.outcome, it.target = OutcomeImported, row.ID
			if ix.Via == "prowlarr" {
				it.reason = "reads through Prowlarr's feed"
			}
			if !enabled && ix.Enabled {
				it.reason = "imported switched off: enter its API key under Indexers"
			}
			return x.record(ctx, q, it)
		})
		if err != nil {
			if isUnique(err) {
				it.outcome, it.reason = OutcomeMerged, "an indexer with this name already exists"
			} else {
				it.outcome, it.reason = OutcomeFailed, plainErr(err)
			}
			if err := x.recordAlone(ctx, it); err != nil {
				return err
			}
		} else {
			x.r.Log.Info("indexer imported", "name", name, "via", ix.Via, "enabled", enabled)
		}
		x.tick(ctx, "")
	}
	return nil
}

func (x *execution) stepClients(ctx context.Context) error {
	for _, c := range x.plan.Actions().Clients {
		it := item{source: c.Source, kind: "download_client", sourceID: strconv.Itoa(c.SourceID), app: c.App, title: c.Name}
		if _, ok := x.seen(it.source, it.kind, it.sourceID); ok {
			x.tick(ctx, "")
			continue
		}
		if c.Merge {
			it.outcome, it.reason = OutcomeMerged, "a client with this name is already set up"
			if err := x.recordAlone(ctx, it); err != nil {
				return err
			}
			x.tick(ctx, "")
			continue
		}
		secret := ""
		if c.SecretRef != "" {
			secret, _ = x.r.Secrets.Get(ctx, c.SecretRef)
		}
		enabled := c.Enabled
		err := x.r.DB.Tx(ctx, func(q *dbgen.Queries) error {
			row, err := q.CreateDownloadClient(ctx, dbgen.CreateDownloadClientParams{
				Kind: c.Kind, Name: c.Name, Host: c.Host, Port: int64(c.Port), UseSsl: b2i(c.UseSSL), UrlBase: c.URLBase,
				Username: c.Username, Category: "stayarr-films", Priority: int64(max(c.Priority, 1)), Enabled: b2i(enabled),
				RemoveCompleted: b2i(c.RemoveCompleted), Now: x.r.Clock.Now().UnixMilli(),
			})
			if err != nil {
				return err
			}
			ref := "client." + strconv.FormatInt(row.ID, 10) + ".secret"
			if err := x.r.Secrets.PutTx(ctx, q, ref, secret); err != nil {
				return err
			}
			if err := q.SetDownloadClientSecretRef(ctx, dbgen.SetDownloadClientSecretRefParams{SecretRef: ref, ID: row.ID}); err != nil {
				return err
			}
			it.outcome, it.target = OutcomeImported, row.ID
			if !enabled {
				it.reason = "imported switched off: enter its password or API key under Connections"
			}
			return x.record(ctx, q, it)
		})
		if err != nil {
			it.outcome, it.reason = OutcomeFailed, plainErr(err)
			if isUnique(err) {
				it.outcome, it.reason = OutcomeMerged, "a client with this name already exists"
			}
			if err := x.recordAlone(ctx, it); err != nil {
				return err
			}
		}
		x.tick(ctx, "")
	}
	for _, m := range x.plan.Actions().Mappings {
		_, err := x.r.DB.Q.CreateRemotePathMapping(ctx, dbgen.CreateRemotePathMappingParams{Host: m.Host, RemotePath: m.Remote, LocalPath: m.Local})
		if err != nil && !isUnique(err) {
			return fmt.Errorf("remote path mapping %s: %w", m.Remote, err)
		}
		x.tick(ctx, "")
	}
	return nil
}

func (x *execution) stepFilms(ctx context.Context) error {
	films := x.plan.Actions().Films
	var fallback int64
	if rows, err := x.r.DB.Q.ListQualityProfiles(ctx); err == nil && len(rows) > 0 {
		fallback = rows[0].ID
	}
	for i, f := range films {
		if err := ctx.Err(); err != nil {
			return err
		}
		label := fmt.Sprintf("Films · %d of %d · %s", i+1, len(films), f.Movie.Title)
		it := item{source: f.Source, kind: "film", sourceID: strconv.Itoa(f.SourceID), app: Radarr,
			title: fmt.Sprintf("%s (%d)", f.Movie.Title, f.Movie.Year)}
		if _, ok := x.seen(it.source, it.kind, it.sourceID); ok {
			x.tick(ctx, label)
			continue
		}
		var err error
		switch f.Outcome {
		case OutcomeAlready:
		case OutcomeSkip:
			it.outcome, it.reason = OutcomeSkipped, f.Reason
			err = x.recordAlone(ctx, it)
		case OutcomeMerge:
			it.outcome, it.target, it.reason = OutcomeMerged, f.ExistingID, f.Reason
			err = x.recordAlone(ctx, it)
		default:
			err = x.importFilm(ctx, f, it, fallback)
		}
		if err != nil {
			return err
		}
		x.tick(ctx, label)
	}
	return nil
}

func (x *execution) importFilm(ctx context.Context, f *FilmAction, it item, fallback int64) error {
	m := f.Movie
	profileID := x.profile[strings.ToLower(f.Profile)]
	if profileID == 0 {
		profileID = fallback
	}
	var rootID *int64
	dir := cleanPath(f.Path)
	best := -1
	for p, id := range x.roots {
		if (dir == p || strings.HasPrefix(dir, strings.TrimRight(p, "/")+"/")) && len(p) > best {
			id := id
			rootID, best = &id, len(p)
		}
	}
	minAvail := m.MinimumAvailability
	if !contains(library.MinimumAvailabilities, minAvail) {
		minAvail = "released"
	}
	cinema, digital, physical := day(m.InCinemas), day(m.DigitalRelease), day(m.PhysicalRelease)
	status := map[string]string{"released": "Released", "inCinemas": "Released", "announced": "Post Production", "tba": "Planned"}[m.Status]
	poster, backdrop := "", ""
	for _, img := range m.Images {
		p := tmdbPath(img.RemoteURL)
		switch img.CoverType {
		case "poster":
			poster = p
		case "fanart":
			backdrop = p
		}
	}
	alt := []string{}
	for _, t := range m.AlternateTitles {
		if t.Title != "" && len(alt) < 20 {
			alt = append(alt, t.Title)
		}
	}
	altJSON, _ := json.Marshal(alt)
	genres := m.Genres
	if genres == nil {
		genres = []string{}
	}
	genresJSON, _ := json.Marshal(genres)
	lang := ""
	if m.OriginalLanguage != nil && decision.LanguageID(m.OriginalLanguage.Name) > 0 {
		lang = strings.ToLower(m.OriginalLanguage.Name)
	}
	rating := m.Ratings.Tmdb.Value
	if rating == 0 {
		rating = m.Ratings.Value
	}
	added := parseTime(m.Added)
	if added == 0 {
		added = x.r.Clock.Now().UnixMilli()
	}
	err := x.r.DB.Tx(ctx, func(q *dbgen.Queries) error {
		film, err := q.CreateFilm(ctx, dbgen.CreateFilmParams{
			TmdbID: int64(m.TmdbID), ImdbID: m.ImdbID, Title: m.Title, OriginalTitle: m.OriginalTitle, SortTitle: library.SortTitle(m.Title),
			CleanTitle: parser.CleanTitle(m.Title), Year: int64(m.Year), Overview: m.Overview, Runtime: int64(m.Runtime),
			TmdbStatus: status, Studio: m.Studio, Certification: m.Certification, GenresJson: string(genresJSON),
			OriginalLanguage: lang, AltTitlesJson: string(altJSON), PosterPath: poster, BackdropPath: backdrop,
			Rating: rating, Popularity: m.Popularity, Monitored: b2i(m.Monitored), ProfileID: profileID, RootFolderID: rootID,
			Path: dir, MinimumAvailability: minAvail, CinemaRelease: cinema, DigitalRelease: digital, PhysicalRelease: physical,
			AvailableAt: library.AvailableAt(minAvail, status, cinema, digital, physical), AddedAt: added, RefreshedAt: 0,
		})
		if err != nil {
			return err
		}
		for _, t := range x.tagIDs(f.Tags) {
			if err := q.AddItemTag(ctx, dbgen.AddItemTagParams{ItemKind: "film", ItemID: film.ID, TagID: t}); err != nil {
				return err
			}
		}
		it.outcome, it.target = OutcomeImported, film.ID
		it.reason = f.Reason
		if f.HasFile && m.MovieFile != nil {
			if err := x.linkFile(ctx, q, film.ID, f.FilePath, m.MovieFile); err != nil {
				return err
			}
			it.reason = "file linked in place"
		}
		return x.record(ctx, q, it)
	})
	if err != nil {
		it.outcome, it.target = OutcomeFailed, 0
		it.reason = plainErr(err)
		if isUnique(err) {
			it.reason = "another film in StayArrwhile already uses its folder or TMDB id"
		}
		return x.recordAlone(ctx, it)
	}
	return nil
}

// linkFile records the film's existing file. The file itself isn't opened,
// moved or renamed.
func (x *execution) linkFile(ctx context.Context, q *dbgen.Queries, filmID int64, p string, mf *rMovieFile) error {
	qid := mf.Quality.Quality.ID
	if qq, ok := quality.ByID(qid); !ok || !strings.EqualFold(qq.Name, mf.Quality.Quality.Name) {
		if qq, ok := quality.ByName(mf.Quality.Quality.Name); ok {
			qid = qq.ID
		} else {
			qid = 0
		}
	}
	langs := []string{}
	for _, l := range mf.Languages {
		if l.Name != "" {
			langs = append(langs, strings.ToLower(l.Name))
		}
	}
	lj, _ := json.Marshal(langs)
	info := "{}"
	if len(mf.MediaInfo) > 0 && mf.MediaInfo[0] == '{' {
		info = string(mf.MediaInfo)
	}
	added := parseTime(mf.DateAdded)
	if added == 0 {
		added = x.r.Clock.Now().UnixMilli()
	}
	if existing, err := q.GetMediaFileByPath(ctx, p); err == nil {
		return fmt.Errorf("%s is already linked to another item (file %d)", p, existing.ID)
	} else if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	row, err := q.CreateMediaFile(ctx, dbgen.CreateMediaFileParams{
		Kind: "film", ItemID: filmID, Path: p, Size: mf.Size, QualityID: int64(qid),
		RevisionVersion: int64(max(mf.Quality.Revision.Version, 1)), RevisionReal: int64(mf.Quality.Revision.Real),
		IsRepack: b2i(mf.Quality.Revision.IsRepack), CfScore: int64(mf.CustomFormatScore), ReleaseGroup: mf.ReleaseGroup,
		SceneName: mf.SceneName, Edition: mf.Edition, LanguagesJson: string(lj), MediainfoJson: info, DateAdded: added,
	})
	if err != nil {
		return err
	}
	return q.SetFilmFile(ctx, dbgen.SetFilmFileParams{ID: filmID, FileID: &row.ID})
}

func (x *execution) stepCarry(ctx context.Context) error {
	carry := x.plan.Actions().Carry
	// Group by kind so the progress line reads well.
	order := make([]int, len(carry))
	for i := range order {
		order[i] = i
	}
	sort.SliceStable(order, func(i, j int) bool { return carry[order[i]].Phase < carry[order[j]].Phase })
	for _, i := range order {
		c := carry[i]
		if _, ok := x.seen(c.Source, c.Kind, c.SourceID); ok || c.Done {
			x.tick(ctx, "")
			continue
		}
		if err := x.recordAlone(ctx, item{source: c.Source, kind: c.Kind, sourceID: c.SourceID, app: c.App, title: c.Title,
			outcome: OutcomeCarried, reason: "carried: brought in right after the import", payload: c.Payload}); err != nil {
			return err
		}
		x.tick(ctx, fmt.Sprintf("Carrying %s · %s", carryLabel(c.Kind), c.Title))
	}
	return nil
}

func carryLabel(kind string) string {
	switch kind {
	case "series":
		return "series"
	case "artist":
		return "artists"
	case "user":
		return "users"
	case "request":
		return "requests"
	}
	return strings.ReplaceAll(kind, "_", " ") + "s"
}

// --- helpers ---

func (p *Plan) sourceOf(k Kind) string {
	for _, a := range p.Apps {
		if a.Kind == k && a.Status == StatusConnected {
			return string(k) + "@" + NormaliseURL(a.URL)
		}
	}
	return ""
}
