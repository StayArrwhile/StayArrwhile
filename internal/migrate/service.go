package migrate

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/clock"
	"github.com/stayarrwhile/stayarrwhile/internal/db"
	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/events"
	"github.com/stayarrwhile/stayarrwhile/internal/jobs"
	"github.com/stayarrwhile/stayarrwhile/internal/library"
	"github.com/stayarrwhile/stayarrwhile/internal/pathmatch"
	"github.com/stayarrwhile/stayarrwhile/internal/secrets"
	"github.com/stayarrwhile/stayarrwhile/internal/settings"
)

// Job kinds.
const (
	JobScan = "migrate_scan"
	JobRun  = "migrate_run"
)

// EventChanged is published when a scan or run changes state.
const EventChanged = "migrate.changed"

// settingsKey holds the sources (no secrets).
const settingsKey = "migrate.sources"

// SourceConfig is one app as the owner configured it.
type SourceConfig struct {
	Kind     Kind   `json:"kind"`
	URL      string `json:"url"`
	Enabled  bool   `json:"enabled"`
	KeyLast4 string `json:"keyLast4,omitempty"`
}

// Sources is the owner's list of old apps.
type Sources struct {
	Host string         `json:"host"`
	Apps []SourceConfig `json:"apps"`
}

// SourceInput updates one app. A nil APIKey keeps the stored key; "" clears it.
type SourceInput struct {
	Kind    Kind
	URL     string
	Enabled bool
	APIKey  *string
}

// FieldError is a problem with one input field.
type FieldError struct {
	Field, Msg string
}

func (e *FieldError) Error() string { return e.Msg }

// ErrNotFound means there's no such run.
var ErrNotFound = errors.New("no such import")

// Problem is a user-facing refusal (blocked start, wrong state).
type Problem struct {
	Status             int
	Title, Detail, Fix string
}

func (p *Problem) Error() string { return p.Title + ": " + p.Detail }

// Service ties sources, scans, plans and runs together.
type Service struct {
	DB       *db.DB
	Secrets  *secrets.Store
	Settings *settings.Store
	Profiles *library.Profiles
	Jobs     *jobs.Queue
	Bus      *events.Bus
	Clock    clock.Clock
	Log      *slog.Logger
	Client   *Client
	// FS is how files are checked (Stat only). Nil uses the real disk.
	FS FS
	// HostPaths are the other names of the folders StayArrwhile sees (the
	// share as //nas/share and P:, mounted at /media), so the old apps'
	// root folders map by themselves (field notes item 1).
	HostPaths []pathmatch.Alias
	// ItemDelay slows the run (tests).
	ItemDelay time.Duration
	// AfterRun queues follow-up work (a metadata refresh) and says what
	// was queued, in plain words.
	AfterRun func(ctx context.Context) []string
	// AfterSeries runs once carried series are in (a metadata refresh).
	AfterSeries func(ctx context.Context) []string

	mu sync.Mutex // one scan or start decision at a time
}

type osFS struct{}

func (osFS) Stat(name string) (fs.FileInfo, error) { return os.Stat(name) }

func (s *Service) fsys() FS {
	if s.FS != nil {
		return s.FS
	}
	return osFS{}
}

// Register adds the scan and run job kinds.
func (s *Service) Register(q *jobs.Queue) {
	q.Register(jobs.Kind{Name: JobScan, Label: "Import scan", Pool: "migrate", Handler: s.scanJob})
	q.Register(jobs.Kind{Name: JobRun, Label: "Import", Pool: "migrate", Handler: s.runJob})
}

func keyRef(k Kind) string { return "migrate.source." + string(k) + ".apikey" }

// --- sources ---

// Sources returns the configured apps, one per kind, in display order.
func (s *Service) Sources(ctx context.Context) (Sources, error) {
	var src Sources
	if err := s.Settings.LoadJSON(ctx, settingsKey, &src); err != nil {
		return src, err
	}
	have := map[Kind]SourceConfig{}
	for _, a := range src.Apps {
		have[a.Kind] = a
	}
	out := Sources{Host: src.Host}
	for _, k := range Kinds {
		a, ok := have[k]
		if !ok {
			a = SourceConfig{Kind: k, URL: DefaultURL(k, src.Host), Enabled: true}
		}
		out.Apps = append(out.Apps, a)
	}
	return out, nil
}

// SaveSources stores the host and apps, encrypting any API key given.
func (s *Service) SaveSources(ctx context.Context, host string, in []SourceInput) (Sources, error) {
	host = strings.TrimSpace(host)
	cur, err := s.Sources(ctx)
	if err != nil {
		return cur, err
	}
	byKind := map[Kind]*SourceConfig{}
	for i := range cur.Apps {
		byKind[cur.Apps[i].Kind] = &cur.Apps[i]
	}
	if host != cur.Host {
		// A new host moves every app still on its default address.
		for _, a := range cur.Apps {
			if a.URL == "" || a.URL == DefaultURL(a.Kind, cur.Host) {
				byKind[a.Kind].URL = DefaultURL(a.Kind, host)
			}
		}
		cur.Host = host
	}
	for _, x := range in {
		a, ok := byKind[x.Kind]
		if !ok {
			return cur, &FieldError{"apps", fmt.Sprintf("%q isn't one of the apps StayArrwhile imports from.", x.Kind)}
		}
		a.Enabled = x.Enabled
		u := strings.TrimSpace(x.URL)
		if u == "" {
			u = DefaultURL(x.Kind, cur.Host)
		}
		if u != "" {
			n := NormaliseURL(u)
			if n == "" {
				return cur, &FieldError{string(x.Kind) + ".url", fmt.Sprintf("%q isn't an address. Use something like http://192.0.2.20:%d.", u, x.Kind.DefaultPort())}
			}
			u = n
		}
		a.URL = u
		if x.APIKey != nil {
			k := strings.TrimSpace(*x.APIKey)
			if k == "" {
				if err := s.Secrets.Delete(ctx, keyRef(x.Kind)); err != nil {
					return cur, err
				}
				a.KeyLast4 = ""
			} else {
				if err := s.Secrets.Put(ctx, keyRef(x.Kind), k); err != nil {
					return cur, err
				}
				a.KeyLast4 = last4(k)
			}
		}
	}
	if err := s.Settings.SaveJSON(ctx, settingsKey, cur); err != nil {
		return cur, err
	}
	return cur, nil
}

func last4(k string) string {
	if len(k) <= 4 {
		return strings.Repeat("•", len(k))
	}
	return k[len(k)-4:]
}

func (s *Service) endpoints(ctx context.Context) ([]Endpoint, error) {
	src, err := s.Sources(ctx)
	if err != nil {
		return nil, err
	}
	var out []Endpoint
	for _, a := range src.Apps {
		e := Endpoint{Kind: a.Kind}
		if a.Enabled {
			e.URL = a.URL
			if k, err := s.Secrets.Get(ctx, keyRef(a.Kind)); err == nil {
				e.APIKey = k
			} else if !errors.Is(err, secrets.ErrNotFound) {
				return nil, err
			}
		}
		out = append(out, e)
	}
	return out, nil
}

// Probe checks every enabled app without reading data (the "Look for my
// apps" button).
func (s *Service) Probe(ctx context.Context) ([]Probe, error) {
	eps, err := s.endpoints(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Probe, len(eps))
	var wg sync.WaitGroup
	for i, e := range eps {
		wg.Add(1)
		go func() {
			defer wg.Done()
			pc, cancel := context.WithTimeout(ctx, 8*time.Second)
			defer cancel()
			out[i] = s.Client.ProbeApp(pc, e)
		}()
	}
	wg.Wait()
	return out, nil
}

// --- scan ---

// Scan starts reading the old apps in the background and returns the run.
func (s *Service) Scan(ctx context.Context) (dbgen.MigrateRun, jobs.View, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if latest, err := s.DB.Q.LatestMigrateRun(ctx); err == nil && (latest.Status == "queued" || latest.Status == "running") {
		return latest, jobs.View{}, &Problem{409, "An import is running", "Wait for the running import to finish before scanning again.", "Watch its progress on this page."}
	}
	run, err := s.DB.Q.CreateMigrateRun(ctx, dbgen.CreateMigrateRunParams{Now: s.Clock.Now().UnixMilli(), SourceJson: "[]"})
	if err != nil {
		return run, jobs.View{}, fmt.Errorf("start an import scan: %w", err)
	}
	v, _, err := s.Jobs.Enqueue(ctx, JobScan, map[string]int64{"runId": run.ID}, jobs.EnqueueOptions{})
	if err != nil {
		return run, v, err
	}
	if err := s.DB.Q.SetMigrateRunJob(ctx, dbgen.SetMigrateRunJobParams{JobID: &v.ID, ID: run.ID}); err != nil {
		return run, v, err
	}
	s.changed(run.ID, "scanning")
	return run, v, nil
}

type scanSource struct {
	Apps    []Probe `json:"apps"`
	Gets    int64   `json:"gets"`
	Refused int64   `json:"refused"`
}

func (s *Service) scanJob(ctx context.Context, r *jobs.Run) error {
	var a struct {
		RunID int64 `json:"runId"`
	}
	if err := r.Args(&a); err != nil {
		return err
	}
	run, err := s.DB.Q.GetMigrateRun(ctx, a.RunID)
	if err != nil {
		return jobs.Permanent(fmt.Errorf("import %d: %w", a.RunID, err))
	}
	if run.Status != "scanning" {
		return nil
	}
	fail := func(err error) error {
		if ferr := s.DB.Q.FailMigrateScan(context.WithoutCancel(ctx), dbgen.FailMigrateScanParams{Error: err.Error(), Now: s.Clock.Now().UnixMilli(), ID: run.ID}); ferr != nil {
			s.Log.Error("the import's scan failed, and that couldn't be saved", "run", run.ID, "err", ferr, "scan_err", err)
		}
		s.changed(run.ID, "failed")
		return jobs.Permanent(err)
	}
	eps, err := s.endpoints(ctx)
	if err != nil {
		return fail(err)
	}
	prefix := "migrate.run." + strconv.FormatInt(run.ID, 10)
	g0, x0 := s.Client.Requests()
	snap, err := s.Client.Fetch(ctx, eps, prefix, func(ctx context.Context, ref, value string) error {
		return s.Secrets.Put(ctx, ref, value)
	}, func(f float64, msg string) { r.Progress(ctx, f*0.95, msg) })
	if err != nil {
		if ctx.Err() != nil {
			return err
		}
		return fail(err)
	}
	snap.TakenAt = s.Clock.Now().UnixMilli()
	g1, x1 := s.Client.Requests()
	src := scanSource{Gets: g1 - g0, Refused: x1 - x0}
	for _, app := range snap.Apps {
		src.Apps = append(src.Apps, app.Probe)
	}
	srcJSON, _ := json.Marshal(src)
	blob, err := snap.Encode()
	if err != nil {
		return fail(err)
	}
	plan, err := s.build(ctx, snap, Decisions{})
	if err != nil {
		return fail(err)
	}
	planJSON, _ := json.Marshal(plan)
	if err := s.DB.Q.SaveMigrateScan(ctx, dbgen.SaveMigrateScanParams{
		Now: s.Clock.Now().UnixMilli(), SourceJson: string(srcJSON), Snapshot: blob, PlanJson: string(planJSON), ID: run.ID,
	}); err != nil {
		return fail(err)
	}
	if err := s.supersede(ctx, run.ID); err != nil {
		s.Log.Warn("couldn't tidy older import scans", "err", err)
	}
	found := 0
	for _, app := range snap.Apps {
		if app.Status == StatusConnected {
			found++
		}
	}
	s.Log.Info("import scan finished", "run", run.ID, "apps_answered", found, "requests", src.Gets, "films", plan.Counts.Films,
		"series", plan.Counts.Series, "conflicts", plan.Counts.Conflicts)
	r.Progress(ctx, 1, fmt.Sprintf("Scan complete · %d of %d apps answered", found, len(snap.Apps)))
	s.changed(run.ID, "planned")
	return nil
}

// supersede retires older dry runs and forgets the secrets their scans held.
func (s *Service) supersede(ctx context.Context, keep int64) error {
	if err := s.DB.Q.SupersedePlannedRuns(ctx, keep); err != nil {
		return err
	}
	refs, err := s.DB.Q.ListSecretRefs(ctx)
	if err != nil {
		return err
	}
	keepPrefix := "migrate.run." + strconv.FormatInt(keep, 10) + "."
	live := map[string]bool{keepPrefix: true}
	if runs, err := s.DB.Q.ListMigrateRuns(ctx, 50); err == nil {
		for _, r := range runs {
			if r.Status != "superseded" {
				live["migrate.run."+strconv.FormatInt(r.ID, 10)+"."] = true
			}
		}
	}
	for _, ref := range refs {
		if !strings.HasPrefix(ref, "migrate.run.") {
			continue
		}
		parts := strings.SplitN(ref, ".", 4)
		if len(parts) < 4 || live["migrate.run."+parts[2]+"."] {
			continue
		}
		if err := s.Secrets.Delete(ctx, ref); err != nil {
			return err
		}
	}
	return nil
}

// --- plan ---

// LocalState reads the StayArrwhile side a plan is built against.
func (s *Service) LocalState(ctx context.Context) (Local, error) {
	q := s.DB.Q
	l := Local{Formats: map[string]int64{}, FilmTMDB: map[int64]int64{}, FilmPaths: map[string]int64{}, Tags: map[string]int64{},
		Ledger: map[LedgerKey]LedgerEntry{}, HostPaths: s.HostPaths}
	profiles, err := q.ListQualityProfiles(ctx)
	if err != nil {
		return l, err
	}
	for _, p := range profiles {
		n, err := profileHolders(ctx, q, p.ID)
		if err != nil {
			return l, err
		}
		l.Profiles = append(l.Profiles, LocalProfile{ID: p.ID, Name: p.Name, Used: n})
	}
	formats, err := q.ListCustomFormats(ctx)
	if err != nil {
		return l, err
	}
	for _, f := range formats {
		l.Formats[strings.ToLower(f.Name)] = f.ID
	}
	roots, err := q.ListRootFolders(ctx)
	if err != nil {
		return l, err
	}
	for _, r := range roots {
		l.Roots = append(l.Roots, LocalRoot{ID: r.ID, Path: r.Path, Kind: r.Kind})
	}
	ids, err := q.ListFilmTMDBIDs(ctx)
	if err != nil {
		return l, err
	}
	for _, f := range ids {
		l.FilmTMDB[f.TmdbID] = f.ID
	}
	ixs, err := q.ListIndexers(ctx)
	if err != nil {
		return l, err
	}
	for _, ix := range ixs {
		l.Indexers = append(l.Indexers, struct{ Name, URL string }{ix.Name, ix.Url})
	}
	cls, err := q.ListDownloadClients(ctx)
	if err != nil {
		return l, err
	}
	for _, c := range cls {
		l.Clients = append(l.Clients, struct {
			Name, Kind, Host string
			Port             int
		}{c.Name, c.Kind, c.Host, int(c.Port)})
	}
	maps, err := q.ListRemotePathMappings(ctx)
	if err != nil {
		return l, err
	}
	for _, m := range maps {
		l.Mappings = append(l.Mappings, struct{ Host, Remote string }{m.Host, m.RemotePath})
	}
	tags, err := q.ListTags(ctx)
	if err != nil {
		return l, err
	}
	for _, t := range tags {
		l.Tags[strings.ToLower(t.Label)] = t.ID
	}
	keys, err := q.ListMigrateItemKeys(ctx)
	if err != nil {
		return l, err
	}
	for _, k := range keys {
		e := LedgerEntry{Outcome: k.Outcome}
		if k.TargetID != nil {
			e.TargetID = *k.TargetID
		}
		l.Ledger[LedgerKey{k.Source, k.Kind, k.SourceID}] = e
	}
	return l, nil
}

func (s *Service) build(ctx context.Context, snap *Snapshot, d Decisions) (*Plan, error) {
	local, err := s.LocalState(ctx)
	if err != nil {
		return nil, fmt.Errorf("read StayArrwhile's library: %w", err)
	}
	return BuildPlan(snap, local, d, s.fsys()), nil
}

func (s *Service) loadRun(ctx context.Context, id int64) (dbgen.MigrateRun, *Snapshot, Decisions, error) {
	run, err := s.DB.Q.GetMigrateRun(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return run, nil, Decisions{}, ErrNotFound
	}
	if err != nil {
		return run, nil, Decisions{}, err
	}
	var d Decisions
	_ = json.Unmarshal([]byte(run.DecisionsJson), &d)
	if len(run.Snapshot) == 0 {
		return run, nil, d, nil
	}
	snap, err := DecodeSnapshot(run.Snapshot)
	return run, snap, d, err
}

// View is a run as the API shows it.
type View struct {
	ID          int64           `json:"id"`
	Status      string          `json:"status"`
	StartedAt   int64           `json:"startedAt"`
	ScannedAt   int64           `json:"scannedAt"`
	ConfirmedAt int64           `json:"confirmedAt"`
	FinishedAt  int64           `json:"finishedAt"`
	Error       string          `json:"error,omitempty"`
	JobID       *int64          `json:"jobId,omitempty"`
	Progress    RunProgress     `json:"progress"`
	Plan        *Plan           `json:"plan,omitempty"`
	Report      json.RawMessage `json:"report,omitempty"`
}

// Get returns a run. For a dry run the plan is rebuilt against today's
// library and disk, so it is always current.
func (s *Service) Get(ctx context.Context, id int64) (View, error) {
	run, snap, d, err := s.loadRun(ctx, id)
	if err != nil {
		return View{}, err
	}
	v := View{ID: run.ID, Status: run.Status, StartedAt: run.StartedAt, ScannedAt: run.ScannedAt, ConfirmedAt: run.ConfirmedAt,
		FinishedAt: run.FinishedAt, Error: run.Error, JobID: run.JobID}
	_ = json.Unmarshal([]byte(run.ProgressJson), &v.Progress)
	if (run.Status == "queued" || run.Status == "running") && run.JobID != nil {
		// The owner cancelled the job, or it gave up: say so.
		if j, err := s.DB.Q.GetJob(ctx, *run.JobID); err == nil && (j.Status == jobs.StatusCancelled || j.Status == jobs.StatusFailed) {
			v.Status, v.Error = j.Status, j.Message
			if err := s.DB.Q.SetMigrateRunStatus(ctx, dbgen.SetMigrateRunStatusParams{Status: j.Status, Error: j.Message, FinishedAt: j.FinishedAt, ID: run.ID}); err != nil {
				s.Log.Warn("the import's state wasn't saved; it is read from its job again next time", "run", run.ID, "err", err)
			}
		}
	}
	switch {
	case run.Status == "planned" && snap != nil:
		if v.Plan, err = s.build(ctx, snap, d); err != nil {
			return v, err
		}
	case run.PlanJson != "" && run.PlanJson != "{}":
		var p Plan
		if json.Unmarshal([]byte(run.PlanJson), &p) == nil {
			v.Plan = &p
		}
	}
	if run.ReportJson != "" && run.ReportJson != "{}" {
		v.Report = json.RawMessage(run.ReportJson)
	}
	return v, nil
}

// Latest returns the newest run that isn't superseded (ErrNotFound if none).
func (s *Service) Latest(ctx context.Context) (View, error) {
	run, err := s.DB.Q.LatestMigrateRun(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return View{}, ErrNotFound
	}
	if err != nil {
		return View{}, err
	}
	return s.Get(ctx, run.ID)
}

// Decide stores the owner's decisions for a dry run and returns the plan
// they produce.
func (s *Service) Decide(ctx context.Context, id int64, d Decisions) (*Plan, error) {
	run, snap, _, err := s.loadRun(ctx, id)
	if err != nil {
		return nil, err
	}
	if run.Status != "planned" || snap == nil {
		return nil, &Problem{409, "This import can't be changed", "Decisions can only change before the import starts.", "Scan again to plan a new import."}
	}
	d = d.normalised()
	plan, err := s.build(ctx, snap, d)
	if err != nil {
		return nil, err
	}
	dj, _ := json.Marshal(d)
	pj, _ := json.Marshal(plan)
	if err := s.DB.Q.SaveMigrateDecisions(ctx, dbgen.SaveMigrateDecisionsParams{DecisionsJson: string(dj), PlanJson: string(pj), ID: id}); err != nil {
		return nil, err
	}
	return plan, nil
}

// Start confirms the dry run and queues the import.
func (s *Service) Start(ctx context.Context, id int64, d Decisions) (View, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	run, snap, _, err := s.loadRun(ctx, id)
	if err != nil {
		return View{}, err
	}
	if snap == nil || (run.Status != "planned" && run.Status != "failed" && run.Status != "cancelled") {
		return View{}, &Problem{409, "This import can't start", fmt.Sprintf("It is %s.", run.Status), "Scan again to plan a new import."}
	}
	if run.Status != "planned" {
		_ = json.Unmarshal([]byte(run.DecisionsJson), &d)
	}
	d = d.normalised()
	plan, err := s.build(ctx, snap, d)
	if err != nil {
		return View{}, err
	}
	if len(plan.Blockers) > 0 {
		b := plan.Blockers[0]
		return View{}, &Problem{422, b.Title, b.Detail, b.Fix}
	}
	// Mark the run queued before the job exists: a worker that picks the
	// job up at once must find it ready.
	dj, _ := json.Marshal(d)
	pj, _ := json.Marshal(plan)
	n, err := s.DB.Q.QueueMigrateRun(ctx, dbgen.QueueMigrateRunParams{Now: s.Clock.Now().UnixMilli(), DecisionsJson: string(dj), PlanJson: string(pj), ID: id})
	if err != nil {
		return View{}, err
	}
	if n == 0 {
		return View{}, &Problem{409, "This import can't start", "Its state changed meanwhile.", "Reload the page."}
	}
	v, _, err := s.Jobs.Enqueue(ctx, JobRun, map[string]int64{"runId": id}, jobs.EnqueueOptions{Priority: 10})
	if err != nil {
		if serr := s.DB.Q.SetMigrateRunStatus(context.WithoutCancel(ctx), dbgen.SetMigrateRunStatusParams{Status: run.Status, ID: id}); serr != nil {
			s.Log.Error("the import couldn't be queued, and its state couldn't be put back", "run", id, "err", serr)
		}
		return View{}, err
	}
	if err := s.DB.Q.SetMigrateRunJob(ctx, dbgen.SetMigrateRunJobParams{JobID: &v.ID, ID: id}); err != nil {
		return View{}, err
	}
	s.Log.Info("import confirmed", "run", id, "films", plan.Counts.Films, "decisions", len(d.Conflicts), "job", v.ID)
	s.changed(id, "queued")
	return s.Get(ctx, id)
}

func (s *Service) runJob(ctx context.Context, r *jobs.Run) error {
	var a struct {
		RunID int64 `json:"runId"`
	}
	if err := r.Args(&a); err != nil {
		return err
	}
	run, snap, d, err := s.loadRun(ctx, a.RunID)
	if err != nil || snap == nil {
		return jobs.Permanent(fmt.Errorf("import %d can't be read: %w", a.RunID, errOr(err, ErrNotFound)))
	}
	switch run.Status {
	case "queued", "running":
	default:
		return nil
	}
	if err := s.DB.Q.SetMigrateRunStatus(ctx, dbgen.SetMigrateRunStatusParams{Status: "running", ID: run.ID}); err != nil {
		return fmt.Errorf("mark the import running: %w", err)
	}
	s.changed(run.ID, "running")
	// The plan is rebuilt from the confirmed snapshot and decisions. On a
	// resume, what is already in the ledger is skipped.
	plan, err := s.build(ctx, snap, d)
	if err != nil {
		return err
	}
	runner := &Runner{DB: s.DB, Secrets: s.Secrets, Settings: s.Settings, Profiles: s.Profiles, Clock: s.Clock, Log: s.Log, ItemDelay: s.ItemDelay}
	var last time.Time
	notes, err := runner.Execute(ctx, run.ID, plan, keyRef, func(p RunProgress) {
		frac := 0.0
		if p.Total > 0 {
			frac = float64(p.Done) / float64(p.Total)
		}
		r.Progress(ctx, frac*0.99, p.Step)
		if now := time.Now(); now.Sub(last) > 250*time.Millisecond || p.Done == p.Total {
			last = now
			pj, _ := json.Marshal(p)
			_ = s.DB.Q.SaveMigrateProgress(ctx, dbgen.SaveMigrateProgressParams{ProgressJson: string(pj), ID: run.ID})
			s.changed(run.ID, "running")
		}
	})
	if err != nil {
		if ctx.Err() != nil {
			// Shutdown (the job is re-queued at start-up) or cancel; either
			// way the ledger keeps what is done and a restart resumes.
			return ctx.Err()
		}
		s.Log.Error("import step failed", "run", run.ID, "err", err)
		rep, _ := s.report(context.WithoutCancel(ctx), run.ID, "failed", plan, notes)
		if rerr := s.DB.Q.SaveMigrateReport(context.WithoutCancel(ctx), dbgen.SaveMigrateReportParams{ReportJson: string(rep), Status: "failed", Error: err.Error(), Now: s.Clock.Now().UnixMilli(), ID: run.ID}); rerr != nil {
			s.Log.Error("the failed import's report couldn't be saved", "run", run.ID, "err", rerr)
		}
		s.changed(run.ID, "failed")
		return jobs.Permanent(err)
	}
	if s.AfterRun != nil {
		notes = append(notes, s.AfterRun(ctx)...)
	}
	rep, err := s.report(ctx, run.ID, "done", plan, notes)
	if err != nil {
		return err
	}
	if err := s.DB.Q.SaveMigrateReport(ctx, dbgen.SaveMigrateReportParams{ReportJson: string(rep), Status: "done", Now: s.Clock.Now().UnixMilli(), ID: run.ID}); err != nil {
		return err
	}
	s.Log.Info("import finished", "run", run.ID)
	r.Progress(ctx, 1, "Import finished")
	s.changed(run.ID, "done")
	return nil
}

func (s *Service) changed(id int64, status string) {
	if s.Bus != nil {
		s.Bus.Publish(EventChanged, events.Admins, map[string]any{"id": id, "status": status})
	}
}

// --- report ---

// ReportItem is one ledger row in the report.
type ReportItem struct {
	App      string `json:"app"`
	Kind     string `json:"kind"`
	SourceID string `json:"sourceId"`
	Title    string `json:"title"`
	Outcome  string `json:"outcome"`
	TargetID *int64 `json:"targetId,omitempty"`
	Reason   string `json:"reason,omitempty"`
}

// ReportTotal counts one kind of item by outcome.
type ReportTotal struct {
	Kind     string `json:"kind"`
	Label    string `json:"label"`
	Imported int    `json:"imported"`
	Merged   int    `json:"merged"`
	Carried  int    `json:"carried"`
	Skipped  int    `json:"skipped"`
	Failed   int    `json:"failed"`
}

// Report is the downloadable record of a run.
type Report struct {
	RunID      int64         `json:"runId"`
	Status     string        `json:"status"`
	StartedAt  string        `json:"startedAt"`
	FinishedAt string        `json:"finishedAt"`
	Apps       []PlanApp     `json:"apps"`
	Decisions  Decisions     `json:"decisions"`
	Counts     Counts        `json:"plannedCounts"`
	Totals     []ReportTotal `json:"totals"`
	Safety     struct {
		RequestsToOldApps   int64 `json:"requestsToOldApps"`
		WritesToOldApps     int64 `json:"writesToOldApps"`
		FilesMovedOrRenamed int   `json:"filesMovedOrRenamed"`
		FilesDeleted        int   `json:"filesDeleted"`
	} `json:"safety"`
	Notes []string     `json:"notes"`
	Items []ReportItem `json:"items"`
}

var kindLabels = map[string]string{
	"film": "Films", "series": "Series", "artist": "Artists", "profile": "Quality profiles", "custom_format": "Custom formats",
	"indexer": "Indexers", "download_client": "Download clients", "user": "Users", "request": "Requests",
	"subtitle_profile": "Subtitle profiles", "metadata_profile": "Metadata profiles", "music_profile": "Music quality profiles",
	"indexer_proxy": "Indexer proxies", "delay_profile": "Delay profiles", "quality_definitions": "Quality sizes",
	"naming": "Naming", "subtitle_assignments": "Subtitle assignments", "seerr_settings": "Seerr settings",
}

func (s *Service) report(ctx context.Context, id int64, status string, plan *Plan, notes []string) ([]byte, error) {
	run, err := s.DB.Q.GetMigrateRun(ctx, id)
	if err != nil {
		return nil, err
	}
	rows, err := s.DB.Q.ListMigrateItemsForRun(ctx, id)
	if err != nil {
		return nil, err
	}
	rep := Report{RunID: id, Status: status, Apps: plan.Apps, Decisions: plan.Decisions, Counts: plan.Counts, Notes: append(plan.Notes, notes...)}
	rep.StartedAt = time.UnixMilli(run.StartedAt).UTC().Format(time.RFC3339)
	rep.FinishedAt = s.Clock.Now().UTC().Format(time.RFC3339)
	var src scanSource
	_ = json.Unmarshal([]byte(run.SourceJson), &src)
	rep.Safety.RequestsToOldApps, rep.Safety.WritesToOldApps = src.Gets, src.Refused
	totals := map[string]*ReportTotal{}
	for _, r := range rows {
		rep.Items = append(rep.Items, ReportItem{App: r.App, Kind: r.Kind, SourceID: r.SourceID, Title: r.Title, Outcome: r.Outcome, TargetID: r.TargetID, Reason: r.Reason})
		t, ok := totals[r.Kind]
		if !ok {
			label := kindLabels[r.Kind]
			if label == "" {
				label = strings.ReplaceAll(r.Kind, "_", " ")
			}
			t = &ReportTotal{Kind: r.Kind, Label: label}
			totals[r.Kind] = t
		}
		switch r.Outcome {
		case OutcomeImported:
			t.Imported++
		case OutcomeMerged:
			t.Merged++
		case OutcomeCarried:
			t.Carried++
		case OutcomeSkipped:
			t.Skipped++
		case OutcomeFailed:
			t.Failed++
		}
	}
	order := []string{"film", "series", "artist", "profile", "custom_format", "indexer", "download_client", "subtitle_profile", "user", "request"}
	rank := func(k string) int {
		for i, o := range order {
			if o == k {
				return i
			}
		}
		return len(order)
	}
	for _, t := range totals {
		rep.Totals = append(rep.Totals, *t)
	}
	sort.SliceStable(rep.Totals, func(i, j int) bool {
		if rank(rep.Totals[i].Kind) != rank(rep.Totals[j].Kind) {
			return rank(rep.Totals[i].Kind) < rank(rep.Totals[j].Kind)
		}
		return rep.Totals[i].Kind < rep.Totals[j].Kind
	})
	if rep.Items == nil {
		rep.Items = []ReportItem{}
	}
	if rep.Notes == nil {
		rep.Notes = []string{}
	}
	return json.MarshalIndent(rep, "", "  ")
}

// ReportJSON returns the stored report, or a fresh one for an unfinished run.
func (s *Service) ReportJSON(ctx context.Context, id int64) ([]byte, error) {
	run, snap, d, err := s.loadRun(ctx, id)
	if err != nil {
		return nil, err
	}
	if run.ReportJson != "" && run.ReportJson != "{}" {
		return []byte(run.ReportJson), nil
	}
	if snap == nil {
		return nil, &Problem{404, "No report yet", "This scan didn't finish, so there is nothing to report.", "Scan again."}
	}
	plan, err := s.build(ctx, snap, d)
	if err != nil {
		return nil, err
	}
	return s.report(ctx, id, run.Status, plan, nil)
}

func errOr(err, def error) error {
	if err != nil {
		return err
	}
	return def
}
