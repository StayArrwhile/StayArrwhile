package logging

import (
	"context"
	"fmt"
	"log/slog"
	"regexp"
	"strings"
	"sync"
)

// Mask returns the display form of a secret: "••••" plus its last four
// characters (or just "••••" for short values).
func Mask(secret string) string {
	if len(secret) <= 8 {
		return "••••"
	}
	return "••••" + secret[len(secret)-4:]
}

// sensitiveKey matches attribute keys whose values must never be logged.
var sensitiveKey = regexp.MustCompile(`(?i)(pass(word)?|secret|token|api[_-]?key|apikey|authorization|cookie|session|credential|private[_-]?key)`)

// inlineSecret matches secrets embedded in free text: query parameters,
// headers and "key=value" pairs.
var inlineSecret = regexp.MustCompile(`(?i)((?:api[_-]?key|apikey|token|password|passwd|secret|x-api-key|x-plex-token)["']?\s*[=:]\s*["']?)([^&\s"',;]+)|(\b(?:bearer|basic)\s+)([A-Za-z0-9._~+/=-]+)`)

// Redactor scrubs secrets from log records. Known secret values are
// registered at runtime by the secrets store so they are caught even when
// they appear under an innocent key or inside an error message.
type Redactor struct {
	mu     sync.RWMutex
	values map[string]struct{}
}

// NewRedactor returns an empty redactor.
func NewRedactor() *Redactor { return &Redactor{values: map[string]struct{}{}} }

// Register adds a secret value to scrub. Very short values are ignored to
// avoid mangling ordinary words.
func (r *Redactor) Register(secret string) {
	if len(secret) < 6 {
		return
	}
	r.mu.Lock()
	r.values[secret] = struct{}{}
	r.mu.Unlock()
}

// Forget removes a previously registered value (e.g. a regenerated key).
func (r *Redactor) Forget(secret string) {
	r.mu.Lock()
	delete(r.values, secret)
	r.mu.Unlock()
}

// Scrub replaces secrets inside s.
func (r *Redactor) Scrub(s string) string {
	r.mu.RLock()
	for v := range r.values {
		if strings.Contains(s, v) {
			s = strings.ReplaceAll(s, v, Mask(v))
		}
	}
	r.mu.RUnlock()
	return inlineSecret.ReplaceAllStringFunc(s, func(m string) string {
		sub := inlineSecret.FindStringSubmatch(m)
		if sub[1] != "" {
			if strings.HasPrefix(sub[2], "••••") {
				return m
			}
			return sub[1] + Mask(sub[2])
		}
		return sub[3] + Mask(sub[4])
	})
}

func (r *Redactor) attr(a slog.Attr) slog.Attr {
	a.Value = a.Value.Resolve()
	if a.Value.Kind() == slog.KindGroup {
		attrs := a.Value.Group()
		out := make([]slog.Attr, len(attrs))
		for i, ga := range attrs {
			out[i] = r.attr(ga)
		}
		return slog.Attr{Key: a.Key, Value: slog.GroupValue(out...)}
	}
	if sensitiveKey.MatchString(a.Key) {
		s := a.Value.String()
		if s == "" {
			return a
		}
		return slog.String(a.Key, Mask(s))
	}
	switch a.Value.Kind() {
	case slog.KindString:
		return slog.String(a.Key, r.Scrub(a.Value.String()))
	case slog.KindAny:
		v := a.Value.Any()
		if err, ok := v.(error); ok {
			return slog.String(a.Key, r.Scrub(err.Error()))
		}
		s := fmt.Sprint(v)
		if scrubbed := r.Scrub(s); scrubbed != s {
			return slog.String(a.Key, scrubbed)
		}
	}
	return a
}

// redactHandler wraps another handler and scrubs every record before it
// reaches any sink.
type redactHandler struct {
	next slog.Handler
	r    *Redactor
}

// NewRedactHandler wraps next so that every message and attribute is
// scrubbed by r.
func NewRedactHandler(next slog.Handler, r *Redactor) slog.Handler {
	return &redactHandler{next: next, r: r}
}

func (h *redactHandler) Enabled(ctx context.Context, l slog.Level) bool {
	return h.next.Enabled(ctx, l)
}

func (h *redactHandler) Handle(ctx context.Context, rec slog.Record) error {
	out := slog.NewRecord(rec.Time, rec.Level, h.r.Scrub(rec.Message), rec.PC)
	rec.Attrs(func(a slog.Attr) bool {
		out.AddAttrs(h.r.attr(a))
		return true
	})
	return h.next.Handle(ctx, out)
}

func (h *redactHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	clean := make([]slog.Attr, len(attrs))
	for i, a := range attrs {
		clean[i] = h.r.attr(a)
	}
	return &redactHandler{next: h.next.WithAttrs(clean), r: h.r}
}

func (h *redactHandler) WithGroup(name string) slog.Handler {
	return &redactHandler{next: h.next.WithGroup(name), r: h.r}
}
