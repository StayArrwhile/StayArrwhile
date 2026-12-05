// Package coverart fetches album covers from the Cover Art Archive (one
// front image per MusicBrainz release group) and keeps them on disk, so
// the browser never talks to the archive (the page's CSP allows only
// 'self'). The archive has no hard rate limit but asks clients to be
// gentle: requests are spaced and few run at once.
package coverart

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/httpx"
)

// DefaultBaseURL is the Cover Art Archive.
const DefaultBaseURL = "https://coverartarchive.org"

// ErrNoCover means the archive has no front cover for the release group.
var ErrNoCover = errors.New("the Cover Art Archive has no front cover for this album")

// Sizes the UI asks for (pixels).
var Sizes = map[string]bool{"250": true, "500": true}

// Cache fetches and stores covers.
type Cache struct {
	Dir       string
	BaseURL   string
	HTTP      *http.Client
	Limiter   *httpx.Limiter
	UserAgent func() string

	mu       sync.Mutex
	inflight map[string]*flight
	// waiting, when set, hears that a fetch is waiting for another (tests).
	waiting func()
	sem     chan struct{}
}

// New returns a cache rooted at dir.
func New(dir, baseURL string) *Cache {
	if baseURL == "" {
		baseURL = DefaultBaseURL
	}
	return &Cache{Dir: dir, BaseURL: strings.TrimRight(baseURL, "/"), HTTP: httpx.NewClient(30*time.Second, false),
		Limiter: httpx.NewLimiter(5, 2), inflight: map[string]*flight{}, sem: make(chan struct{}, 3)}
}

func validMBID(s string) bool {
	if len(s) != 36 {
		return false
	}
	for i, r := range s {
		if i == 8 || i == 13 || i == 18 || i == 23 {
			if r != '-' {
				return false
			}
			continue
		}
		if !strings.ContainsRune("0123456789abcdef", r) {
			return false
		}
	}
	return true
}

// Cached returns the local file for a release group's cover, if present.
func (c *Cache) Cached(rgMBID, size string) (string, bool) {
	if !Sizes[size] || !validMBID(rgMBID) {
		return "", false
	}
	for _, ext := range []string{".jpg", ".png"} {
		p := filepath.Join(c.Dir, size, rgMBID+ext)
		if _, err := os.Stat(p); err == nil {
			return p, true
		}
	}
	return "", false
}

// Fetch makes sure the cover is on disk and returns its path. ErrNoCover
// means the archive has none.
func (c *Cache) Fetch(ctx context.Context, rgMBID, size string) (string, error) {
	if !Sizes[size] || !validMBID(rgMBID) {
		return "", fmt.Errorf("unknown cover size or id")
	}
	if p, ok := c.Cached(rgMBID, size); ok {
		return p, nil
	}
	key := size + "/" + rgMBID
	c.mu.Lock()
	if f, ok := c.inflight[key]; ok {
		c.mu.Unlock()
		if c.waiting != nil {
			c.waiting()
		}
		select {
		case <-f.done:
		case <-ctx.Done():
			return "", ctx.Err()
		}
		if p, ok := c.Cached(rgMBID, size); ok {
			return p, nil
		}
		// What the fetch it waited for met, not "no cover" whatever it was:
		// a 502 or a cancelled request was stored as no cover for good
		// (audit R4-9). A cancelled one is tried again, this time its own.
		if errors.Is(f.err, context.Canceled) || errors.Is(f.err, context.DeadlineExceeded) {
			return c.Fetch(ctx, rgMBID, size)
		}
		if f.err == nil {
			return "", ErrNoCover
		}
		return "", f.err
	}
	f := &flight{done: make(chan struct{})}
	c.inflight[key] = f
	c.mu.Unlock()
	var p string
	var err error
	defer func() {
		c.mu.Lock()
		delete(c.inflight, key)
		c.mu.Unlock()
		f.err = err
		close(f.done)
	}()
	select {
	case c.sem <- struct{}{}:
		defer func() { <-c.sem }()
	case <-ctx.Done():
		err = ctx.Err()
		return "", err
	}
	p, err = c.fetch(ctx, rgMBID, size)
	return p, err
}

// flight is a fetch in progress, and how it ended.
type flight struct {
	done chan struct{}
	err  error
}

func (c *Cache) fetch(ctx context.Context, rgMBID, size string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.BaseURL+"/release-group/"+rgMBID+"/front-"+size, nil)
	if err != nil {
		return "", err
	}
	if c.UserAgent != nil {
		req.Header.Set("User-Agent", c.UserAgent())
	}
	resp, err := httpx.Do(c.HTTP, c.Limiter, "coverart", req)
	if err != nil {
		var se *httpx.StatusError
		if errors.As(err, &se) && se.Code == http.StatusNotFound {
			return "", ErrNoCover
		}
		return "", fmt.Errorf("the Cover Art Archive: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	ext := ".jpg"
	if strings.Contains(resp.Header.Get("Content-Type"), "png") {
		ext = ".png"
	}
	dir := filepath.Join(c.Dir, size)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return "", fmt.Errorf("create cover cache: %w", err)
	}
	tmp, err := os.CreateTemp(dir, ".dl-*")
	if err != nil {
		return "", fmt.Errorf("write cover: %w", err)
	}
	_, err = io.Copy(tmp, io.LimitReader(resp.Body, 10<<20))
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		_ = os.Remove(tmp.Name())
		return "", fmt.Errorf("write cover: %w", err)
	}
	dst := filepath.Join(dir, rgMBID+ext)
	if err := os.Rename(tmp.Name(), dst); err != nil {
		return "", err
	}
	return dst, nil
}
