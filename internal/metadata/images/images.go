// Package images is the local artwork cache. Posters and backdrops are
// fetched once from TMDB at the size the UI needs and served from disk, so
// the browser never talks to TMDB (the page's CSP allows only 'self').
package images

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"sync"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/httpx"
)

// Sizes TMDB serves; the UI asks for one of these.
var Sizes = map[string]bool{"w92": true, "w154": true, "w185": true, "w342": true, "w500": true, "w780": true, "w1280": true, "original": true}

var validName = regexp.MustCompile(`^[A-Za-z0-9_-]{1,80}\.(jpg|jpeg|png|webp)$`)

// ErrBadRequest means the size or name isn't one we serve.
var ErrBadRequest = errors.New("unknown image size or name")

// Cache fetches and stores images.
type Cache struct {
	Dir     string
	BaseURL string // e.g. https://image.tmdb.org/t/p
	HTTP    *http.Client
	Limiter *httpx.Limiter

	mu       sync.Mutex
	inflight map[string]*sync.WaitGroup
}

// New returns a cache rooted at dir.
func New(dir, baseURL string) *Cache {
	return &Cache{Dir: dir, BaseURL: baseURL, HTTP: httpx.NewClient(30*time.Second, false), Limiter: httpx.NewLimiter(20, 10), inflight: map[string]*sync.WaitGroup{}}
}

// Path returns the local file for size/name, fetching it if needed.
func (c *Cache) Path(ctx context.Context, size, name string) (string, error) {
	if !Sizes[size] || !validName.MatchString(name) {
		return "", ErrBadRequest
	}
	dst := filepath.Join(c.Dir, size, name)
	if _, err := os.Stat(dst); err == nil {
		now := time.Now()
		_ = os.Chtimes(dst, now, now) // LRU touch
		return dst, nil
	}
	c.mu.Lock()
	if wg, ok := c.inflight[dst]; ok {
		c.mu.Unlock()
		wg.Wait()
		if _, err := os.Stat(dst); err == nil {
			return dst, nil
		}
		return "", fmt.Errorf("artwork %s/%s couldn't be fetched", size, name)
	}
	wg := &sync.WaitGroup{}
	wg.Add(1)
	c.inflight[dst] = wg
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		delete(c.inflight, dst)
		c.mu.Unlock()
		wg.Done()
	}()
	if err := c.fetch(ctx, size, name, dst); err != nil {
		return "", err
	}
	return dst, nil
}

func (c *Cache) fetch(ctx context.Context, size, name, dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o750); err != nil {
		return fmt.Errorf("create artwork cache: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.BaseURL+"/"+size+"/"+name, nil)
	if err != nil {
		return err
	}
	resp, err := httpx.Do(c.HTTP, c.Limiter, "tmdb-images", req)
	if err != nil {
		return fmt.Errorf("fetch artwork: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	tmp, err := os.CreateTemp(filepath.Dir(dst), ".dl-*")
	if err != nil {
		return fmt.Errorf("write artwork: %w", err)
	}
	_, err = io.Copy(tmp, io.LimitReader(resp.Body, 20<<20))
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		_ = os.Remove(tmp.Name())
		return fmt.Errorf("write artwork: %w", err)
	}
	return os.Rename(tmp.Name(), dst)
}

// Prune deletes the least recently used files until the cache is under
// maxBytes. It returns how many files it removed.
func (c *Cache) Prune(maxBytes int64) (int, error) {
	type f struct {
		path string
		size int64
		at   time.Time
	}
	var files []f
	var total int64
	err := filepath.WalkDir(c.Dir, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return nil
			}
			return err
		}
		if d.IsDir() {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil //nolint:nilerr // vanished mid-walk
		}
		files = append(files, f{p, info.Size(), info.ModTime()})
		total += info.Size()
		return nil
	})
	if err != nil {
		return 0, fmt.Errorf("scan artwork cache: %w", err)
	}
	sort.Slice(files, func(i, j int) bool { return files[i].at.Before(files[j].at) })
	removed := 0
	for _, x := range files {
		if total <= maxBytes {
			break
		}
		if os.Remove(x.path) == nil {
			total -= x.size
			removed++
		}
	}
	return removed, nil
}
