// Package update checks a releases address for a newer StayArrwhile
// (phase 9). The check is opt-in: it is off, with no address, until the
// owner turns it on in Settings · General and gives one. It only reads and
// reports; StayArrwhile never downloads or installs anything itself, and
// in Docker the owner updates by pulling a new image.
package update

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/httpx"
)

// Result is the latest check, as the System screen shows it.
type Result struct {
	Enabled   bool   `json:"enabled"`
	Current   string `json:"current"`
	Latest    string `json:"latest,omitempty"`
	Newer     bool   `json:"newer"`
	URL       string `json:"url,omitempty"`   // the release's page
	Notes     string `json:"notes,omitempty"` // first lines of the release notes
	Published int64  `json:"published,omitempty"`
	CheckedAt int64  `json:"checkedAt,omitempty"`
	Problem   string `json:"problem,omitempty"`
}

// Checker fetches the releases address.
type Checker struct {
	Version string
	HTTP    *http.Client
	Now     func() time.Time

	mu   sync.Mutex
	last Result
}

// New returns a checker for the running version.
func New(version string, now func() time.Time) *Checker {
	return &Checker{Version: version, HTTP: httpx.NewClient(15*time.Second, true), Now: now}
}

// Last is the most recent result (Enabled false when never checked).
func (c *Checker) Last() Result {
	c.mu.Lock()
	defer c.mu.Unlock()
	r := c.last
	r.Current = c.Version
	return r
}

// Restore takes back the last result kept from before a restart (field
// notes item 100), so System doesn't say "not checked yet" for up to a day
// after every restart or upgrade. Whether the latest is newer is worked out
// again for the version now running. A result that was never checked, or
// one from a newer check already made, is left as it is.
func (c *Checker) Restore(r Result) {
	if !r.Enabled || r.CheckedAt == 0 {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.last.CheckedAt >= r.CheckedAt {
		return
	}
	r.Current = c.Version
	if r.Latest != "" && r.Problem == "" {
		r.Newer = Newer(r.Latest, c.Version)
	}
	c.last = r
}

// Off records that the check is off (nothing is fetched).
func (c *Checker) Off() Result {
	c.mu.Lock()
	c.last = Result{Current: c.Version}
	c.mu.Unlock()
	return c.Last()
}

// release accepts GitHub's "latest release" shape and a plain one.
type release struct {
	TagName     string `json:"tag_name"`
	HTMLURL     string `json:"html_url"`
	Body        string `json:"body"`
	PublishedAt string `json:"published_at"`
	Version     string `json:"version"`
	URL         string `json:"url"`
	Notes       string `json:"notes"`
	Draft       bool   `json:"draft"`
	Prerelease  bool   `json:"prerelease"`
}

// Check fetches url (one GET) and compares the latest release with the
// running version.
func (c *Checker) Check(ctx context.Context, url string) Result {
	r := Result{Enabled: true, Current: c.Version, CheckedAt: c.Now().UnixMilli()}
	rel, err := c.fetch(ctx, url)
	if err != nil {
		r.Problem = err.Error()
	} else {
		r.Latest = strings.TrimSpace(firstNonEmpty(rel.TagName, rel.Version))
		r.URL = firstNonEmpty(rel.HTMLURL, rel.URL)
		r.Notes = firstLines(firstNonEmpty(rel.Body, rel.Notes), 6, 600)
		if t, err := time.Parse(time.RFC3339, rel.PublishedAt); err == nil {
			r.Published = t.UnixMilli()
		}
		if r.Latest == "" {
			r.Problem = "The releases address answered, but without a version."
		} else {
			r.Newer = Newer(r.Latest, c.Version)
		}
	}
	c.mu.Lock()
	c.last = r
	c.mu.Unlock()
	return r
}

func (c *Checker) fetch(ctx context.Context, url string) (release, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return release{}, fmt.Errorf("the releases address isn't usable: %w", err)
	}
	req.Header.Set("Accept", "application/json")
	resp, err := httpx.Do(c.HTTP, nil, "", req)
	if err != nil {
		return release{}, fmt.Errorf("couldn't reach the releases address: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	var rel release
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return release{}, fmt.Errorf("couldn't read the releases address: %w", err)
	}
	// A list of releases: take the first published, non-draft one.
	if t := strings.TrimSpace(string(body)); strings.HasPrefix(t, "[") {
		var list []release
		if err := json.Unmarshal(body, &list); err != nil {
			return release{}, errors.New("the releases address didn't answer with release information")
		}
		for _, x := range list {
			if !x.Draft && !x.Prerelease {
				return x, nil
			}
		}
		return release{}, errors.New("the releases address lists no published release")
	}
	if err := json.Unmarshal(body, &rel); err != nil {
		return release{}, errors.New("the releases address didn't answer with release information")
	}
	return rel, nil
}

// Newer reports whether latest is a later version than current. Versions
// are compared as numbers (v1.10.0 > v1.9.2); a pre-release (1.1.0-rc.1)
// is older than its release, and a build after a tag (v0.1.0-3-g1a2b3c4,
// v0.1.0-dirty) counts as that tag. A development build ("dev", a commit hash) is
// never told to update.
func Newer(latest, current string) bool {
	l, lok := parse(latest)
	c, cok := parse(current)
	if !lok || !cok {
		return false
	}
	for i := 0; i < 3; i++ {
		if l.n[i] != c.n[i] {
			return l.n[i] > c.n[i]
		}
	}
	switch {
	case l.pre == c.pre:
		return false
	case l.pre == "":
		return true // 1.1.0 > 1.1.0-rc.1
	case c.pre == "":
		return false
	}
	return l.pre > c.pre
}

type ver struct {
	n   [3]int
	pre string
}

// describeSuffix is what `git describe --tags --dirty` adds to a build
// made after a tag (v0.1.0-3-g1a2b3c4, v0.1.0-dirty). Such a build is at or
// after that tag, not a pre-release of it, so the suffix is dropped before
// comparing.
var describeSuffix = regexp.MustCompile(`(-\d+-g[0-9a-f]{4,40})?(-dirty)?$`)

func parse(s string) (ver, bool) {
	s = strings.TrimPrefix(strings.TrimSpace(s), "v")
	s = describeSuffix.ReplaceAllString(s, "")
	s, _, _ = strings.Cut(s, "+")
	core, pre, _ := strings.Cut(s, "-")
	parts := strings.Split(core, ".")
	if len(parts) == 0 || len(parts) > 3 {
		return ver{}, false
	}
	var v ver
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return ver{}, false
		}
		v.n[i] = n
	}
	v.pre = pre
	return v, true
}

func firstNonEmpty(xs ...string) string {
	for _, x := range xs {
		if strings.TrimSpace(x) != "" {
			return x
		}
	}
	return ""
}

func firstLines(s string, n, maxChars int) string {
	lines := strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n")
	if len(lines) > n {
		lines = lines[:n]
	}
	out := strings.TrimSpace(strings.Join(lines, "\n"))
	if len(out) > maxChars {
		out = strings.TrimSpace(out[:maxChars]) + "…"
	}
	return out
}
