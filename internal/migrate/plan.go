package migrate

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"net/url"
	"path"
	"sort"
	"strconv"
	"strings"

	"github.com/stayarrwhile/stayarrwhile/internal/decision"
	"github.com/stayarrwhile/stayarrwhile/internal/naming"
	"github.com/stayarrwhile/stayarrwhile/internal/pathmatch"
	"github.com/stayarrwhile/stayarrwhile/internal/quality"
)

// Decisions are the owner's answers on the import review screen.
type Decisions struct {
	// Conflicts maps a conflict ID to the chosen option. A conflict missing
	// here uses its suggested option.
	Conflicts map[string]string `json:"conflicts"`
	// Roots maps an old app's root folder to the folder StayArrwhile sees.
	// Missing means "the same path".
	Roots map[string]string `json:"roots"`
}

// Clean drops entries that aren't conflict or root answers.
func (d Decisions) normalised() Decisions {
	out := Decisions{Conflicts: map[string]string{}, Roots: map[string]string{}}
	for k, v := range d.Conflicts {
		if strings.TrimSpace(v) != "" {
			out.Conflicts[k] = v
		}
	}
	for k, v := range d.Roots {
		k, v = cleanPath(k), cleanPath(v)
		if k != "" && v != "" && k != v {
			out.Roots[k] = v
		}
	}
	return out
}

// LedgerKey identifies one item in migrate_items.
type LedgerKey struct{ Source, Kind, SourceID string }

// LedgerEntry is what an earlier run did with an item.
type LedgerEntry struct {
	Outcome  string
	TargetID int64
}

// LocalProfile is a StayArrwhile quality profile.
type LocalProfile struct {
	ID   int64
	Name string
	Used int64 // films, series, artists, open requests and people holding it
}

// LocalRoot is a StayArrwhile root folder.
type LocalRoot struct {
	ID   int64
	Path string
	Kind string
}

// Local is the StayArrwhile side a plan is built against.
type Local struct {
	Profiles  []LocalProfile
	Formats   map[string]int64 // lower-case name → id
	Roots     []LocalRoot
	FilmTMDB  map[int64]int64 // tmdb id → film id
	FilmPaths map[string]int64
	Indexers  []struct{ Name, URL string }
	Clients   []struct {
		Name, Kind, Host string
		Port             int
	}
	Mappings []struct{ Host, Remote string }
	Tags     map[string]int64 // lower-case label → id
	Ledger   map[LedgerKey]LedgerEntry
	Owner    string
	// HostPaths translate an old app's paths (//nas/share/Media/Movies,
	// P:MediaMovies) to the folders StayArrwhile sees (/media/Movies).
	HostPaths []pathmatch.Alias
}

// FS is the read-only file system view the plan checks files with.
type FS interface {
	Stat(name string) (fs.FileInfo, error)
}

// Conflict is a question for the owner, with a suggested answer.
type Conflict struct {
	ID        string   `json:"id"`
	Source    string   `json:"source"`
	Title     string   `json:"title"`
	Body      string   `json:"body"`
	Options   []Option `json:"options"`
	Suggested string   `json:"suggested"`
	Chosen    string   `json:"chosen"`
	Decided   bool     `json:"decided"`
}

// Option is one answer to a conflict and what it would do.
type Option struct {
	Value  string `json:"value"`
	Label  string `json:"label"`
	Result string `json:"result"`
}

// PlanApp is one discovered app.
type PlanApp struct {
	Kind    Kind   `json:"kind"`
	Name    string `json:"name"`
	URL     string `json:"url"`
	Version string `json:"version"`
	Flavour string `json:"flavour,omitempty"`
	Status  string `json:"status"`
	Problem string `json:"problem,omitempty"`
	Warning string `json:"warning,omitempty"`
	Big     string `json:"big"`
	Holds   string `json:"holds"`
	Becomes string `json:"becomes"`
}

// Readout is one "What comes over" tile.
type Readout struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	Value int    `json:"value"`
	From  string `json:"from"`
}

// ProfileRow is one row of the profile mapping table.
type ProfileRow struct {
	App       string `json:"app"`
	Kind      string `json:"kind"`
	Source    string `json:"source"`
	Becomes   string `json:"becomes"`
	Used      string `json:"used"`
	Status    string `json:"status"`
	Tone      string `json:"tone"`
	Highlight bool   `json:"highlight"`
}

// RootRow is one row of the root folder table.
type RootRow struct {
	App       string `json:"app"`
	Kind      string `json:"kind"`
	Source    string `json:"source"`
	Local     string `json:"local"`
	Holds     string `json:"holds"`
	Status    string `json:"status"`
	Label     string `json:"label"`
	Tone      string `json:"tone"`
	Problem   string `json:"problem,omitempty"`
	Blocking  bool   `json:"blocking"`
	Reachable bool   `json:"reachable"`
}

// ProviderRow is an indexer, download client, path mapping or proxy.
type ProviderRow struct {
	App    string `json:"app"`
	Kind   string `json:"kind"`
	Name   string `json:"name"`
	Detail string `json:"detail"`
	Label  string `json:"label"`
	Tone   string `json:"tone"`
}

// SummaryRow is one line of the dry-run summary.
type SummaryRow struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	Value string `json:"value"`
	Note  string `json:"note"`
	Tone  string `json:"tone"`
	// Phase is set when the data is carried until a later phase builds it.
	Phase int `json:"phase,omitempty"`
}

// Blocker stops the import from starting.
type Blocker struct {
	Title  string `json:"title"`
	Detail string `json:"detail"`
	Fix    string `json:"fix"`
}

// Counts are the plan's numbers (tests compare them with D2Import).
type Counts struct {
	Films              int `json:"films"`
	FilmsOnDisk        int `json:"filmsOnDisk"`
	FilmsMissing       int `json:"filmsMissing"`
	FilmsUnverified    int `json:"filmsUnverified"`
	FilmsWanted        int `json:"filmsWanted"`
	FilmsSkipped       int `json:"filmsSkipped"`
	FilmsAlready       int `json:"filmsAlready"`
	FilmsFound         int `json:"filmsFound"`
	Series             int `json:"series"`
	EpisodeFiles       int `json:"episodeFiles"`
	EpisodeFilesFound  int `json:"episodeFilesFound"`
	Artists            int `json:"artists"`
	TrackFiles         int `json:"trackFiles"`
	Indexers           int `json:"indexers"`
	IndexersViaProwl   int `json:"indexersViaProwlarr"`
	IndexersDisabled   int `json:"indexersDisabled"`
	CustomFormats      int `json:"customFormats"`
	QualityProfilesIn  int `json:"qualityProfilesFound"`
	QualityProfilesOut int `json:"qualityProfiles"`
	DownloadClients    int `json:"downloadClients"`
	PathMappings       int `json:"pathMappings"`
	SubtitleProfiles   int `json:"subtitleProfiles"`
	Users              int `json:"users"`
	Requests           int `json:"requests"`
	Tags               int `json:"tags"`
	Conflicts          int `json:"conflicts"`
	Decided            int `json:"decided"`
}

// Plan is the dry run: what would come over, the questions, and the work.
type Plan struct {
	ScannedAt int64         `json:"scannedAt"`
	Host      string        `json:"host"`
	Apps      []PlanApp     `json:"apps"`
	Readout   []Readout     `json:"readout"`
	Conflicts []Conflict    `json:"conflicts"`
	Profiles  []ProfileRow  `json:"profiles"`
	ProfMeta  string        `json:"profileMeta"`
	Roots     []RootRow     `json:"roots"`
	Providers []ProviderRow `json:"providers"`
	Summary   []SummaryRow  `json:"summary"`
	Blockers  []Blocker     `json:"blockers"`
	Notes     []string      `json:"notes"`
	Counts    Counts        `json:"counts"`
	Decisions Decisions     `json:"decisions"`

	actions Actions
}

// Actions returns the work the run will do.
func (p *Plan) Actions() *Actions { return &p.actions }

// Tones (mapped to tokens by the UI).
const (
	toneOK    = "ok"
	toneWarn  = "warn"
	toneBrass = "brass"
	toneTeal  = "teal"
	toneMuted = "muted"
	toneErr   = "err"
)

// builder holds state while a plan is built.
type builder struct {
	snap  *Snapshot
	local Local
	dec   Decisions
	fsys  FS
	plan  *Plan

	tagLabel map[string]map[int]string // source → old tag id → label
	roots    []*rootMap                // longest source path first
	profiles map[string]map[int]string // source → old profile id → target name
	used     map[string]map[int]int    // source → old profile id → items using it
}

type rootMap struct {
	app       Kind
	source    string
	src, loc  string
	kind      string
	reachable bool
	holds     int
	problem   string
}

// BuildPlan turns a snapshot into a plan. It reads the file system (Stat
// only) to find films whose files are gone; it writes nothing.
func BuildPlan(snap *Snapshot, local Local, dec Decisions, fsys FS) *Plan {
	if local.Ledger == nil {
		local.Ledger = map[LedgerKey]LedgerEntry{}
	}
	b := &builder{
		snap: snap, local: local, dec: dec.normalised(), fsys: fsys, plan: &Plan{ScannedAt: snap.TakenAt},
		tagLabel: map[string]map[int]string{}, profiles: map[string]map[int]string{}, used: map[string]map[int]int{},
	}
	b.plan.Decisions = b.dec
	b.tags()
	b.rootFolders()
	b.formats()
	b.qualityProfiles()
	b.definitionsAndDelays()
	b.namingAction()
	b.indexers()
	b.clients()
	b.films()
	b.series()
	b.music()
	b.subtitles()
	b.seerr()
	b.finishRoots()
	b.orderConflicts()
	b.appsAndReadout()
	b.summary()
	p := b.plan
	// Lists are [] rather than null in JSON.
	if p.Readout == nil {
		p.Readout = []Readout{}
	}
	if p.Conflicts == nil {
		p.Conflicts = []Conflict{}
	}
	if p.Profiles == nil {
		p.Profiles = []ProfileRow{}
	}
	if p.Roots == nil {
		p.Roots = []RootRow{}
	}
	if p.Providers == nil {
		p.Providers = []ProviderRow{}
	}
	if p.Summary == nil {
		p.Summary = []SummaryRow{}
	}
	if p.Blockers == nil {
		p.Blockers = []Blocker{}
	}
	if p.Notes == nil {
		p.Notes = []string{}
	}
	return p
}

// conflict registers a question and returns the chosen value.
func (b *builder) conflict(c Conflict) string {
	c.Suggested = c.Options[0].Value
	c.Chosen = c.Suggested
	if v, ok := b.dec.Conflicts[c.ID]; ok {
		for _, o := range c.Options {
			if o.Value == v {
				c.Chosen, c.Decided = v, true
			}
		}
	}
	b.plan.Conflicts = append(b.plan.Conflicts, c)
	b.plan.Counts.Conflicts++
	if c.Decided {
		b.plan.Counts.Decided++
	}
	return c.Chosen
}

// orderConflicts puts questions in page order: profiles, music, films,
// subtitles.
func (b *builder) orderConflicts() {
	rank := func(id string) int {
		for i, p := range []string{"profile:", "metadata:", "missing-files", "subtitles:"} {
			if strings.HasPrefix(id, p) {
				return i
			}
		}
		return 9
	}
	sort.SliceStable(b.plan.Conflicts, func(i, j int) bool { return rank(b.plan.Conflicts[i].ID) < rank(b.plan.Conflicts[j].ID) })
}

// done reports what an earlier run did with an item.
func (b *builder) done(source, kind string, id any) (LedgerEntry, bool) {
	e, ok := b.local.Ledger[LedgerKey{source, kind, fmt.Sprint(id)}]
	return e, ok
}

func cleanPath(p string) string {
	p = strings.TrimSpace(strings.ReplaceAll(p, `\`, "/"))
	if len(p) > 1 {
		p = strings.TrimRight(p, "/")
	}
	return p
}

// --- tags ---

func (b *builder) tags() {
	seen := map[string]bool{}
	for _, a := range b.snap.Apps {
		if !a.Has() || a.Kind == Prowlarr {
			continue
		}
		var tags []arrTag
		a.Decode("tag", &tags)
		b.tagLabel[a.Source] = map[int]string{}
		for _, t := range tags {
			label := strings.TrimSpace(t.Label)
			if label == "" {
				continue
			}
			b.tagLabel[a.Source][t.ID] = label
			if !seen[strings.ToLower(label)] {
				seen[strings.ToLower(label)] = true
				b.plan.actions.Tags = append(b.plan.actions.Tags, label)
			}
		}
	}
	b.plan.Counts.Tags = len(b.plan.actions.Tags)
}

func (b *builder) labels(source string, ids []int) []string {
	var out []string
	for _, id := range ids {
		if l, ok := b.tagLabel[source][id]; ok {
			out = append(out, l)
		}
	}
	return out
}

// --- root folders ---

func (b *builder) rootFolders() {
	add := func(a *AppSnapshot, p, kind string) {
		p = cleanPath(p)
		if p == "" {
			return
		}
		for _, r := range b.roots {
			if r.source == a.Source && r.src == p {
				return
			}
		}
		loc := p
		if m, ok := b.dec.Roots[p]; ok {
			loc = m
		} else if t, ok := pathmatch.Translate(b.local.HostPaths, p); ok {
			loc = t // the share under its network or drive-letter name
		}
		r := &rootMap{app: a.Kind, source: a.Source, src: p, loc: loc, kind: kind}
		st, err := b.fsys.Stat(loc)
		switch {
		case err != nil:
			r.problem = fmt.Sprintf("StayArrwhile can't see %s.", loc)
		case !st.IsDir():
			r.problem = fmt.Sprintf("%s isn't a folder.", loc)
		default:
			r.reachable = true
		}
		b.roots = append(b.roots, r)
	}
	kinds := map[Kind]string{Radarr: "film", Sonarr: "tv", Lidarr: "music"}
	items := map[Kind]string{Radarr: "movie", Sonarr: "series", Lidarr: "artist"}
	for _, a := range b.snap.Apps {
		kind, ok := kinds[a.Kind]
		if !ok || !a.Has() {
			continue
		}
		var roots []arrRoot
		a.Decode("rootfolder", &roots)
		for _, r := range roots {
			add(a, r.Path, kind)
		}
		// Items can sit in a root folder the app no longer lists.
		var list []struct {
			RootFolderPath string `json:"rootFolderPath"`
			Path           string `json:"path"`
		}
		a.Decode(items[a.Kind], &list)
		for _, it := range list {
			if b.rootFor(a.Source, it.Path) == nil {
				rp := it.RootFolderPath
				if rp == "" {
					rp = path.Dir(cleanPath(it.Path))
				}
				add(a, rp, kind)
			}
		}
	}
	sort.SliceStable(b.roots, func(i, j int) bool { return len(b.roots[i].src) > len(b.roots[j].src) })
}

// rootFor finds the root folder a path sits in.
func (b *builder) rootFor(source, p string) *rootMap {
	p = cleanPath(p)
	for _, r := range b.roots {
		if r.source == source && (p == r.src || strings.HasPrefix(p, strings.TrimRight(r.src, "/")+"/")) {
			return r
		}
	}
	return nil
}

// mapPath rewrites an old app's path to the folder StayArrwhile sees.
func (b *builder) mapPath(source, p string) (string, *rootMap) {
	p = cleanPath(p)
	r := b.rootFor(source, p)
	if r == nil {
		return p, nil
	}
	return r.loc + strings.TrimPrefix(p, r.src), r
}

// exists checks a file read-only (Stat).
func (b *builder) exists(p string) bool {
	st, err := b.fsys.Stat(p)
	return err == nil && !st.IsDir()
}

func (b *builder) finishRoots() {
	appName := map[string]string{"film": "Radarr", "tv": "Sonarr", "music": "Lidarr"}
	unit := map[string]string{"film": "films", "tv": "series", "music": "artists"}
	rows := make([]*rootMap, len(b.roots))
	copy(rows, b.roots)
	order := map[string]int{"film": 0, "tv": 1, "music": 2}
	sort.SliceStable(rows, func(i, j int) bool {
		if order[rows[i].kind] != order[rows[j].kind] {
			return order[rows[i].kind] < order[rows[j].kind]
		}
		return rows[i].src < rows[j].src
	})
	for _, r := range rows {
		row := RootRow{App: appName[r.kind], Kind: r.kind, Source: r.src, Local: r.loc,
			Holds: fmt.Sprintf("%d %s", r.holds, unit[r.kind]), Reachable: r.reachable}
		if r.holds == 1 {
			row.Holds = fmt.Sprintf("1 %s", strings.TrimSuffix(unit[r.kind], "s"))
			if r.kind == "tv" {
				row.Holds = "1 series"
			}
		}
		switch {
		case r.reachable && r.loc == r.src:
			row.Status, row.Label, row.Tone = "same-path", "● SAME PATH", toneOK
		case r.reachable:
			row.Status, row.Label, row.Tone = "mapped", "● MAPPED", toneOK
		default:
			row.Status, row.Label, row.Tone, row.Problem = "not-found", "▲ NOT FOUND HERE", toneWarn, r.problem
			// A root holding films, series or music must be visible: their
			// files are linked where they are, and one that can't be seen
			// makes every file "missing", so the whole library would be
			// wanted and downloaded again (field notes item 133, R9-2).
			if r.holds > 0 {
				row.Blocking = true
				row.Tone = toneErr
				b.plan.Blockers = append(b.plan.Blockers, Blocker{
					Title:  fmt.Sprintf("%s isn't visible to StayArrwhile", r.src),
					Detail: fmt.Sprintf("%s keeps %s there, but %s", appName[r.kind], row.Holds, r.problem),
					Fix:    fmt.Sprintf("Mount the same folder into StayArrwhile (for Docker: -v %s:%s), or type where StayArrwhile sees it.", r.src, r.src),
				})
			}
		}
		b.plan.Roots = append(b.plan.Roots, row)
	}
}

// --- custom formats ---

func (b *builder) formats() {
	radarr, sonarr := b.snap.App(Radarr), b.snap.App(Sonarr)
	names := map[string]bool{}
	if radarr.Has() {
		var raws []json.RawMessage
		radarr.Decode("customformat", &raws)
		for _, raw := range raws {
			var f arrFormat
			_ = json.Unmarshal(raw, &f)
			key := strings.ToLower(strings.TrimSpace(f.Name))
			if key == "" || names[key] {
				continue
			}
			names[key] = true
			act := FormatAction{Source: radarr.Source, App: Radarr, SourceID: f.ID, Name: strings.TrimSpace(f.Name), Raw: raw}
			if id, ok := b.local.Formats[key]; ok {
				act.ExistingID = id
			}
			b.plan.actions.Formats = append(b.plan.actions.Formats, act)
		}
	}
	if sonarr.Has() {
		var raws []json.RawMessage
		sonarr.Decode("customformat", &raws)
		for _, raw := range raws {
			var f arrFormat
			_ = json.Unmarshal(raw, &f)
			key := strings.ToLower(strings.TrimSpace(f.Name))
			if key == "" {
				continue
			}
			if names[key] {
				// Same TRaSH format: the series side uses the film one.
				b.plan.actions.Formats = append(b.plan.actions.Formats, FormatAction{Source: sonarr.Source, App: Sonarr, SourceID: f.ID, Name: strings.TrimSpace(f.Name), SameAs: key})
				continue
			}
			names[key] = true
			// Sonarr's conditions use Sonarr's source values; they arrive
			// with series in phase 4.
			b.carry(sonarr, "custom_format", f.ID, f.Name, 4, raw)
		}
	}
	b.plan.Counts.CustomFormats = len(names)
}

// --- quality profiles ---

// toProfile converts an *arr profile. byName maps qualities by name (Sonarr
// numbers them differently from Radarr and StayArrwhile).
func toProfile(p arrProfile, byName bool) (decision.Profile, []string) {
	var dropped []string
	mapQ := func(id int, name string) (int, bool) {
		if !byName {
			if q, ok := quality.ByID(id); ok && (name == "" || strings.EqualFold(q.Name, name)) {
				return q.ID, true
			}
		}
		if q, ok := quality.ByName(name); ok {
			return q.ID, true
		}
		dropped = append(dropped, name)
		return 0, false
	}
	out := decision.Profile{
		Name: strings.TrimSpace(p.Name), UpgradeAllowed: p.UpgradeAllowed, MinFormatScore: p.MinFormatScore,
		CutoffFormatScore: p.CutoffFormatScore, MinUpgradeFormatScore: max(p.MinUpgradeFormatScore, 1),
		FormatScores: map[int]int{}, Language: "any",
	}
	if !byName {
		out.Language = profileLanguage(p.Language)
	}
	oldToNew := map[int]int{}
	seen := map[int]bool{}
	for _, it := range p.Items {
		if it.Quality != nil {
			if id, ok := mapQ(it.Quality.ID, it.Quality.Name); ok && !seen[id] {
				seen[id] = true
				oldToNew[it.Quality.ID] = id
				out.Items = append(out.Items, decision.ProfileItem{QualityID: id, Allowed: it.Allowed})
			}
			continue
		}
		g := decision.ProfileItem{ID: it.ID, Name: it.Name, Allowed: it.Allowed}
		for _, sub := range it.Items {
			if sub.Quality == nil {
				continue
			}
			if id, ok := mapQ(sub.Quality.ID, sub.Quality.Name); ok && !seen[id] {
				seen[id] = true
				oldToNew[sub.Quality.ID] = id
				g.Qualities = append(g.Qualities, id)
			}
		}
		if len(g.Qualities) == 0 {
			continue
		}
		if g.ID < 1000 {
			g.ID = 1000 + len(out.Items)
		}
		oldToNew[it.ID] = g.ID
		out.Items = append(out.Items, g)
	}
	if c, ok := oldToNew[p.Cutoff]; ok {
		out.Cutoff = c
	} else {
		// Unknown cutoff: use the best allowed rung.
		for _, it := range out.Items {
			if it.Allowed {
				if it.ID != 0 {
					out.Cutoff = it.ID
				} else {
					out.Cutoff = it.QualityID
				}
			}
		}
	}
	return out, dropped
}

func profileLanguage(raw json.RawMessage) string {
	var l struct {
		ID   *int   `json:"id"`
		Name string `json:"name"`
	}
	if json.Unmarshal(raw, &l) != nil || l.ID == nil {
		return "original"
	}
	switch *l.ID {
	case -1:
		return "any"
	case -2:
		return "original"
	}
	if n := decision.LanguageName(*l.ID); n != "" {
		return n
	}
	return strings.ToLower(l.Name)
}

// signature is what makes two profiles behave the same: allowed qualities,
// cutoff and whether upgrades happen.
func signature(p decision.Profile) string {
	allowed, cut := allowedShared(p), cutoffMembers(p)
	return fmt.Sprint(allowed, cut, p.UpgradeAllowed)
}

// filmOnly are qualities only Radarr has (Sonarr can't express them), so
// they don't make a film and a series profile different.
var filmOnly = map[int]bool{
	quality.Workprint.ID: true, quality.Cam.ID: true, quality.Telesync.ID: true, quality.Telecine.ID: true,
	quality.Regional.ID: true, quality.DVDSCR.ID: true, quality.DVDR.ID: true, quality.BRDisk.ID: true,
}

// allowedShared lists allowed qualities both apps can have, sorted.
func allowedShared(p decision.Profile) []int {
	var out []int
	for _, it := range p.Items {
		if !it.Allowed {
			continue
		}
		for _, q := range it.Members() {
			if !filmOnly[q] {
				out = append(out, q)
			}
		}
	}
	sort.Ints(out)
	return out
}

func cutoffMembers(p decision.Profile) []int {
	cut := []int{p.Cutoff}
	for _, it := range p.Items {
		if it.ID != 0 && it.ID == p.Cutoff {
			cut = append([]int(nil), it.Qualities...)
		}
	}
	sort.Ints(cut)
	return cut
}

func cutoffName(p decision.Profile) string {
	for _, it := range p.Items {
		if it.ID != 0 && it.ID == p.Cutoff {
			return it.Name
		}
	}
	return qualityName(p.Cutoff)
}

func qualityName(id int) string {
	if q, ok := quality.ByID(id); ok {
		return q.Name
	}
	return strconv.Itoa(id)
}

// profileDiff says in plain words how a Radarr and a Sonarr profile differ.
func profileDiff(r, s decision.Profile) string {
	var parts []string
	if fmt.Sprint(cutoffMembers(r)) != fmt.Sprint(cutoffMembers(s)) {
		parts = append(parts, fmt.Sprintf("the cutoff is %s in Radarr and %s in Sonarr", cutoffName(r), cutoffName(s)))
	}
	if r.UpgradeAllowed != s.UpgradeAllowed {
		on := "Radarr"
		if s.UpgradeAllowed {
			on = "Sonarr"
		}
		parts = append(parts, "upgrades are on in "+on+" only")
	}
	ra, sa := allowedShared(r), allowedShared(s)
	in := func(list []int, q int) bool {
		for _, x := range list {
			if x == q {
				return true
			}
		}
		return false
	}
	names := func(a, b []int) []string {
		var out []string
		for _, q := range a {
			if !in(b, q) {
				out = append(out, qualityName(q))
			}
		}
		return out
	}
	if only := names(ra, sa); len(only) > 0 {
		parts = append(parts, "Radarr also allows "+joinAnd(only))
	}
	if only := names(sa, ra); len(only) > 0 {
		parts = append(parts, "Sonarr also allows "+joinAnd(only))
	}
	if len(parts) == 0 {
		return ""
	}
	d := strings.Join(parts, "; ")
	return strings.ToUpper(d[:1]) + d[1:] + "."
}

type srcProfile struct {
	app     *AppSnapshot
	raw     arrProfile
	profile decision.Profile
	sig     string
	scores  map[string]int // custom format name → score
	used    int
}

func (b *builder) qualityProfiles() {
	radarr, sonarr := b.snap.App(Radarr), b.snap.App(Sonarr)
	load := func(a *AppSnapshot, byName bool, items string) []*srcProfile {
		if !a.Has() {
			return nil
		}
		var raws []arrProfile
		a.Decode("qualityprofile", &raws)
		var list []struct {
			QualityProfileID int `json:"qualityProfileId"`
		}
		a.Decode(items, &list)
		b.used[a.Source] = map[int]int{}
		for _, it := range list {
			b.used[a.Source][it.QualityProfileID]++
		}
		var out []*srcProfile
		for _, r := range raws {
			p, dropped := toProfile(r, byName)
			sp := &srcProfile{app: a, raw: r, profile: p, sig: signature(p), scores: map[string]int{}, used: b.used[a.Source][r.ID]}
			for _, f := range r.FormatItems {
				if f.Score != 0 {
					sp.scores[strings.ToLower(f.Name)] = f.Score
				}
			}
			if len(dropped) > 0 {
				b.plan.Notes = append(b.plan.Notes, fmt.Sprintf("%s profile %q lists qualities StayArrwhile doesn't know (%s); they are left out.", a.Kind.Name(), r.Name, strings.Join(dropped, ", ")))
			}
			out = append(out, sp)
		}
		return out
	}
	rs := load(radarr, false, "movie")
	ss := load(sonarr, true, "series")
	b.plan.Counts.QualityProfilesIn = len(rs) + len(ss)

	type target struct {
		name    string
		kind    string
		primary *srcProfile
		members []*srcProfile
	}
	var targets []*target
	byName := map[string]*target{}
	newTarget := func(name, kind string, p *srcProfile) {
		t := &target{name: name, kind: kind, primary: p, members: []*srcProfile{p}}
		targets = append(targets, t)
		byName[strings.ToLower(name)] = t
	}
	rowFor := map[*srcProfile]*ProfileRow{}
	partner := map[*srcProfile]*srcProfile{} // Sonarr profile → the Radarr one it clashes or twins with
	row := func(p *srcProfile, used string) *ProfileRow {
		r := &ProfileRow{App: p.app.Kind.Name(), Kind: "quality", Source: p.raw.Name, Used: used, Status: "● DIRECT", Tone: toneOK}
		rowFor[p] = r
		return r
	}
	films := func(n int) string { return plural(n, "film", "films") }
	series := func(n int) string { return plural(n, "series", "series") }

	// Name clashes between Sonarr and Radarr are questions.
	clash := map[*srcProfile]string{} // sonarr profile → decision
	for _, s := range ss {
		for _, r := range rs {
			if !strings.EqualFold(strings.TrimSpace(s.raw.Name), strings.TrimSpace(r.raw.Name)) {
				continue
			}
			same := s.sig == r.sig
			body := "The two profiles allow the same qualities with the same cutoff. Only the names clash."
			opts := []Option{
				{"merge", "Merge into one", fmt.Sprintf("One “%s” profile for %s and %s.", r.profile.Name, films(r.used), series(s.used))},
				{"separate", "Keep separate", fmt.Sprintf("Two profiles: “%s (Films)” and “%s (Series)”.", r.profile.Name, r.profile.Name)},
			}
			if !same {
				body = "The two profiles share a name but behave differently. " + profileDiff(r.profile, s.profile) + " Keeping them separate keeps both behaviours."
				opts[0], opts[1] = opts[1], opts[0]
			}
			partner[s] = r
			clash[s] = b.conflict(Conflict{
				ID: "profile:" + strings.ToLower(strings.TrimSpace(r.raw.Name)), Source: "Sonarr + Radarr · quality profile",
				Title: fmt.Sprintf("Both apps have a profile called “%s”", r.profile.Name),
				Body:  body, Options: opts,
			})
			clash[r] = clash[s]
		}
	}
	for _, r := range rs {
		name := r.profile.Name
		if clash[r] == "separate" {
			name += " (Films)"
		}
		newTarget(name, "film", r)
		pr := row(r, films(r.used))
		pr.Becomes = name
		if v, ok := clash[r]; ok {
			pr.Highlight = true
			if v == "merge" {
				pr.Status, pr.Tone = "◐ MERGED", toneBrass
			} else {
				pr.Status, pr.Tone = "● KEPT SEPARATE", toneTeal
			}
		}
	}
	for _, s := range ss {
		pr := row(s, series(s.used))
		if v, ok := clash[s]; ok {
			pr.Highlight = true
			if v == "merge" {
				t := byName[strings.ToLower(s.profile.Name)]
				t.members = append(t.members, s)
				pr.Becomes = t.name
				pr.Status, pr.Tone = "◐ MERGED", toneBrass
				continue
			}
			name := s.profile.Name + " (Series)"
			newTarget(name, "tv", s)
			pr.Becomes, pr.Status, pr.Tone = name, "● KEPT SEPARATE", toneTeal
			continue
		}
		// Identical qualities under another name: one profile serves both.
		var twin *target
		for _, t := range targets {
			if t.kind == "film" && t.primary.sig == s.sig && clash[t.primary] == "" {
				twin = t
				break
			}
		}
		if twin != nil {
			partner[s] = twin.primary
			twin.members = append(twin.members, s)
			pr.Becomes, pr.Status, pr.Tone = twin.name, "● SAME QUALITIES", toneOK
			if r := rowFor[twin.primary]; r != nil {
				r.Status, r.Tone = "● SAME QUALITIES", toneOK
			}
			continue
		}
		name := s.profile.Name
		if _, taken := byName[strings.ToLower(name)]; taken {
			name += " (Series)"
		}
		newTarget(name, "tv", s)
		pr.Becomes = name
	}
	// Against StayArrwhile's own profiles.
	localByName := map[string]LocalProfile{}
	for _, lp := range b.local.Profiles {
		localByName[strings.ToLower(lp.Name)] = lp
	}
	for _, t := range targets {
		act := ProfileAction{Target: t.name, Kind: t.kind, Profile: t.primary.profile, Scores: t.primary.scores}
		act.Profile.Name = t.name
		for _, m := range t.members {
			act.Sources = append(act.Sources, ProfileSource{Source: m.app.Source, App: m.app.Kind, SourceID: m.raw.ID, Name: m.raw.Name})
			if b.profiles[m.app.Source] == nil {
				b.profiles[m.app.Source] = map[int]string{}
			}
			b.profiles[m.app.Source][m.raw.ID] = t.name
		}
		if lp, ok := localByName[strings.ToLower(t.name)]; ok {
			act.ExistingID = lp.ID
			// An unused StayArrwhile profile (such as a default) takes the
			// imported settings; one in use keeps the owner's.
			act.Replace = lp.Used == 0
			if !act.Replace {
				for _, m := range t.members {
					if r := rowFor[m]; r != nil && r.Status == "● DIRECT" {
						r.Status, r.Tone = "◐ USES YOURS", toneBrass
					}
				}
			}
		}
		b.plan.actions.Profiles = append(b.plan.actions.Profiles, act)
	}
	b.plan.Counts.QualityProfilesOut = len(targets)
	// Rows: each Radarr profile, then the Sonarr profile paired with it,
	// then Sonarr's own.
	for _, r := range rs {
		b.plan.Profiles = append(b.plan.Profiles, *rowFor[r])
		for _, s := range ss {
			if partner[s] == r {
				b.plan.Profiles = append(b.plan.Profiles, *rowFor[s])
			}
		}
	}
	for _, s := range ss {
		if partner[s] == nil {
			b.plan.Profiles = append(b.plan.Profiles, *rowFor[s])
		}
	}
}

// --- quality definitions, delay profiles, naming ---

func (b *builder) definitionsAndDelays() {
	if a := b.snap.App(Radarr); a.Has() {
		var defs []arrDefinition
		a.Decode("qualitydefinition", &defs)
		for _, d := range defs {
			q, ok := quality.ByID(d.Quality.ID)
			if !ok || !strings.EqualFold(q.Name, d.Quality.Name) {
				if q, ok = quality.ByName(d.Quality.Name); !ok {
					continue
				}
			}
			act := DefinitionAction{QualityID: q.ID, Title: d.Title}
			if d.MinSize != nil {
				act.Min = *d.MinSize
			}
			if d.MaxSize != nil {
				act.Max = *d.MaxSize
			}
			if d.PreferredSize != nil {
				act.Preferred = *d.PreferredSize
			} else {
				act.Preferred = act.Max
			}
			b.plan.actions.Definitions = append(b.plan.actions.Definitions, act)
		}
		var delays []arrDelay
		a.Decode("delayprofile", &delays)
		for _, d := range delays {
			b.plan.actions.Delays = append(b.plan.actions.Delays, DelayAction{
				Source: a.Source, SourceID: d.ID, Default: len(d.Tags) == 0, Delay: d, Tags: b.labels(a.Source, d.Tags),
			})
		}
	}
	for _, k := range []Kind{Sonarr, Lidarr} {
		a := b.snap.App(k)
		if !a.Has() {
			continue
		}
		phase := map[Kind]int{Sonarr: 4, Lidarr: 8}[k]
		if raw, ok := a.Data["qualitydefinition"]; ok {
			b.carry(a, "quality_definitions", "all", k.Name()+" quality sizes", phase, raw)
		}
		var delays []json.RawMessage
		a.Decode("delayprofile", &delays)
		for _, raw := range delays {
			var d arrDelay
			_ = json.Unmarshal(raw, &d)
			b.carry(a, "delay_profile", d.ID, fmt.Sprintf("%s delay profile %d", k.Name(), d.ID), phase, raw)
		}
	}
}

func (b *builder) namingAction() {
	if a := b.snap.App(Radarr); a.Has() {
		var n rNaming
		if a.Decode("config/naming", &n) && n.MovieFolderFormat != "" && n.StandardMovieFormat != "" {
			pattern := n.MovieFolderFormat + "/" + n.StandardMovieFormat
			act := &NamingAction{FilmPattern: pattern, RenameFilms: n.RenameMovies}
			switch v := n.ColonReplacementFormat.(type) {
			case string:
				act.Colon = v
			case float64: // older Radarr numbered them
				act.Colon = map[int]string{0: "delete", 1: "dash", 2: "spaceDash", 3: "spaceDash", 4: "spaceDash"}[int(v)]
			}
			if unknown := naming.UnknownTokens(pattern, naming.FilmTokens); len(unknown) > 0 {
				act.FilmPattern = ""
				b.plan.Notes = append(b.plan.Notes, fmt.Sprintf("Radarr's naming uses tokens StayArrwhile doesn't support yet (%s), so the film naming stays as it is. Nothing is renamed during the import either way.", strings.Join(unknown, ", ")))
			}
			b.plan.actions.Naming = act
		}
	}
	if a := b.snap.App(Sonarr); a.Has() {
		var n sNaming
		if a.Decode("config/naming", &n) && n.StandardEpisodeFormat != "" {
			if b.plan.actions.Naming == nil {
				b.plan.actions.Naming = &NamingAction{}
			}
			parts := []string{}
			for _, s := range []string{n.SeriesFolderFormat, n.SeasonFolderFormat, n.StandardEpisodeFormat} {
				if s != "" {
					parts = append(parts, s)
				}
			}
			b.plan.actions.Naming.SeriesPattern = strings.Join(parts, "/")
			b.carry(a, "naming", "series", "Sonarr naming", 4, a.Data["config/naming"])
		}
	}
}

// --- indexers, clients, mappings ---

func (b *builder) indexers() {
	prowlarr := b.snap.App(Prowlarr)
	localNames, localURLs := map[string]bool{}, map[string]bool{}
	for _, li := range b.local.Indexers {
		localNames[strings.ToLower(li.Name)] = true
		localURLs[strings.ToLower(strings.TrimRight(li.URL, "/"))] = true
	}
	seenURL := map[string]bool{}
	add := func(act IndexerAction, row ProviderRow) {
		u := strings.ToLower(strings.TrimRight(act.URL, "/")) + strings.ToLower(act.APIPath)
		if seenURL[u] {
			return
		}
		seenURL[u] = true
		if localNames[strings.ToLower(act.Name)] || localURLs[strings.ToLower(strings.TrimRight(act.URL, "/"))] {
			act.Merge = true
			row.Label, row.Tone = "● ALREADY HERE", toneOK
		}
		b.plan.actions.Indexers = append(b.plan.actions.Indexers, act)
		b.plan.Providers = append(b.plan.Providers, row)
		b.plan.Counts.Indexers++
		if act.Via == "prowlarr" {
			b.plan.Counts.IndexersViaProwl++
		}
		if !act.Enabled {
			b.plan.Counts.IndexersDisabled++
		}
	}
	var prowlHost string
	if prowlarr.Has() {
		prowlHost = hostKey(prowlarr.URL)
		var list []arrProvider
		prowlarr.Decode("indexer", &list)
		var proxies []arrProvider
		prowlarr.Decode("indexerproxy", &proxies)
		proxyTags := map[int]string{}
		for _, p := range proxies {
			for _, t := range p.Tags {
				proxyTags[t] = p.Name
			}
		}
		for _, ix := range list {
			act := IndexerAction{Source: prowlarr.Source, App: Prowlarr, SourceID: ix.ID, Name: strings.TrimSpace(ix.Name),
				Enabled: enabled(ix.Enable), Priority: ix.Priority, Protocol: ix.Protocol, MinSeeders: 1}
			kind := "newznab"
			if ix.Protocol == "torrent" {
				kind = "torznab"
			}
			act.Kind = kind
			key := ix.str("apiKey")
			direct := (strings.EqualFold(ix.Implementation, "Newznab") || strings.EqualFold(ix.Implementation, "Torznab")) &&
				ix.str("baseUrl") != "" && strings.HasPrefix(key, SecretPrefix)
			var via string
			if direct {
				act.URL, act.APIPath, act.KeyRef = strings.TrimRight(ix.str("baseUrl"), "/"), apiPath(ix.str("apiPath")), strings.TrimPrefix(key, SecretPrefix)
				act.Via = "direct"
				if n := ix.num("minimumSeeders"); n > 0 {
					act.MinSeeders = n
				}
				via = fmt.Sprintf("%s · direct", strings.ToLower(ix.Implementation))
			} else {
				// Prowlarr hides keys (or the site has no API of its own):
				// read the indexer through Prowlarr's own feed, which works
				// with the Prowlarr API key while Prowlarr runs.
				act.URL, act.APIPath, act.Via = strings.TrimRight(prowlarr.URL, "/")+"/"+strconv.Itoa(ix.ID), "/api", "prowlarr"
				act.KeyFromSource = true
				why := "key hidden by Prowlarr"
				if !strings.EqualFold(ix.Implementation, "Newznab") && !strings.EqualFold(ix.Implementation, "Torznab") {
					why = firstNonEmpty(ix.DefinitionName, ix.Implementation) + " definition"
				}
				via = fmt.Sprintf("%s · through Prowlarr: stops working if Prowlarr stops (%s)", kind, why)
			}
			for _, t := range ix.Tags {
				if p, ok := proxyTags[t]; ok {
					act.Proxy = p
					via += " · uses " + p
				}
			}
			row := ProviderRow{App: "Prowlarr", Kind: "indexer", Name: act.Name, Detail: via, Label: "● READY", Tone: toneOK}
			switch {
			case !act.Enabled:
				row.Label, row.Tone = "○ STAYS DISABLED", toneMuted
			case act.Via == "prowlarr":
				row.Label, row.Tone = "◐ THROUGH PROWLARR", toneBrass
			}
			add(act, row)
		}
		for _, p := range proxies {
			b.carry(prowlarr, "indexer_proxy", p.ID, p.Name, 5, mustJSON(p))
			b.plan.Providers = append(b.plan.Providers, ProviderRow{App: "Prowlarr", Kind: "proxy", Name: p.Name,
				Detail: fmt.Sprintf("%s · %s", p.Implementation, p.str("host")), Label: "○ KEPT FOR PHASE 5", Tone: toneMuted})
		}
	}
	for _, k := range []Kind{Radarr, Sonarr, Lidarr} {
		a := b.snap.App(k)
		if !a.Has() {
			continue
		}
		var list []arrProvider
		a.Decode("indexer", &list)
		for _, ix := range list {
			base := strings.TrimRight(ix.str("baseUrl"), "/")
			if prowlHost != "" && (hostKey(base) == prowlHost || strings.HasSuffix(strings.TrimSpace(ix.Name), "(Prowlarr)")) {
				continue // Prowlarr's sync of an indexer already imported above
			}
			kind := strings.ToLower(ix.Implementation)
			if kind != "newznab" && kind != "torznab" {
				b.plan.Notes = append(b.plan.Notes, fmt.Sprintf("%s indexer %q (%s) isn't a Newznab or Torznab feed; add it again under Indexers.", k.Name(), ix.Name, ix.Implementation))
				continue
			}
			key := ix.str("apiKey")
			act := IndexerAction{Source: a.Source, App: k, SourceID: ix.ID, Name: strings.TrimSpace(ix.Name), Kind: kind,
				URL: base, APIPath: apiPath(ix.str("apiPath")), Priority: ix.Priority, Protocol: ix.Protocol,
				Enabled: enabled(ix.EnableRss) || enabled(ix.EnableAutomaticSearch), MinSeeders: max(ix.num("minimumSeeders"), 1),
				Tags: b.labels(a.Source, ix.Tags), Via: "direct"}
			row := ProviderRow{App: k.Name(), Kind: "indexer", Name: act.Name, Detail: kind + " · " + base, Label: "● READY", Tone: toneOK}
			if strings.HasPrefix(key, SecretPrefix) {
				act.KeyRef = strings.TrimPrefix(key, SecretPrefix)
			} else {
				act.Enabled = false
				row.Label, row.Tone = "▲ NEEDS KEY", toneWarn
				row.Detail += fmt.Sprintf(" · %s hides the key; enter it under Indexers", k.Name())
			}
			add(act, row)
		}
	}
}

func apiPath(p string) string {
	p = strings.TrimSpace(p)
	if p == "" {
		return "/api"
	}
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	return p
}

func (b *builder) clients() {
	type key struct {
		kind, host string
		port       int
	}
	seen := map[key]bool{}
	for _, lc := range b.local.Clients {
		seen[key{lc.Kind, strings.ToLower(lc.Host), lc.Port}] = true
	}
	localNames := map[string]bool{}
	for _, lc := range b.local.Clients {
		localNames[strings.ToLower(lc.Name)] = true
	}
	mapSeen := map[string]bool{}
	for _, m := range b.local.Mappings {
		mapSeen[strings.ToLower(m.Host)+"|"+cleanPath(m.Remote)] = true
	}
	for _, k := range []Kind{Radarr, Sonarr, Lidarr} {
		a := b.snap.App(k)
		if !a.Has() {
			continue
		}
		var list []arrProvider
		a.Decode("downloadclient", &list)
		for _, c := range list {
			impl := strings.ToLower(c.Implementation)
			kind := map[string]string{"qbittorrent": "qbittorrent", "sabnzbd": "sabnzbd"}[impl]
			host := c.str("host")
			kk := key{kind, strings.ToLower(host), c.num("port")}
			if kind == "" {
				kk.kind = impl
			}
			if seen[kk] {
				continue
			}
			seen[kk] = true
			if kind == "" {
				b.carry(a, "download_client", c.ID, c.Name, 9, mustJSON(c))
				b.plan.Providers = append(b.plan.Providers, ProviderRow{App: k.Name(), Kind: "client", Name: c.Name,
					Detail: fmt.Sprintf("%s · %s:%d", c.Implementation, host, c.num("port")), Label: "○ NOT SUPPORTED YET", Tone: toneMuted})
				continue
			}
			secretField := "password"
			if kind == "sabnzbd" {
				secretField = "apiKey"
			}
			act := ClientAction{Source: a.Source, App: k, SourceID: c.ID, Name: strings.TrimSpace(c.Name), Kind: kind, Host: host,
				Port: c.num("port"), UseSSL: c.flag("useSsl"), URLBase: c.str("urlBase"), Username: c.str("username"),
				Priority: max(c.Priority, 1), Enabled: enabled(c.Enable), RemoveCompleted: enabled(c.RemoveCompleted)}
			row := ProviderRow{App: k.Name(), Kind: "client", Name: act.Name, Detail: fmt.Sprintf("%s · %s:%d · category stayarr-films", c.Implementation, host, act.Port), Label: "● READY", Tone: toneOK}
			if v := c.str(secretField); strings.HasPrefix(v, SecretPrefix) {
				act.SecretRef = strings.TrimPrefix(v, SecretPrefix)
			} else if v == Masked || kind == "sabnzbd" {
				// Hidden by the app (SABnzbd can't work without its key).
				act.Enabled = false
				row.Label, row.Tone = "▲ NEEDS PASSWORD", toneWarn
				if kind == "sabnzbd" {
					row.Label = "▲ NEEDS API KEY"
				}
				row.Detail += fmt.Sprintf(" · %s hides it; enter it under Connections", k.Name())
			}
			if localNames[strings.ToLower(act.Name)] {
				act.Merge = true
				row.Label, row.Tone = "● ALREADY HERE", toneOK
			}
			b.plan.actions.Clients = append(b.plan.actions.Clients, act)
			b.plan.Providers = append(b.plan.Providers, row)
			if !act.Merge {
				b.plan.Counts.DownloadClients++
			}
		}
		var maps []arrRemotePath
		a.Decode("remotepathmapping", &maps)
		for _, m := range maps {
			mk := strings.ToLower(m.Host) + "|" + cleanPath(m.RemotePath)
			if mapSeen[mk] {
				continue
			}
			mapSeen[mk] = true
			b.plan.actions.Mappings = append(b.plan.actions.Mappings, MappingAction{Host: m.Host, Remote: m.RemotePath, Local: m.LocalPath})
			b.plan.Providers = append(b.plan.Providers, ProviderRow{App: k.Name(), Kind: "mapping", Name: m.Host,
				Detail: fmt.Sprintf("%s → %s", m.RemotePath, m.LocalPath), Label: "● READY", Tone: toneOK})
			b.plan.Counts.PathMappings++
		}
	}
}

// --- films ---

func (b *builder) films() {
	a := b.snap.App(Radarr)
	if !a.Has() {
		return
	}
	var movies []rMovie
	a.Decode("movie", &movies)
	sort.SliceStable(movies, func(i, j int) bool { return movies[i].ID < movies[j].ID })
	c := &b.plan.Counts
	var missing []*FilmAction
	for i := range movies {
		m := movies[i]
		if m.MovieFile == nil && m.HasFile {
			var files []rMovieFile
			if a.Decode("moviefile/"+strconv.Itoa(m.ID), &files) && len(files) > 0 {
				m.MovieFile = &files[0]
			}
		}
		c.FilmsFound++
		act := &FilmAction{Source: a.Source, SourceID: m.ID, Movie: m, Profile: b.profiles[a.Source][m.QualityProfileID],
			Tags: b.labels(a.Source, m.Tags)}
		act.Path, act.root = b.mapPath(a.Source, m.Path)
		if act.root != nil {
			act.root.holds++
		}
		if e, ok := b.done(a.Source, "film", m.ID); ok {
			act.Outcome, act.Reason = OutcomeAlready, "brought over in an earlier import ("+e.Outcome+")"
			c.FilmsAlready++
			b.plan.actions.Films = append(b.plan.actions.Films, act)
			continue
		}
		switch {
		case m.TmdbID <= 0:
			act.Outcome, act.Reason = OutcomeSkip, "Radarr has no TMDB id for it"
			c.FilmsSkipped++
		case b.local.FilmTMDB[int64(m.TmdbID)] != 0:
			act.Outcome, act.Reason = OutcomeMerge, "already in StayArrwhile"
			act.ExistingID = b.local.FilmTMDB[int64(m.TmdbID)]
			c.FilmsAlready++
		case m.MovieFile == nil:
			act.Outcome, act.Reason = OutcomeImport, "wanted in Radarr (no file yet)"
			c.FilmsWanted++
			c.Films++
		default:
			fp, root := b.mapPath(a.Source, m.MovieFile.Path)
			act.FilePath = fp
			switch {
			case root != nil && !root.reachable:
				act.Outcome, act.Reason = OutcomeImport, "file not checked: the folder isn't visible"
				c.FilmsUnverified++
				c.Films++
			case b.exists(fp):
				act.Outcome, act.HasFile = OutcomeImport, true
				c.FilmsOnDisk++
				c.Films++
			default:
				act.Outcome = OutcomeImport
				missing = append(missing, act)
			}
		}
		b.plan.actions.Films = append(b.plan.actions.Films, act)
	}
	if len(missing) > 0 {
		names := make([]string, 0, 3)
		for i, m := range missing {
			if i == 3 {
				break
			}
			names = append(names, fmt.Sprintf("%s (%d)", m.Movie.Title, m.Movie.Year))
		}
		list := joinAnd(names)
		if len(missing) > 3 {
			list = strings.Join(names, ", ") + fmt.Sprintf(" and %d more", len(missing)-3)
		}
		roots := map[string]bool{}
		for _, m := range missing {
			if r := b.rootFor(a.Source, m.Movie.Path); r != nil {
				roots[r.src] = true
			}
		}
		var rl []string
		for r := range roots {
			rl = append(rl, r)
		}
		sort.Strings(rl)
		n := len(missing)
		total := c.Films + n
		they := plural(n, "film", "films")
		choice := b.conflict(Conflict{
			ID: "missing-files", Source: fmt.Sprintf("Radarr · %s", they),
			Title: fmt.Sprintf("%s %s at files that no longer exist", they, map[bool]string{true: "points", false: "point"}[n == 1]),
			Body:  fmt.Sprintf("%s %s in Radarr, but %s files are gone from %s.", list, map[bool]string{true: "is", false: "are"}[n == 1], map[bool]string{true: "its", false: "their"}[n == 1], joinAnd(rl)),
			Options: []Option{
				{"wanted", "Import as wanted", fmt.Sprintf("All %d films come over. %s marked wanted and searched for again.", total, these(n))},
				{"skip", fmt.Sprintf("Skip %s", map[bool]string{true: "this one", false: "these " + strconv.Itoa(n)}[n == 1]), fmt.Sprintf("%d films come over. %s stay behind in Radarr.", total-n, strings.TrimSuffix(these(n), " are"))},
			},
		})
		c.FilmsMissing = n
		for _, m := range missing {
			if choice == "skip" {
				m.Outcome, m.Reason = OutcomeSkip, "its file is gone and you chose to skip it"
				c.FilmsSkipped++
				continue
			}
			m.Reason = "its file is gone; imported as wanted"
			m.FilePath = ""
			c.Films++
		}
	}
}

func these(n int) string {
	if n == 1 {
		return "This one is"
	}
	return fmt.Sprintf("These %d are", n)
}

// --- series (carried to phase 4) ---

func (b *builder) series() {
	a := b.snap.App(Sonarr)
	if !a.Has() {
		return
	}
	var list []json.RawMessage
	a.Decode("series", &list)
	c := &b.plan.Counts
	for _, raw := range list {
		var s sSeries
		_ = json.Unmarshal(raw, &s)
		id := strconv.Itoa(s.ID)
		local, root := b.mapPath(a.Source, s.Path)
		if root != nil {
			root.holds++
		}
		var files []sEpisodeFile
		a.Decode("episodefile/"+id, &files)
		found := 0
		for _, f := range files {
			fp, r := b.mapPath(a.Source, f.Path)
			if r != nil && r.reachable && b.exists(fp) {
				found++
			}
		}
		c.Series++
		c.EpisodeFiles += len(files)
		c.EpisodeFilesFound += found
		payload := carriedSeries{
			Series: raw, Episodes: a.Data["episode/"+id], EpisodeFiles: a.Data["episodefile/"+id],
			LocalPath: local, Profile: b.profiles[a.Source][s.QualityProfileID], Tags: b.labels(a.Source, s.Tags),
			FilesFound: found, RootReachable: root != nil && root.reachable,
		}
		b.carry(a, "series", s.ID, fmt.Sprintf("%s (%d)", s.Title, s.Year), 4, mustJSON(payload))
	}
}

type carriedSeries struct {
	Series        json.RawMessage `json:"series"`
	Episodes      json.RawMessage `json:"episodes"`
	EpisodeFiles  json.RawMessage `json:"episodeFiles"`
	LocalPath     string          `json:"localPath"`
	Profile       string          `json:"profile"`
	Tags          []string        `json:"tags"`
	FilesFound    int             `json:"filesFound"`
	RootReachable bool            `json:"rootReachable"`
}

// --- music (carried to phase 8) ---

// Metadata presets StayArrwhile will offer for artists (phase 8).
var metadataPresets = []struct {
	Value, Label       string
	Primary, Secondary []string
}{
	{"albums", "Albums only", []string{"album"}, []string{"studio"}},
	{"albums-eps", "Albums + EPs", []string{"album", "ep"}, []string{"studio"}},
	{"everything", "Everything", []string{"album", "ep", "single", "broadcast", "other"}, []string{"studio", "compilation", "soundtrack", "spokenword", "interview", "audiobook", "live", "remix", "dj-mix", "mixtape/street", "demo", "audio drama"}},
}

func allowedNames(items []lTypeItem) map[string]bool {
	out := map[string]bool{}
	for _, it := range items {
		if it.Allowed {
			out[strings.ToLower(it.AlbumType.Name)] = true
		}
	}
	return out
}

func (b *builder) music() {
	a := b.snap.App(Lidarr)
	if !a.Has() {
		return
	}
	var artists []json.RawMessage
	a.Decode("artist", &artists)
	var metas []lMetadataProfile
	a.Decode("metadataprofile", &metas)
	usedMeta := map[int]int{}
	type art struct {
		raw json.RawMessage
		a   lArtist
	}
	var list []art
	for _, raw := range artists {
		var x lArtist
		_ = json.Unmarshal(raw, &x)
		usedMeta[x.MetadataProfileID]++
		list = append(list, art{raw, x})
	}
	metaTarget := map[int]string{}
	for _, m := range metas {
		prim, sec := allowedNames(m.PrimaryAlbumTypes), allowedNames(m.SecondaryAlbumTypes)
		best, bestScore := -1, 1<<30
		scores := make([]int, len(metadataPresets))
		for i, p := range metadataPresets {
			s := symDiff(prim, p.Primary) + symDiff(sec, p.Secondary)
			scores[i] = s
			if s < bestScore {
				best, bestScore = i, s
			}
		}
		n := usedMeta[m.ID]
		row := ProfileRow{App: "Lidarr", Kind: "metadata", Source: m.Name, Used: plural(n, "artist", "artists")}
		if bestScore == 0 {
			metaTarget[m.ID] = metadataPresets[best].Value
			row.Becomes, row.Status, row.Tone = metadataPresets[best].Label, "● DIRECT", toneOK
		} else {
			// The next best preset is the alternative answer.
			alt := -1
			for i := range metadataPresets {
				if i != best && (alt < 0 || scores[i] < scores[alt] || (scores[i] == scores[alt] && i < alt)) {
					alt = i
				}
			}
			if best != 0 && alt != 0 {
				alt = 0
			}
			opts := []Option{}
			for _, i := range []int{best, alt} {
				p := metadataPresets[i]
				label := p.Label
				if i == best {
					label = "Map to “" + p.Label + "”"
				}
				opts = append(opts, Option{p.Value, label, metaResult(n, p.Value, prim, sec)})
			}
			v := b.conflict(Conflict{
				ID: "metadata:" + strconv.Itoa(m.ID), Source: "Lidarr · metadata profile",
				Title:   fmt.Sprintf("“%s” has no direct equivalent", m.Name),
				Body:    fmt.Sprintf("StayArrwhile groups release types differently. “%s” is the closest match for %s.", metadataPresets[best].Label, map[bool]string{true: "its 1 artist", false: "all " + plural(n, "artist", "artists")}[n == 1]),
				Options: opts,
			})
			metaTarget[m.ID] = v
			for _, p := range metadataPresets {
				if p.Value == v {
					row.Becomes = p.Label
				}
			}
			row.Status, row.Tone = "◐ CLOSEST MATCH", toneBrass
		}
		b.plan.Profiles = append(b.plan.Profiles, row)
		b.carry(a, "metadata_profile", m.ID, m.Name, 8, mustJSON(map[string]any{"profile": m, "target": metaTarget[m.ID]}))
	}
	var qps []arrProfile
	a.Decode("qualityprofile", &qps)
	usedQ := map[int]int{}
	for _, x := range list {
		usedQ[x.a.QualityProfileID]++
	}
	qpName := map[int]string{}
	for _, q := range qps {
		qpName[q.ID] = q.Name
		b.plan.Profiles = append(b.plan.Profiles, ProfileRow{App: "Lidarr", Kind: "music quality", Source: q.Name, Becomes: q.Name,
			Used: plural(usedQ[q.ID], "artist", "artists"), Status: "○ KEPT FOR PHASE 8", Tone: toneMuted})
		b.carry(a, "music_profile", q.ID, q.Name, 8, mustJSON(q))
	}
	c := &b.plan.Counts
	for _, x := range list {
		id := strconv.Itoa(x.a.ID)
		local, root := b.mapPath(a.Source, x.a.Path)
		if root != nil {
			root.holds++
		}
		var files []lTrackFile
		a.Decode("trackfile/"+id, &files)
		c.Artists++
		c.TrackFiles += len(files)
		b.carry(a, "artist", x.a.ID, x.a.ArtistName, 8, mustJSON(map[string]any{
			"artist": x.raw, "albums": a.Data["album/"+id], "trackFiles": a.Data["trackfile/"+id], "localPath": local,
			"qualityProfile": qpName[x.a.QualityProfileID], "metadataProfile": metaTarget[x.a.MetadataProfileID], "tags": b.labels(a.Source, x.a.Tags),
		}))
	}
}

func symDiff(have map[string]bool, want []string) int {
	w := map[string]bool{}
	for _, s := range want {
		w[s] = true
	}
	n := 0
	for k := range have {
		if !w[k] {
			n++
		}
	}
	for k := range w {
		if !have[k] {
			n++
		}
	}
	return n
}

func metaResult(n int, preset string, prim, sec map[string]bool) string {
	who := plural(n, "artist", "artists")
	var what string
	var keep map[string]bool
	switch preset {
	case "albums":
		what, keep = "studio albums only", map[string]bool{"album": true, "studio": true}
	case "albums-eps":
		what, keep = "albums and EPs", map[string]bool{"album": true, "ep": true, "studio": true}
	default:
		return fmt.Sprintf("%s monitored for every release type.", who)
	}
	words := map[string]string{"single": "singles", "live": "live sets", "compilation": "compilations", "remix": "remixes",
		"ep": "EPs", "soundtrack": "soundtracks", "broadcast": "broadcasts", "demo": "demos", "dj-mix": "DJ mixes", "mixtape/street": "mixtapes"}
	var dropped []string
	for _, set := range []map[string]bool{prim, sec} {
		keys := make([]string, 0, len(set))
		for k := range set {
			keys = append(keys, k)
		}
		sort.Slice(keys, func(i, j int) bool { return order(keys[i]) < order(keys[j]) })
		for _, k := range keys {
			if !keep[k] {
				if w, ok := words[k]; ok {
					dropped = append(dropped, w)
				}
			}
		}
	}
	s := fmt.Sprintf("%s monitored for %s.", who, what)
	if len(dropped) > 0 && preset == "albums-eps" {
		d := joinAnd(dropped)
		s += " " + strings.ToUpper(d[:1]) + d[1:] + " are ignored."
	}
	return s
}

func order(k string) int {
	o := map[string]int{"album": 0, "ep": 1, "single": 2, "studio": 3, "live": 4, "compilation": 5}
	if v, ok := o[k]; ok {
		return v
	}
	return 10
}

// --- subtitles (carried to phase 7) ---

func (b *builder) subtitles() {
	a := b.snap.App(Bazarr)
	if !a.Has() {
		return
	}
	var profiles []bProfile
	if !a.Decode("system/languages/profiles", &profiles) {
		var wrapped struct {
			Data []bProfile `json:"data"`
		}
		a.Decode("system/languages/profiles", &wrapped)
		profiles = wrapped.Data
	}
	var langs []bLanguage
	a.Decode("system/languages", &langs)
	names := map[string]string{}
	for _, l := range langs {
		names[strings.ToLower(l.Code2)] = l.Name
	}
	langName := func(code string) string {
		if n, ok := names[strings.ToLower(code)]; ok {
			return n
		}
		if n := decision.LanguageFromISO(code); n != "" {
			return strings.ToUpper(n[:1]) + n[1:]
		}
		return code
	}
	usage := func(key string) (map[int]int, int) {
		var wrapped struct {
			Data []bAssigned `json:"data"`
		}
		a.Decode(key, &wrapped)
		out := map[int]int{}
		for _, it := range wrapped.Data {
			if it.ProfileID != nil {
				out[*it.ProfileID]++
			}
		}
		return out, len(wrapped.Data)
	}
	seriesUse, seriesAll := usage("series")
	filmUse, filmAll := usage("movies")
	for _, p := range profiles {
		var langsIn []string
		for _, it := range p.Items {
			langsIn = append(langsIn, langName(it.Language))
		}
		applied := "applied to every film and series"
		if fu, su := filmUse[p.ProfileID], seriesUse[p.ProfileID]; (fu != filmAll || su != seriesAll) && (filmAll+seriesAll) > 0 {
			applied = fmt.Sprintf("applied to the %s and %s that use it in Bazarr", plural(fu, "film", "films"), plural(su, "series", "series"))
		}
		opts := []Option{{"map", "Map to subtitle profile", fmt.Sprintf("Subtitle profile “%s” %s.", p.Name, applied)}}
		row := ProfileRow{App: "Bazarr", Kind: "language", Source: p.Name, Used: "films + series"}
		if len(langsIn) > 1 {
			first := langsIn[0]
			rest := joinAnd(langsIn[1:])
			opts = append(opts, Option{"first", first + " only", fmt.Sprintf("Subtitle profile “%s”. %s subtitles already on disk are kept.", first, rest)})
			v := b.conflict(Conflict{
				ID: "subtitles:" + strconv.Itoa(p.ProfileID), Source: "Bazarr · language profile",
				Title:   fmt.Sprintf("“%s” becomes a subtitle profile", p.Name),
				Body:    "Subtitles are built in, so the Bazarr language profile turns into a StayArrwhile subtitle profile.",
				Options: opts,
			})
			if v == "first" {
				row.Becomes, row.Status, row.Tone = "Subtitles: "+first, "◐ NARROWED", toneBrass
			} else {
				row.Becomes, row.Status, row.Tone = "Subtitles: "+p.Name, "● CONVERTED", toneOK
			}
			b.carry(a, "subtitle_profile", p.ProfileID, p.Name, 7, mustJSON(map[string]any{"profile": p, "choice": v, "languages": langsIn}))
		} else {
			row.Becomes, row.Status, row.Tone = "Subtitles: "+p.Name, "● CONVERTED", toneOK
			b.carry(a, "subtitle_profile", p.ProfileID, p.Name, 7, mustJSON(map[string]any{"profile": p, "choice": "map", "languages": langsIn}))
		}
		b.plan.Profiles = append(b.plan.Profiles, row)
		b.plan.Counts.SubtitleProfiles++
	}
	for _, k := range []string{"series", "movies"} {
		if raw, ok := a.Data[k]; ok {
			b.carry(a, "subtitle_assignments", k, "Bazarr "+k+" profiles", 7, raw)
		}
	}
}

// --- users and requests (carried to phase 6) ---

func (b *builder) seerr() {
	a := b.snap.App(Seerr)
	if !a.Has() {
		return
	}
	var users []json.RawMessage
	a.Decode("user", &users)
	for _, raw := range users {
		var u seerrUser
		_ = json.Unmarshal(raw, &u)
		// Everyone comes in as a member, Seerr's admins too: only the owner
		// makes admins here, and promotes whoever should be one once the
		// import is done.
		mapTo, role := "new", "member"
		if u.ID == 1 {
			// Seerr's first user set it up: that's the owner.
			mapTo, role = "owner", "owner"
		} else {
			b.plan.Counts.Users++
			b.plan.actions.userNames = append(b.plan.actions.userNames, u.Name())
		}
		b.carry(a, "user", u.ID, u.Name(), 6, mustJSON(map[string]any{
			"user": raw, "quota": a.Data["user/"+strconv.Itoa(u.ID)+"/quota"], "mapTo": mapTo, "role": role, "signIn": u.SignIn(),
		}))
	}
	var reqs []json.RawMessage
	a.Decode("request", &reqs)
	for _, raw := range reqs {
		var r seerrRequest
		_ = json.Unmarshal(raw, &r)
		b.carry(a, "request", r.ID, fmt.Sprintf("%s request %d", r.Type, r.ID), 6, raw)
		b.plan.Counts.Requests++
	}
	if raw, ok := a.Data["settings/main"]; ok {
		b.carry(a, "seerr_settings", "main", "Seerr settings", 6, raw)
	}
}

// --- carrying ---

func (b *builder) carry(a *AppSnapshot, kind string, id any, title string, phase int, payload json.RawMessage) {
	sid := fmt.Sprint(id)
	act := CarryAction{Source: a.Source, App: a.Kind, Kind: kind, SourceID: sid, Title: strings.TrimSpace(title), Phase: phase, Payload: payload}
	if _, ok := b.done(a.Source, kind, sid); ok {
		act.Done = true
	}
	b.plan.actions.Carry = append(b.plan.actions.Carry, act)
}

func mustJSON(v any) json.RawMessage {
	b, err := json.Marshal(v)
	if err != nil {
		return json.RawMessage(`{}`)
	}
	return b
}

// --- apps, readout and summary ---

func (b *builder) appsAndReadout() {
	c := b.plan.Counts
	hosts := map[string]bool{}
	for _, k := range Kinds {
		a := b.snap.App(k)
		pa := PlanApp{Kind: k, Name: k.Name(), Becomes: k.Becomes(), Status: StatusSkipped}
		if a != nil {
			pa.URL, pa.Version, pa.Flavour, pa.Status, pa.Problem, pa.Warning = a.URL, a.Version, a.Flavour, a.Status, a.Problem, a.Warning
			if a.URL != "" && a.Status != StatusSkipped {
				if u, err := url.Parse(a.URL); err == nil {
					hosts[u.Hostname()] = true
				}
			}
		}
		if a.Has() {
			pa.Big, pa.Holds = b.appHolds(a)
		}
		b.plan.Apps = append(b.plan.Apps, pa)
	}
	if len(hosts) == 1 {
		for h := range hosts {
			b.plan.Host = h
		}
	}
	add := func(k Kind, key, label string, v int, from string) {
		if b.snap.App(k).Has() {
			b.plan.Readout = append(b.plan.Readout, Readout{key, label, v, from})
		}
	}
	add(Radarr, "films", "Films", c.Films, "Radarr")
	add(Sonarr, "series", "Series", c.Series, "Sonarr")
	add(Lidarr, "artists", "Artists", c.Artists, "Lidarr")
	if b.snap.App(Prowlarr).Has() {
		add(Prowlarr, "indexers", "Indexers", c.Indexers, "Prowlarr")
	} else if c.Indexers > 0 {
		b.plan.Readout = append(b.plan.Readout, Readout{"indexers", "Indexers", c.Indexers, "Radarr · Sonarr"})
	}
	if c.CustomFormats > 0 {
		b.plan.Readout = append(b.plan.Readout, Readout{"customFormats", "Custom formats", c.CustomFormats, "Radarr · Sonarr"})
	}
	add(Seerr, "users", "Users", c.Users, "Seerr")
	add(Seerr, "requests", "Requests", c.Requests, "Seerr")
}

func (b *builder) appHolds(a *AppSnapshot) (big, holds string) {
	rootsOf := func() string {
		var rs []string
		for _, r := range b.roots {
			if r.source == a.Source {
				rs = append(rs, r.src)
			}
		}
		sort.Strings(rs)
		if len(rs) == 0 {
			return "no root folder"
		}
		return "root " + strings.Join(rs, ", ")
	}
	profileNames := func() string {
		var ps []arrProfile
		a.Decode("qualityprofile", &ps)
		var names []string
		for _, p := range ps {
			names = append(names, p.Name)
		}
		return fmt.Sprintf("%s (%s)", plural(len(ps), "profile", "profiles"), strings.Join(names, ", "))
	}
	c := b.plan.Counts
	switch a.Kind {
	case Radarr:
		return plural(c.FilmsFound, "film", "films"), profileNames() + " · " + rootsOf()
	case Sonarr:
		return plural(c.Series, "series", "series"), profileNames() + " · " + rootsOf()
	case Lidarr:
		var metas []lMetadataProfile
		a.Decode("metadataprofile", &metas)
		var names []string
		for _, m := range metas {
			names = append(names, "“"+m.Name+"”")
		}
		label := "Metadata profile"
		if len(names) != 1 {
			label = "Metadata profiles"
		}
		return plural(c.Artists, "artist", "artists"), fmt.Sprintf("%s %s · %s", label, joinAnd(names), rootsOf())
	case Prowlarr:
		var names []string
		for _, a := range b.plan.actions.Indexers {
			if a.App == Prowlarr {
				names = append(names, a.Name)
			}
		}
		h := strings.Join(names, ", ")
		var proxies []arrProvider
		a.Decode("indexerproxy", &proxies)
		for _, p := range proxies {
			host := p.str("host")
			if u, err := url.Parse(host); err == nil && u.Port() != "" {
				host = ":" + u.Port()
			}
			h += fmt.Sprintf(" · %s at %s", p.Name, host)
		}
		if h == "" {
			h = "No indexers"
		}
		return plural(c.Indexers, "indexer", "indexers"), h
	case Bazarr:
		var names []string
		for _, r := range b.plan.Profiles {
			if r.App == "Bazarr" {
				names = append(names, "“"+r.Source+"”")
			}
		}
		return plural(c.SubtitleProfiles, "language profile", "language profiles"), joinAnd(names) + " for films and series"
	case Seerr:
		names := b.plan.actions.userNames
		h := joinAnd(names)
		if h == "" {
			h = "No users besides you"
		}
		return fmt.Sprintf("%s · %s", plural(c.Users, "user", "users"), plural(c.Requests, "request", "requests")), h + ", with their request history"
	}
	return "", ""
}

func (b *builder) summary() {
	c := b.plan.Counts
	add := func(r SummaryRow) {
		if r.Tone == "" {
			r.Tone = toneTeal
		}
		b.plan.Summary = append(b.plan.Summary, r)
	}
	if b.snap.App(Radarr).Has() {
		var notes []string
		notes = append(notes, fmt.Sprintf("%d on disk", c.FilmsOnDisk))
		tone := toneTeal
		if c.FilmsMissing > 0 {
			if b.chosen("missing-files") == "skip" {
				notes = append(notes, fmt.Sprintf("%d skipped", c.FilmsMissing))
				tone = toneBrass
			} else {
				notes = append(notes, fmt.Sprintf("%d marked wanted", c.FilmsMissing))
			}
		}
		if c.FilmsWanted > 0 {
			notes = append(notes, fmt.Sprintf("%d already wanted", c.FilmsWanted))
		}
		if c.FilmsUnverified > 0 {
			notes = append(notes, fmt.Sprintf("%d not checked", c.FilmsUnverified))
			tone = toneWarn
		}
		if c.FilmsAlready > 0 {
			notes = append(notes, fmt.Sprintf("%d already here", c.FilmsAlready))
		}
		add(SummaryRow{Key: "films", Label: "Films", Value: strconv.Itoa(c.Films), Note: strings.Join(notes, " · "), Tone: tone})
	}
	if b.snap.App(Sonarr).Has() {
		note := "episodes matched by path"
		if c.EpisodeFiles > 0 {
			note = fmt.Sprintf("%d of %d episode files matched by path", c.EpisodeFilesFound, c.EpisodeFiles)
		}
		add(SummaryRow{Key: "series", Label: "Series", Value: strconv.Itoa(c.Series), Note: note, Phase: 4})
	}
	if b.snap.App(Lidarr).Has() {
		note := "albums monitored as in Lidarr"
		for _, cf := range b.plan.Conflicts {
			if strings.HasPrefix(cf.ID, "metadata:") {
				note = map[string]string{"albums": "albums only", "albums-eps": "albums + EPs monitored", "everything": "every release type"}[cf.Chosen]
			}
		}
		add(SummaryRow{Key: "artists", Label: "Artists", Value: strconv.Itoa(c.Artists), Note: note, Phase: 8})
	}
	if c.QualityProfilesIn > 0 {
		combined := c.QualityProfilesIn - c.QualityProfilesOut
		note := fmt.Sprintf("%d found · %s combined", c.QualityProfilesIn, plural(combined, "pair", "pairs"))
		tone := toneTeal
		for _, cf := range b.plan.Conflicts {
			if strings.HasPrefix(cf.ID, "profile:") && cf.Chosen == "separate" {
				note = fmt.Sprintf("%d found · %s kept as two", c.QualityProfilesIn, strings.TrimSuffix(strings.TrimPrefix(cf.Title, "Both apps have a profile called “"), "”"))
				tone = toneBrass
			}
		}
		if combined == 0 && tone == toneTeal {
			note = fmt.Sprintf("%d found · each kept", c.QualityProfilesIn)
		}
		add(SummaryRow{Key: "qualityProfiles", Label: "Quality profiles", Value: strconv.Itoa(c.QualityProfilesOut), Note: note, Tone: tone})
	}
	if c.CustomFormats > 0 {
		add(SummaryRow{Key: "customFormats", Label: "Custom formats", Value: strconv.Itoa(c.CustomFormats), Note: "scores kept · TRaSH sync continues"})
	}
	if c.Indexers > 0 {
		var notes []string
		for _, ix := range b.plan.actions.Indexers {
			if !ix.Enabled {
				notes = append(notes, ix.Name+" stays disabled")
			}
		}
		if c.IndexersViaProwl > 0 {
			notes = append(notes, fmt.Sprintf("%d through Prowlarr, until replaced by direct connections", c.IndexersViaProwl))
		}
		for _, p := range b.plan.Providers {
			if p.Kind == "proxy" {
				notes = append(notes, p.Name+" carried to Settings · Indexers")
			}
		}
		add(SummaryRow{Key: "indexers", Label: "Indexers", Value: strconv.Itoa(c.Indexers), Note: strings.Join(notes, " · ")})
	}
	if len(b.plan.actions.Clients) > 0 || c.PathMappings > 0 {
		note := plural(c.PathMappings, "path mapping", "path mappings")
		tone := toneTeal
		for _, p := range b.plan.Providers {
			if p.Kind == "client" && strings.HasPrefix(p.Label, "▲") {
				note += " · passwords to re-enter"
				tone = toneBrass
				break
			}
		}
		add(SummaryRow{Key: "downloadClients", Label: "Download clients", Value: strconv.Itoa(c.DownloadClients), Note: note, Tone: tone})
	}
	if b.snap.App(Bazarr).Has() {
		note := ""
		for _, r := range b.plan.Profiles {
			if r.App == "Bazarr" {
				note = strings.TrimPrefix(r.Becomes, "Subtitles: ")
				break
			}
		}
		add(SummaryRow{Key: "subtitleProfiles", Label: plural2(c.SubtitleProfiles, "Subtitle profile", "Subtitle profiles"), Value: strconv.Itoa(c.SubtitleProfiles), Note: note, Phase: 7})
	}
	if b.snap.App(Seerr).Has() {
		add(SummaryRow{Key: "users", Label: "Users", Value: strconv.Itoa(c.Users), Note: strings.Join(b.plan.actions.userNames, ", ") + " · Seerr history kept", Phase: 6})
		add(SummaryRow{Key: "requests", Label: "Requests", Value: strconv.Itoa(c.Requests), Note: "statuses carried over", Phase: 6})
	}
	var parts []string
	for _, cat := range []struct {
		n    int
		s, p string
	}{{c.QualityProfilesIn, "quality profile", "quality profiles"}} {
		if cat.n > 0 {
			parts = append(parts, plural(cat.n, cat.s, cat.p)+" → "+strconv.Itoa(c.QualityProfilesOut))
		}
	}
	var meta, lang, music int
	for _, r := range b.plan.Profiles {
		switch r.Kind {
		case "metadata":
			meta++
		case "language":
			lang++
		case "music quality":
			music++
		}
	}
	if music > 0 {
		parts = append(parts, fmt.Sprintf("%d music", music))
	}
	if meta > 0 {
		parts = append(parts, fmt.Sprintf("%d metadata", meta))
	}
	if lang > 0 {
		parts = append(parts, fmt.Sprintf("%d language", lang))
	}
	b.plan.ProfMeta = strings.Join(parts, " · ")
}

func (b *builder) chosen(id string) string {
	for _, c := range b.plan.Conflicts {
		if c.ID == id {
			return c.Chosen
		}
	}
	return ""
}

func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return strconv.Itoa(n) + " " + many
}

func plural2(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

func joinAnd(s []string) string {
	switch len(s) {
	case 0:
		return ""
	case 1:
		return s[0]
	}
	return strings.Join(s[:len(s)-1], ", ") + " and " + s[len(s)-1]
}

func firstNonEmpty(s ...string) string {
	for _, v := range s {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}
