package logging

import (
	"context"
	"log/slog"
	"runtime"
	"strings"
	"sync"
	"time"
)

// Entry is one log line kept in memory for the Logs screen.
type Entry struct {
	Seq     uint64            `json:"seq"`
	Time    time.Time         `json:"time"`
	Level   string            `json:"level"`
	Message string            `json:"message"`
	Source  string            `json:"source,omitempty"` // the package that logged it, e.g. "indexers"
	Attrs   map[string]string `json:"attrs,omitempty"`
}

// Ring keeps the last N log entries.
type Ring struct {
	mu   sync.Mutex
	buf  []Entry
	next int
	full bool
	seq  uint64
}

// Cap is how many entries the ring keeps.
func (r *Ring) Cap() int { return len(r.buf) }

// Len is how many entries the ring holds now (Cap once it has wrapped).
func (r *Ring) Len() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.full {
		return len(r.buf)
	}
	return r.next
}

// NewRing returns a ring buffer holding size entries.
func NewRing(size int) *Ring { return &Ring{buf: make([]Entry, size)} }

func (r *Ring) add(e Entry) {
	r.mu.Lock()
	r.seq++
	e.Seq = r.seq
	r.buf[r.next] = e
	r.next = (r.next + 1) % len(r.buf)
	if r.next == 0 {
		r.full = true
	}
	r.mu.Unlock()
}

// Entries returns up to limit entries at or above minLevel, newest last.
func (r *Ring) Entries(minLevel slog.Level, limit int) []Entry {
	r.mu.Lock()
	defer r.mu.Unlock()
	n := r.next
	if r.full {
		n = len(r.buf)
	}
	out := make([]Entry, 0, min(n, limit))
	for i := 0; i < n && len(out) < limit; i++ {
		idx := (r.next - 1 - i + len(r.buf)) % len(r.buf)
		e := r.buf[idx]
		var lvl slog.Level
		_ = lvl.UnmarshalText([]byte(e.Level))
		if lvl >= minLevel {
			out = append(out, e)
		}
	}
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out
}

// ringHandler is a slog.Handler that writes into a Ring.
type ringHandler struct {
	ring   *Ring
	level  slog.Leveler
	attrs  []slog.Attr
	groups []string
}

// NewRingHandler returns a handler that records into ring.
func NewRingHandler(ring *Ring, level slog.Leveler) slog.Handler {
	return &ringHandler{ring: ring, level: level}
}

func (h *ringHandler) Enabled(_ context.Context, l slog.Level) bool { return l >= h.level.Level() }

func (h *ringHandler) Handle(_ context.Context, rec slog.Record) error {
	attrs := map[string]string{}
	prefix := strings.Join(h.groups, ".")
	add := func(a slog.Attr) {
		flatten(attrs, prefix, a)
	}
	for _, a := range h.attrs {
		add(a)
	}
	rec.Attrs(func(a slog.Attr) bool { add(a); return true })
	if len(attrs) == 0 {
		attrs = nil
	}
	h.ring.add(Entry{Time: rec.Time, Level: rec.Level.String(), Message: rec.Message, Source: sourceOf(rec.PC), Attrs: attrs})
	return nil
}

var sources sync.Map // pc → package name

// sourceOf names the package a log call came from ("indexers", "api"…).
func sourceOf(pc uintptr) string {
	if pc == 0 {
		return ""
	}
	if v, ok := sources.Load(pc); ok {
		return v.(string) //nolint:forcetypeassert // only strings are stored
	}
	name := ""
	if fn := runtime.FuncForPC(pc); fn != nil {
		// github.com/stayarrwhile/stayarrwhile/internal/indexers.(*Service).record
		full := fn.Name()
		if i := strings.LastIndex(full, "/"); i >= 0 {
			full = full[i+1:]
		}
		if i := strings.Index(full, "."); i >= 0 {
			full = full[:i]
		}
		name = full
	}
	sources.Store(pc, name)
	return name
}

// Query returns the newest entries first: at exactly level (empty for every
// level kept), whose message, source or attributes contain q (any case), up
// to limit. Counts has the number kept at each level.
func (r *Ring) Query(level, q string, limit int) (out []Entry, matched int, counts map[string]int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	n := r.next
	if r.full {
		n = len(r.buf)
	}
	counts = map[string]int{}
	q = strings.ToLower(strings.TrimSpace(q))
	level = strings.ToUpper(level)
	for i := 0; i < n; i++ {
		e := r.buf[(r.next-1-i+len(r.buf))%len(r.buf)]
		counts[e.Level]++
		if level != "" && e.Level != level {
			continue
		}
		if q != "" && !entryHas(e, q) {
			continue
		}
		matched++
		if len(out) < limit {
			out = append(out, e)
		}
	}
	return out, matched, counts
}

func entryHas(e Entry, q string) bool {
	if strings.Contains(strings.ToLower(e.Message), q) || strings.Contains(strings.ToLower(e.Source), q) {
		return true
	}
	for k, v := range e.Attrs {
		if strings.Contains(strings.ToLower(k+"="+v), q) {
			return true
		}
	}
	return false
}

func flatten(dst map[string]string, prefix string, a slog.Attr) {
	key := a.Key
	if prefix != "" {
		key = prefix + "." + key
	}
	v := a.Value.Resolve()
	if v.Kind() == slog.KindGroup {
		for _, ga := range v.Group() {
			flatten(dst, key, ga)
		}
		return
	}
	dst[key] = v.String()
}

func (h *ringHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	c := *h
	c.attrs = append(append([]slog.Attr{}, h.attrs...), attrs...)
	return &c
}

func (h *ringHandler) WithGroup(name string) slog.Handler {
	c := *h
	c.groups = append(append([]string{}, h.groups...), name)
	return &c
}
