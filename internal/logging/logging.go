// Package logging builds the process logger: structured slog output to
// stdout, an in-memory ring buffer for the Logs screen, and a rolling file
// in /config/logs. Every sink sits behind the redactor, so secrets never
// reach any of them.
package logging

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
)

// Options configure New.
type Options struct {
	Level   slog.Level
	Format  string // json | text
	Stdout  io.Writer
	LogDir  string // "" disables the rolling file
	RingCap int
}

// Logging bundles the logger with the pieces other services need.
type Logging struct {
	Logger   *slog.Logger
	Ring     *Ring
	Redactor *Redactor
	Level    *slog.LevelVar
	closer   io.Closer
	file     *RollingFile
}

// Files lists the rolling log files that exist, oldest first.
func (l *Logging) Files() []string {
	if l.file == nil {
		return nil
	}
	var out []string
	for i := l.file.keep; i >= 1; i-- {
		p := fmt.Sprintf("%s.%d", l.file.path, i)
		if _, err := os.Stat(p); err == nil {
			out = append(out, p)
		}
	}
	if _, err := os.Stat(l.file.path); err == nil {
		out = append(out, l.file.path)
	}
	return out
}

// Close flushes and closes the rolling file.
func (l *Logging) Close() error {
	if l.closer == nil {
		return nil
	}
	return l.closer.Close()
}

// New builds the logger.
func New(o Options) (*Logging, error) {
	if o.Stdout == nil {
		o.Stdout = os.Stdout
	}
	if o.RingCap == 0 {
		o.RingCap = 10_000
	}
	lv := new(slog.LevelVar)
	lv.Set(o.Level)
	hopts := &slog.HandlerOptions{Level: lv}

	var handlers []slog.Handler
	if o.Format == "text" {
		handlers = append(handlers, slog.NewTextHandler(o.Stdout, hopts))
	} else {
		handlers = append(handlers, slog.NewJSONHandler(o.Stdout, hopts))
	}
	ring := NewRing(o.RingCap)
	handlers = append(handlers, NewRingHandler(ring, lv))

	var closer io.Closer
	var file *RollingFile
	if o.LogDir != "" {
		f, err := NewRollingFile(filepath.Join(o.LogDir, "stayarrwhile.log"), 10<<20, 5)
		if err != nil {
			return nil, err
		}
		closer, file = f, f
		handlers = append(handlers, slog.NewJSONHandler(f, hopts))
	}

	red := NewRedactor()
	h := NewRedactHandler(fanout(handlers), red)
	return &Logging{Logger: slog.New(h), Ring: ring, Redactor: red, Level: lv, closer: closer, file: file}, nil
}

type fanout []slog.Handler

func (f fanout) Enabled(ctx context.Context, l slog.Level) bool {
	for _, h := range f {
		if h.Enabled(ctx, l) {
			return true
		}
	}
	return false
}

func (f fanout) Handle(ctx context.Context, r slog.Record) error {
	var errs []error
	for _, h := range f {
		if h.Enabled(ctx, r.Level) {
			if err := h.Handle(ctx, r.Clone()); err != nil {
				errs = append(errs, err)
			}
		}
	}
	return errors.Join(errs...)
}

func (f fanout) WithAttrs(attrs []slog.Attr) slog.Handler {
	out := make(fanout, len(f))
	for i, h := range f {
		out[i] = h.WithAttrs(attrs)
	}
	return out
}

func (f fanout) WithGroup(name string) slog.Handler {
	out := make(fanout, len(f))
	for i, h := range f {
		out[i] = h.WithGroup(name)
	}
	return out
}

// RollingFile is an io.Writer that rotates by size, keeping `keep` old files
// (name.1 … name.N).
type RollingFile struct {
	mu   sync.Mutex
	path string
	max  int64
	keep int
	f    *os.File
	size int64
}

// NewRollingFile opens (or creates) path for appending.
func NewRollingFile(path string, maxBytes int64, keep int) (*RollingFile, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return nil, fmt.Errorf("create log dir: %w", err)
	}
	r := &RollingFile{path: path, max: maxBytes, keep: keep}
	if err := r.open(); err != nil {
		return nil, err
	}
	return r, nil
}

func (r *RollingFile) open() error {
	f, err := os.OpenFile(r.path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return fmt.Errorf("open log file: %w", err)
	}
	st, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return fmt.Errorf("stat log file: %w", err)
	}
	r.f, r.size = f, st.Size()
	return nil
}

func (r *RollingFile) rotate() error {
	if err := r.f.Close(); err != nil {
		return fmt.Errorf("close log file: %w", err)
	}
	for i := r.keep - 1; i >= 1; i-- {
		_ = os.Rename(fmt.Sprintf("%s.%d", r.path, i), fmt.Sprintf("%s.%d", r.path, i+1))
	}
	if err := os.Rename(r.path, r.path+".1"); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("rotate log file: %w", err)
	}
	return r.open()
}

// Write implements io.Writer.
func (r *RollingFile) Write(p []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.size+int64(len(p)) > r.max && r.size > 0 {
		if err := r.rotate(); err != nil {
			return 0, err
		}
	}
	n, err := r.f.Write(p)
	r.size += int64(n)
	return n, err
}

// Close closes the current file.
func (r *RollingFile) Close() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.f.Close()
}
