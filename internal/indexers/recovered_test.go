package indexers

import (
	"io"
	"log/slog"
	"strings"
	"testing"
)

// Field notes item 132, R8-1: a panic reading one indexer's answer, in the
// search's fan-out, exited the whole app. It's now that indexer's error.
func TestAPanicReadingAnAnswerIsThatIndexersError(t *testing.T) {
	s := &Service{Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	err := s.recovered("Breakwater", func() error {
		var rows []int
		_ = rows[3] // index out of range
		return nil
	})
	if err == nil || !strings.Contains(err.Error(), "couldn't be read") {
		t.Fatalf("err = %v", err)
	}
	if err := s.recovered("Breakwater", func() error { return nil }); err != nil {
		t.Fatalf("no panic: %v", err)
	}
}
