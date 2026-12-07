package decision

import (
	"bufio"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stayarrwhile/stayarrwhile/internal/quality"
)

// corpusCase is one line of testdata/decision/*.jsonl: a profile, a title
// and the releases an indexer offered, with what the engine must make of
// them. Only the expectations present are checked. The corpus only grows
// (CONTRIBUTING.md): fix the engine, not a case.
type corpusCase struct {
	Name     string `json:"name"`
	Profile  string `json:"profile"` // a DefaultProfiles name
	Fallback *struct {
		Allow      []string `json:"allow"` // quality names
		MinSeeders int      `json:"minSeeders"`
	} `json:"fallback"`
	FallbackOn bool `json:"fallbackOn"`
	// UpgradeAllowed overrides the profile's own (nil = as it is).
	UpgradeAllowed *bool `json:"upgradeAllowed"`
	// FallbackEpisodes are the episode numbers the series' fallback may take
	// (nil = no limit).
	FallbackEpisodes []int `json:"fallbackEpisodes"`
	// Language overrides the profile's language ("" = as it is): english,
	// original, any (item 174).
	Language string `json:"language"`
	// Propers overrides Media management's "Propers and repacks" ("" = the
	// default, preferAndUpgrade): doNotUpgrade, doNotPrefer.
	Propers string `json:"propers"`
	Item    *struct {
		Kind     string `json:"kind"` // episode
		Title    string `json:"title"`
		Year     int    `json:"year"`
		Season   int    `json:"season"`
		Episodes []int  `json:"episodes"`
		// OriginalLanguage overrides the title's ("" = not known); nil keeps
		// it. SpokenLanguages are TMDB's (nil = not known yet, item 174).
		OriginalLanguage *string  `json:"originalLanguage"`
		SpokenLanguages  []string `json:"spokenLanguages"`
		// RuntimeMin overrides the title's runtime (0 = not known yet).
		RuntimeMin *int `json:"runtimeMin"`
		// SeriesType is the series' type ("anime"; "" = standard).
		SeriesType string `json:"seriesType"`
	} `json:"item"`
	Existing string `json:"existing"` // the title's file, a quality name
	// ExistingGB is its size (GiB).
	ExistingGB float64 `json:"existingGB"`
	// Replace searches for a copy that fits over a file that doesn't: the
	// lowest resolution it may have (0: any).
	Replace *struct {
		MinResolution int `json:"minResolution"`
	} `json:"replace"`
	// ExistingRelease is the title's file by its release name: its quality
	// (unless Existing names one) and its score with the profile's formats,
	// as the library scores a file.
	ExistingRelease string `json:"existingRelease"`
	// ExistingFile says more of that file: its release group, custom-format
	// score and revision (a proper or repack, version 2), and whether a
	// person keeps it as it is.
	ExistingFile *struct {
		Group   string `json:"group"`
		Score   int    `json:"score"`
		Version int    `json:"version"`
		Repack  bool   `json:"repack"`
		Kept    bool   `json:"kept"`
	} `json:"existingFile"`
	// Queued is a release already downloading for the title, by its name
	// (its quality as the name reads, unless Quality names one).
	Queued *struct {
		Title   string `json:"title"`
		Quality string `json:"quality"`
	} `json:"queued"`
	// OtherFilms are the years of other films TMDB knows by the title
	// (item 149); OtherFilmsError makes that lookup fail. SameTitleYears are
	// the library's other films of the title (audit R1-10).
	OtherFilms      *[]int `json:"otherFilms"`
	OtherFilmsError bool   `json:"otherFilmsError"`
	SameTitleYears  []int  `json:"sameTitleYears"`
	Disk            *struct {
		PreferSmaller bool   `json:"preferSmaller"`
		PauseUpgrades bool   `json:"pauseUpgrades"`
		Why           string `json:"why"`
	} `json:"disk"`
	FreeGB            float64 `json:"freeGB"`
	FloorGB           float64 `json:"floorGB"`
	IndexerMinSeeders int     `json:"indexerMinSeeders"`
	Releases          []struct {
		Title   string  `json:"title"`
		SizeGB  float64 `json:"sizeGB"`
		Torrent bool    `json:"torrent"`
		Seeders int     `json:"seeders"`
		TMDbID  int     `json:"tmdbId"`
	} `json:"releases"`

	// Grab is the release to grab ("" = none).
	Grab *string `json:"grab"`
	// Has and HasNot: rejection codes a release must and mustn't carry.
	Has    map[string][]string `json:"has"`
	HasNot map[string][]string `json:"hasNot"`
	// Temporary: releases rejected only for now (they may clear by themselves).
	Temporary []string `json:"temporary"`
	// ByFallback and NotByFallback: whether the profile's fallback is what
	// let the release in.
	ByFallback    []string `json:"byFallback"`
	NotByFallback []string `json:"notByFallback"`
	// Says: words a release's rejections must include, to say what is known
	// rather than a guess (item 174).
	Says map[string]string `json:"says"`

	// MinFormatScore overrides the profile's minimum score (nil = its own).
	MinFormatScore *int `json:"minFormatScore"`
	// Formats score more formats in the profile: a new one matching a
	// release-name pattern (Title), or a default one by its name.
	Formats []struct {
		Name  string `json:"name"`
		Title string `json:"title"`
		Score int    `json:"score"`
	} `json:"formats"`
	// File is the title's file in place, for the fit check: the release it
	// came from, its size (sizeGB in GiB, as the releases' sizes, or bytes)
	// and its quality.
	File *struct {
		Title   string  `json:"title"`
		SizeGB  float64 `json:"sizeGB"`
		Bytes   *int64  `json:"bytes"`
		Quality string  `json:"quality"`
	} `json:"file"`
	// Fits is the fit check's verdict on File, MisfitCodes its reasons'
	// codes (each once, in order) and MisfitSays words its reasons include.
	Fits        *bool    `json:"fits"`
	MisfitCodes []string `json:"misfitCodes"`
	MisfitSays  []string `json:"misfitSays"`
	// FileScore is the score the fit check gives File, the one the library
	// keeps with it (CheckFitScore).
	FileScore *int `json:"fileScore"`
	// FileInPlace makes File the title's file, with that score, when the
	// releases are judged; CutoffMet is whether it meets the cutoff then.
	FileInPlace bool  `json:"fileInPlace"`
	CutoffMet   *bool `json:"cutoffMet"`
}

func qualityID(t *testing.T, name string) int {
	t.Helper()
	q, ok := quality.ByName(name)
	if !ok {
		t.Fatalf("no quality %q", name)
	}
	return q.ID
}

// corpusContext builds the engine's context the way a new install has it:
// the default profiles, scored with the default video formats.
func corpusContext(t *testing.T, c corpusCase) (*Context, Item) {
	t.Helper()
	profiles, scores := DefaultProfiles()
	fmts := DefaultVideoFormats()
	ids := map[string]int{}
	for i := range fmts {
		fmts[i].ID = i + 1
		ids[fmts[i].Name] = fmts[i].ID
	}
	var p Profile
	for i, pr := range profiles {
		if pr.Name == c.Profile {
			p = pr
			p.ID = i + 1
		}
	}
	if p.Name == "" {
		t.Fatalf("no default profile %q", c.Profile)
	}
	p.FormatScores = map[int]int{}
	for name, score := range scores[p.Name] {
		p.FormatScores[ids[name]] = score
	}
	for _, f := range c.Formats {
		id, ok := ids[f.Name]
		if !ok {
			if f.Title == "" {
				t.Fatalf("no default format %q, and no pattern for a new one", f.Name)
			}
			id = len(fmts) + 1
			fmts = append(fmts, CustomFormat{ID: id, Name: f.Name, Specs: []FormatSpec{{Name: f.Name, Implementation: SpecReleaseTitle, Value: f.Title}}})
			ids[f.Name] = id
		}
		p.FormatScores[id] = f.Score
	}
	if c.Fallback != nil {
		p.Fallback.MinSeeders = c.Fallback.MinSeeders
		p.Fallback.Allow = []int{}
		for _, n := range c.Fallback.Allow {
			p.Fallback.Allow = append(p.Fallback.Allow, qualityID(t, n))
		}
	}
	if c.UpgradeAllowed != nil {
		p.UpgradeAllowed = *c.UpgradeAllowed
	}
	if c.Language != "" {
		p.Language = c.Language
	}
	if c.MinFormatScore != nil {
		p.MinFormatScore = *c.MinFormatScore
	}
	ctx := &Context{
		Now: now, Profile: p, Definitions: defs(), Formats: fmts,
		DelayProfiles: []DelayProfile{DefaultDelayProfile()}, Settings: DefaultSettings(), Search: "auto", FreeSpace: -1,
		FallbackOn: c.FallbackOn,
	}
	if c.Propers != "" {
		ctx.Settings.PropersAndRepacks = c.Propers
	}
	if c.Disk != nil {
		ctx.Disk = DiskStage{PreferSmaller: c.Disk.PreferSmaller, PauseUpgrades: c.Disk.PauseUpgrades, Why: c.Disk.Why}
	}
	if c.FloorGB > 0 {
		ctx.Settings.FreeSpaceFloor = int64(c.FloorGB * (1 << 30))
		ctx.FreeSpace, ctx.Location = int64(c.FreeGB*(1<<30)), "/media"
	}
	if c.IndexerMinSeeders > 0 {
		ctx.IndexerMinSeeders = func(int) int { return c.IndexerMinSeeders }
	}
	it := northlight
	if c.Item != nil && c.Item.Kind == "episode" {
		it = Item{Kind: "episode", ID: 7, Title: c.Item.Title, Year: c.Item.Year, TMDbID: 812100, Season: c.Item.Season,
			Episodes: c.Item.Episodes, RuntimeMin: 45 * len(c.Item.Episodes), OriginalLanguage: "english", AllowSeasonPack: true}
		for _, e := range c.Item.Episodes {
			it.EpisodeIDs = append(it.EpisodeIDs, int64(700+e))
		}
		it.Label = EpisodeLabel(it.Season, nil, it.Episodes, len(it.Episodes) > 1)
		it.SeriesType = c.Item.SeriesType
		if c.FallbackEpisodes != nil {
			ctx.FallbackEpisodes = map[int64]bool{}
			for _, e := range c.FallbackEpisodes {
				ctx.FallbackEpisodes[int64(700+e)] = true
			}
		}
		ctx.Definitions = map[int]QualityDefinition{}
		for _, d := range DefaultTVDefinitions() {
			ctx.Definitions[d.QualityID] = d
		}
	}
	if c.Item != nil {
		if c.Item.Kind != "episode" && c.Item.Title != "" {
			it.Title, it.Year = c.Item.Title, c.Item.Year
		}
		if c.Item.OriginalLanguage != nil {
			it.OriginalLanguage = *c.Item.OriginalLanguage
		}
		it.SpokenLanguages = c.Item.SpokenLanguages
		if c.Item.RuntimeMin != nil {
			it.RuntimeMin = *c.Item.RuntimeMin
		}
	}
	it.SameTitleYears = c.SameTitleYears
	switch {
	case c.OtherFilmsError:
		it.OtherFilms = func(string) ([]int, error) { return nil, errors.New("TMDB didn't answer") }
	case c.OtherFilms != nil:
		years := *c.OtherFilms
		it.OtherFilms = func(string) ([]int, error) { return years, nil }
	}
	if c.Existing != "" {
		it.Existing = &ExistingFile{QualityID: qualityID(t, c.Existing), Revision: quality.Revision{Version: 1}, Languages: []string{"english"},
			Size: int64(c.ExistingGB * (1 << 30))}
		if f := c.ExistingFile; f != nil {
			it.Existing.ReleaseGroup, it.Existing.CFScore = f.Group, f.Score
			it.Existing.Revision = quality.Revision{Version: max(f.Version, 1), IsRepack: f.Repack}
			it.Existing.Kept = f.Kept
		}
	}
	if c.Queued != nil {
		p := ParseFor(it, c.Queued.Title)
		q := Queued{Title: c.Queued.Title, QualityID: p.Quality.Quality.ID, Revision: p.Quality.Revision, Group: p.ReleaseGroup, Progress: 0.4}
		if c.Queued.Quality != "" {
			q.QualityID = qualityID(t, c.Queued.Quality)
		}
		ctx.InQueue = func(Item) *Queued { return &q }
	}
	if c.ExistingRelease != "" {
		p := ParseFor(it, c.ExistingRelease)
		q := p.Quality.Quality
		if c.Existing != "" {
			q, _ = quality.ByID(it.Existing.QualityID)
		}
		langs := ResolveLanguages(p.Languages, it.OriginalLanguage)
		_, score := ScoreFormats(ctx.Formats, ctx.Profile, FormatInput{Title: c.ExistingRelease, Parsed: p, Quality: q,
			Languages: langs, OriginalLanguage: it.OriginalLanguage})
		it.Existing = &ExistingFile{QualityID: q.ID, Revision: p.Quality.Revision, CFScore: score, Languages: langs,
			SourceGuessed: !p.Quality.Named(), ReleaseGroup: p.ReleaseGroup}
	}
	if c.Replace != nil {
		ctx.Replace = &Replace{MinResolution: c.Replace.MinResolution}
	}
	return ctx, it
}

// TestDecisionCorpus runs testdata/decision: the quality fallback (F16)
// and the disk-aware choices (F18), case by case.
func TestDecisionCorpus(t *testing.T) {
	files, err := filepath.Glob(filepath.Join("..", "..", "testdata", "decision", "*.jsonl"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no decision corpus: %v", err)
	}
	total := 0
	for _, f := range files {
		fh, err := os.Open(f)
		if err != nil {
			t.Fatal(err)
		}
		sc := bufio.NewScanner(fh)
		sc.Buffer(make([]byte, 1<<20), 1<<20)
		line := 0
		for sc.Scan() {
			line++
			if len(sc.Bytes()) == 0 {
				continue
			}
			var c corpusCase
			if err := json.Unmarshal(sc.Bytes(), &c); err != nil {
				t.Fatalf("%s:%d: %v", filepath.Base(f), line, err)
			}
			total++
			t.Run(filepath.Base(f)+"/"+c.Name, func(t *testing.T) { runCorpusCase(t, c) })
		}
		fh.Close()
		if err := sc.Err(); err != nil {
			t.Fatal(err)
		}
	}
	if total < 25 {
		t.Fatalf("the decision corpus has %d cases; it only grows", total)
	}
}

func runCorpusCase(t *testing.T, c corpusCase) {
	ctx, it := corpusContext(t, c)
	if c.FileInPlace && c.File != nil {
		f := corpusFile(t, c)
		_, score := CheckFitScore(ctx, it, f)
		p := ParseFor(it, f.Title)
		it.Existing = &ExistingFile{QualityID: f.QualityID, CFScore: score, Size: f.Size, Revision: p.Quality.Revision,
			ReleaseGroup: p.ReleaseGroup, Languages: []string{"english"}}
		if c.CutoffMet != nil && CutoffMet(ctx.Profile, it.Existing) != *c.CutoffMet {
			t.Errorf("cutoff met with the file in place (score %d): %v, want %v", score, !*c.CutoffMet, *c.CutoffMet)
		}
	}
	cands := make([]Candidate, 0, len(c.Releases))
	for _, r := range c.Releases {
		mods := []func(*Candidate){size(r.SizeGB)}
		if r.Torrent {
			mods = append(mods, torrent(r.Seeders))
		}
		if r.TMDbID != 0 {
			id := r.TMDbID
			mods = append(mods, func(c *Candidate) { c.TMDbID = id })
		}
		cands = append(cands, cand(r.Title, mods...))
	}
	ds := Evaluate(ctx, it, cands)
	by := map[string]Decision{}
	for _, d := range ds {
		by[d.Candidate.Title] = d
	}
	get := func(title string) Decision {
		t.Helper()
		d, ok := by[title]
		if !ok {
			t.Fatalf("the case names %q, which isn't one of its releases", title)
		}
		return d
	}
	if c.Grab != nil {
		best, ok := Best(ds)
		got := ""
		if ok {
			got = best.Candidate.Title
		}
		if got != *c.Grab {
			for _, d := range ds {
				t.Logf("  %s: rank %d score %d fallback %v %v", d.Candidate.Title, d.QualityRank, d.Score, d.Fallback, codes(d))
			}
			t.Fatalf("grabbed %q, want %q", got, *c.Grab)
		}
	}
	for title, want := range c.Has {
		d := get(title)
		for _, code := range want {
			if !d.Has(code) {
				t.Errorf("%s: rejections %v, want %s", title, codes(d), code)
			}
		}
	}
	for title, not := range c.HasNot {
		d := get(title)
		for _, code := range not {
			if d.Has(code) {
				t.Errorf("%s: rejections %v, mustn't have %s", title, codes(d), code)
			}
		}
	}
	for title, words := range c.Says {
		d := get(title)
		said := false
		for _, r := range d.Rejections {
			said = said || strings.Contains(r.Message, words)
		}
		if !said {
			t.Errorf("%s: rejections say %q, want %q", title, messages(d), words)
		}
	}
	for _, title := range c.Temporary {
		if d := get(title); !d.TemporarilyRejected() {
			t.Errorf("%s: rejections %v, want only temporary ones", title, codes(d))
		}
	}
	for _, title := range c.ByFallback {
		if d := get(title); !d.Fallback {
			t.Errorf("%s: not marked as let in by the fallback (%v)", title, codes(d))
		}
	}
	for _, title := range c.NotByFallback {
		if d := get(title); d.Fallback {
			t.Errorf("%s: marked as let in by the fallback, but it passes on its own", title)
		}
	}
	// Every rejection has its plain words.
	for _, d := range ds {
		for _, r := range d.Rejections {
			if r.Message == "" {
				t.Errorf("%s: %s has no message", d.Candidate.Title, r.Code)
			}
		}
	}
	if c.File != nil {
		runFitCase(t, c, ctx, it)
	}
}

// corpusFile is the case's file in place as the fit check reads it.
func corpusFile(t *testing.T, c corpusCase) FileFacts {
	t.Helper()
	f := FileFacts{Title: c.File.Title, QualityID: qualityID(t, c.File.Quality), Size: int64(c.File.SizeGB * (1 << 30))}
	if c.File.Bytes != nil {
		f.Size = *c.File.Bytes
	}
	return f
}

// runFitCase checks the fit check's verdict on the case's file in place.
func runFitCase(t *testing.T, c corpusCase, ctx *Context, it Item) {
	t.Helper()
	f := corpusFile(t, c)
	ms, score := CheckFitScore(ctx, it, f)
	if c.FileScore != nil && score != *c.FileScore {
		t.Errorf("the file's score %d, want %d", score, *c.FileScore)
	}
	var codes, texts []string
	for _, m := range ms {
		if m.Text == "" {
			t.Errorf("reason %s has no words", m.Code)
		}
		if !slices.Contains(codes, m.Code) {
			codes = append(codes, m.Code)
		}
		texts = append(texts, m.Text)
	}
	if c.Fits != nil && *c.Fits != (len(ms) == 0) {
		t.Fatalf("fits = %v, want %v; reasons %q", len(ms) == 0, *c.Fits, texts)
	}
	if c.MisfitCodes != nil && !slices.Equal(codes, c.MisfitCodes) {
		t.Errorf("reasons' codes %v, want %v (%q)", codes, c.MisfitCodes, texts)
	}
	for _, words := range c.MisfitSays {
		said := false
		for _, s := range texts {
			said = said || strings.Contains(s, words)
		}
		if !said {
			t.Errorf("reasons say %q, want %q", texts, words)
		}
	}
}

// messages are a decision's rejections in words.
func messages(d Decision) []string {
	out := []string{}
	for _, r := range d.Rejections {
		out = append(out, r.Message)
	}
	return out
}
