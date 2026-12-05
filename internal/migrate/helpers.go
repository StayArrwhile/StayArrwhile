package migrate

import (
	"errors"
	"path"
	"strings"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/library"
)

// Small helpers for the import (moved from run.go unchanged).

func b2i(b bool) int64 {
	if b {
		return 1
	}
	return 0
}

func clamp(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func contains(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

// day turns an *arr timestamp into YYYY-MM-DD ("" if empty).
func day(s string) string {
	if len(s) >= 10 {
		if _, err := time.Parse("2006-01-02", s[:10]); err == nil {
			return s[:10]
		}
	}
	return ""
}

func parseTime(s string) int64 {
	if s == "" {
		return 0
	}
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02T15:04:05"} {
		if t, err := time.Parse(layout, s); err == nil && t.Year() > 1900 {
			return t.UnixMilli()
		}
	}
	return 0
}

// tmdbPath extracts "/abc.jpg" from https://image.tmdb.org/t/p/original/abc.jpg.
func tmdbPath(remote string) string {
	if i := strings.Index(remote, "image.tmdb.org/t/p/"); i >= 0 {
		rest := remote[i+len("image.tmdb.org/t/p/"):]
		if j := strings.IndexByte(rest, '/'); j >= 0 {
			return path.Clean(rest[j:])
		}
	}
	return ""
}

func isUnique(err error) bool { return err != nil && strings.Contains(err.Error(), "UNIQUE") }

// plainErr returns a user-facing message for err.
func plainErr(err error) string {
	var p *library.Problem
	if errors.As(err, &p) {
		return p.Detail
	}
	return err.Error()
}
