package indexers

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"strings"
	"sync"
	"time"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/httpx"
	"github.com/stayarrwhile/stayarrwhile/internal/indexers/cardigann"
	"github.com/stayarrwhile/stayarrwhile/internal/indexers/flaresolverr"
)

// OptionsKey is the settings key for indexer options.
const OptionsKey = "indexers"

// Options are the indexer manager's settings (Settings · Indexers).
type Options struct {
	SearchTimeoutS int          `json:"searchTimeoutS"`
	FlareSolverr   FlareOptions `json:"flaresolverr"`
}

// FlareOptions is the FlareSolverr endpoint.
type FlareOptions struct {
	URL        string `json:"url"`
	TimeoutS   int    `json:"timeoutS"`
	SessionMin int    `json:"sessionMin"`
	// Slots is how many challenges go to FlareSolverr at once (v0.4.0,
	// item 67; default 1: it solves one browser at a time).
	Slots int `json:"slots"`
}

// TimeoutDuration is FlareSolverr's timeout per challenge.
func (o FlareOptions) TimeoutDuration() time.Duration { return time.Duration(o.TimeoutS) * time.Second }

// DefaultOptions are used until the owner saves their own.
func DefaultOptions() Options {
	return Options{SearchTimeoutS: 20, FlareSolverr: FlareOptions{TimeoutS: 60, SessionMin: 30, Slots: 1}}
}

// Options returns the saved options (defaults filled in).
func (s *Service) Options(ctx context.Context) Options {
	o := DefaultOptions()
	if s.Settings != nil {
		_ = s.Settings.LoadJSON(ctx, OptionsKey, &o)
	}
	if o.SearchTimeoutS <= 0 {
		o.SearchTimeoutS = 20
	}
	if o.FlareSolverr.TimeoutS <= 0 {
		o.FlareSolverr.TimeoutS = 60
	}
	if o.FlareSolverr.SessionMin <= 0 {
		o.FlareSolverr.SessionMin = 30
	}
	if o.FlareSolverr.Slots <= 0 {
		o.FlareSolverr.Slots = 1
	}
	return o
}

// SaveOptions checks and stores the options.
func (s *Service) SaveOptions(ctx context.Context, o Options) (Options, error) {
	if o.SearchTimeoutS < 2 || o.SearchTimeoutS > 120 {
		return o, &ValidationError{"searchTimeoutS", "Give each indexer 2 to 120 seconds to answer."}
	}
	o.FlareSolverr.URL = strings.TrimRight(strings.TrimSpace(o.FlareSolverr.URL), "/")
	if o.FlareSolverr.URL != "" {
		u, err := url.Parse(o.FlareSolverr.URL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return o, &ValidationError{"flaresolverr.url", "Use FlareSolverr's full address, e.g. http://flaresolverr:8191."}
		}
	}
	if o.FlareSolverr.TimeoutS < 10 || o.FlareSolverr.TimeoutS > 300 {
		return o, &ValidationError{"flaresolverr.timeoutS", "Give FlareSolverr 10 to 300 seconds per challenge."}
	}
	if o.FlareSolverr.SessionMin < 1 || o.FlareSolverr.SessionMin > 1440 {
		return o, &ValidationError{"flaresolverr.sessionMin", "Keep a solved session for 1 to 1,440 minutes."}
	}
	if o.FlareSolverr.Slots == 0 {
		o.FlareSolverr.Slots = 1
	}
	if o.FlareSolverr.Slots < 1 || o.FlareSolverr.Slots > 8 {
		return o, &ValidationError{"flaresolverr.slots", "Send FlareSolverr 1 to 8 challenges at once (1 unless it runs several browsers)."}
	}
	if s.Settings == nil {
		return o, errors.New("settings aren't available")
	}
	if err := s.Settings.SaveJSON(ctx, OptionsKey, o); err != nil {
		return o, err
	}
	s.FlareSolverr.Forget()
	s.ping.mu.Lock()
	s.ping.p = FlarePing{}
	s.ping.mu.Unlock()
	s.Log.Info("indexer options saved", "search_timeout_s", o.SearchTimeoutS, "flaresolverr", o.FlareSolverr.URL != "")
	return o, nil
}

func (s *Service) searchTimeout(ctx context.Context) time.Duration {
	if s.Settings != nil {
		var o Options
		if err := s.Settings.LoadJSON(ctx, OptionsKey, &o); err == nil && o.SearchTimeoutS > 0 {
			return time.Duration(o.SearchTimeoutS) * time.Second
		}
	}
	if s.Timeout > 0 {
		return s.Timeout
	}
	return 20 * time.Second
}

func (s *Service) flareConfig(ctx context.Context) flaresolverr.Config {
	o := s.Options(ctx).FlareSolverr
	return flaresolverr.Config{URL: o.URL, Timeout: time.Duration(o.TimeoutS) * time.Second, SessionTTL: time.Duration(o.SessionMin) * time.Minute,
		Slots: o.Slots}
}

// FlareStatus is the FlareSolverr panel.
type FlareStatus struct {
	Configured bool               `json:"configured"`
	URL        string             `json:"url"`
	TimeoutS   int                `json:"timeoutS"`
	SessionMin int                `json:"sessionMin"`
	Slots      int                `json:"slots"`
	UsedBy     []string           `json:"usedBy"`
	Stats      flaresolverr.Stats `json:"stats"`
}

// FlareSolverrStatus reports the endpoint and its solve statistics.
func (s *Service) FlareSolverrStatus(ctx context.Context) (FlareStatus, error) {
	o := s.Options(ctx).FlareSolverr
	st := FlareStatus{Configured: o.URL != "", URL: o.URL, TimeoutS: o.TimeoutS, SessionMin: o.SessionMin, Slots: o.Slots, UsedBy: []string{},
		Stats: s.FlareSolverr.Stats()}
	rows, err := s.DB.Q.ListIndexers(ctx)
	if err != nil {
		return st, err
	}
	for _, r := range rows {
		if r.Flaresolverr != 0 {
			st.UsedBy = append(st.UsedBy, r.Name)
		}
	}
	return st, nil
}

// FlarePing is a quick look at whether FlareSolverr answers, for the Add
// indexer screen (item 62): a GET of its root, never a page to solve.
type FlarePing struct {
	State     string `json:"state"` // answering | not_answering | not_set_up
	URL       string `json:"url"`
	Version   string `json:"version,omitempty"`
	Cause     string `json:"cause,omitempty"` // why it isn't answering, in a few words
	CheckedAt int64  `json:"checkedAt"`
}

// Ping states.
const (
	PingAnswering    = "answering"
	PingNotAnswering = "not_answering"
	PingNotSetUp     = "not_set_up"
)

// PingTimeout is how long the ping waits; PingKeep is how long its answer
// is reused, so opening the screen again doesn't knock again.
const (
	PingTimeout = 3 * time.Second
	PingKeep    = 15 * time.Second
)

type pingCache struct {
	mu   sync.Mutex
	p    FlarePing
	wait time.Duration // PingTimeout unless a test shortens it
}

// engineEntry is the Service's Cardigann engine for an indexer, kept while
// its settings (stamp) are the same.
type engineEntry struct {
	stamp string
	eng   *cardigann.Engine
}

// PingFlareSolverr says whether FlareSolverr answers at its address, from
// a cheap request with a short timeout, kept for PingKeep.
func (s *Service) PingFlareSolverr(ctx context.Context) FlarePing {
	now := s.Clock.Now()
	addr := s.FlareSolverr.URL(ctx)
	if addr == "" {
		return FlarePing{State: PingNotSetUp, CheckedAt: now.UnixMilli()}
	}
	s.ping.mu.Lock()
	last := s.ping.p
	s.ping.mu.Unlock()
	if last.URL == addr && last.CheckedAt != 0 && now.Sub(time.UnixMilli(last.CheckedAt)) < PingKeep {
		return last
	}
	wait := PingTimeout
	if s.ping.wait > 0 {
		wait = s.ping.wait
	}
	cctx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	p := FlarePing{State: PingAnswering, URL: addr, CheckedAt: now.UnixMilli()}
	v, err := s.FlareSolverr.Ping(cctx)
	if ctx.Err() != nil {
		// The caller went away: not FlareSolverr's doing, and not kept.
		return FlarePing{State: PingNotAnswering, URL: addr, Cause: "not checked", CheckedAt: now.UnixMilli()}
	}
	if err != nil {
		p.State, p.Cause = PingNotAnswering, flaresolverr.Cause(err)
		if p.Cause == "no answer" {
			p.Cause = "no answer in " + secs(wait)
		}
	} else {
		p.Version = v
	}
	s.ping.mu.Lock()
	s.ping.p = p
	s.ping.mu.Unlock()
	return p
}

// FlareTest is the result of "Send a test challenge".
type FlareTest struct {
	OK      bool   `json:"ok"`
	Version string `json:"version"`
	Ms      int64  `json:"ms"`
	Solved  string `json:"solved"` // the site a challenge was solved for
	Message string `json:"message"`
}

// TestFlareSolverr checks FlareSolverr answers and, when an indexer uses
// it, solves that indexer's page as a test challenge.
func (s *Service) TestFlareSolverr(ctx context.Context) (FlareTest, error) {
	v, err := s.FlareSolverr.Ping(ctx)
	if err != nil {
		return FlareTest{Message: plain(err)}, err
	}
	res := FlareTest{OK: true, Version: v, Message: "FlareSolverr " + v + " is ready"}
	rows, _ := s.DB.Q.ListIndexers(ctx)
	for _, r := range rows {
		if r.Flaresolverr == 0 || r.Enabled == 0 {
			continue
		}
		took, err := s.FlareSolverr.Solve(ctx, strings.TrimRight(r.Url, "/")+"/")
		res.Ms, res.Solved = took.Milliseconds(), r.Name
		if err != nil {
			res.OK, res.Message = false, plain(err)
			return res, err
		}
		res.Message = fmt.Sprintf("Solved %s's page in %.1f s", r.Name, took.Seconds())
		return res, nil
	}
	return res, nil
}

// Definitions returns the loaded Cardigann definitions.
func (s *Service) Definitions() *cardigann.Library {
	s.defsMu.RLock()
	lib := s.defs
	s.defsMu.RUnlock()
	if lib != nil {
		return lib
	}
	return s.ReloadDefinitions()
}

// ReloadDefinitions reads the shipped definitions (BundledDir) and
// /config/definitions again. Without the shipped ones, the indexers that
// use a definition can't search: that's an error, in plain words, and each
// such indexer says so when it's asked to search (notLoadedWhy).
func (s *Service) ReloadDefinitions() *cardigann.Library {
	lib := cardigann.Load(s.BundledDir, s.DefinitionsDir)
	s.defsMu.Lock()
	s.defs = lib
	s.defsMu.Unlock()
	s.mu.Lock()
	s.engines = nil
	s.mu.Unlock()
	if lib.Missing != "" {
		s.Log.Error("the indexer definitions that come with StayArrwhile are missing", "folder", s.BundledDir, "problem", lib.Missing)
	}
	for _, p := range lib.Problems {
		if p.Problem != lib.Missing {
			s.Log.Warn("indexer definition not loaded", "file", p.File, "problem", p.Problem)
		}
	}
	return lib
}

// notLoadedWhy is why an indexer's definition may not be loaded: the
// shipped definitions are missing, or it was removed from the owner's folder.
func (s *Service) notLoadedWhy() string {
	if lib := s.Definitions(); lib.Missing != "" {
		return lib.Missing
	}
	return "was it removed from " + s.DefinitionsDir + "?"
}

// Fetch downloads a release for a grab with the indexer's own sign-in,
// FlareSolverr and limits: a .torrent/.nzb as data, or a magnet link.
func (s *Service) Fetch(ctx context.Context, indexerID int64, link string) (data []byte, name, magnet string, err error) {
	r, err := s.DB.Q.GetIndexer(ctx, indexerID)
	if err != nil {
		return nil, "", "", fmt.Errorf("the indexer that listed it is gone: %w", err)
	}
	if why := s.unavailable(ctx, r, "grab"); why != "" {
		return nil, "", "", errors.New(why)
	}
	start := time.Now()
	// A magnet needs no fetch, but it is a grab all the same: it counts
	// towards "grabs an hour" and the grab stats (item 132, R8-5).
	if strings.HasPrefix(strings.ToLower(link), "magnet:") {
		s.recordUnsent(context.WithoutCancel(ctx), r, "grab")
		return nil, "", link, nil
	}
	if r.Kind == "cardigann" {
		var e *cardigann.Engine
		if e, err = s.engine(ctx, r); err == nil {
			data, name, magnet, err = e.Download(ctx, link)
		}
	} else {
		data, name, magnet, err = s.fetchFile(ctx, r, link)
	}
	s.record(context.WithoutCancel(ctx), r, "grab", time.Since(start), err, 0)
	return data, name, magnet, err
}

func (s *Service) fetchFile(ctx context.Context, r dbgen.Indexer, link string) ([]byte, string, string, error) {
	if strings.HasPrefix(strings.ToLower(link), "magnet:") {
		return nil, "", link, nil
	}
	c := s.client(r.Flaresolverr != 0)
	var magnet string
	c.CheckRedirect = httpx.KeepSecretsHome(func(req *http.Request, via []*http.Request) error {
		if strings.HasPrefix(strings.ToLower(req.URL.String()), "magnet:") {
			magnet = req.URL.String()
			return http.ErrUseLastResponse
		}
		if len(via) > 5 {
			return errors.New("too many redirects")
		}
		return nil
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, link, nil)
	if err != nil {
		return nil, "", "", err
	}
	if r.Auth == "cookie" {
		if ck, _ := s.Secrets.Get(ctx, cookieRef(r.ID)); ck != "" {
			req.Header.Set("Cookie", ck)
		}
	}
	resp, err := httpx.Do(c, nil, "", req)
	if err != nil {
		if magnet != "" {
			return nil, "", magnet, nil
		}
		var ue *url.Error
		if errors.As(err, &ue) {
			return nil, "", "", ue.Err
		}
		return nil, "", "", err
	}
	defer func() { _ = resp.Body.Close() }()
	if loc := resp.Header.Get("Location"); strings.HasPrefix(strings.ToLower(loc), "magnet:") {
		return nil, "", loc, nil
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 20<<20))
	if err != nil {
		return nil, "", "", err
	}
	if err := notARelease(b); err != nil {
		return nil, "", "", err
	}
	name := path.Base(resp.Request.URL.Path)
	if cd := resp.Header.Get("Content-Disposition"); strings.Contains(cd, "filename=") {
		name = strings.Trim(strings.SplitN(cd, "filename=", 2)[1], `"; `)
	}
	return b, name, "", nil
}

var newznabError = regexp.MustCompile(`(?is)^\s*(?:<\?xml[^>]*>\s*)?<error\b[^>]*?\bcode="(\d+)"[^>]*?\bdescription="([^"]*)"`)

// notARelease says, in plain words, when what came back for a grab isn't a
// .torrent or an .nzb: a Newznab <error> (a download limit, a refused key)
// or a web page (a sign-in page once a cookie has expired). Both were
// handed to the download client as the release, which then called it
// damaged, and the grab counted as a success (field notes item 132, R8-4).
func notARelease(b []byte) error {
	head := b[:min(len(b), 2048)]
	if m := newznabError.FindSubmatch(head); m != nil {
		return fmt.Errorf("refused the download: %s (code %s)", html.UnescapeString(string(m[2])), m[1])
	}
	t := strings.ToLower(strings.TrimSpace(string(head)))
	if strings.HasPrefix(t, "<!doctype html") || strings.HasPrefix(t, "<html") {
		return errors.New("answered with a web page, not the release: its sign-in may have expired, so test it on the Indexers page")
	}
	if len(bytes.TrimSpace(b)) == 0 {
		return errors.New("answered with nothing, not the release")
	}
	return nil
}
