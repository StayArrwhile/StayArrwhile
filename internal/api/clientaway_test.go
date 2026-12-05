package api

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Field notes item 120: a request the browser cancelled (it left the
// page) was logged as an ERROR with a 500, though nothing failed. It's now
// "client went away", 499, at DEBUG; a real failure is still an ERROR.
func TestAClientThatWentAwayIsNotAnError(t *testing.T) {
	logs := &bytes.Buffer{}
	s := &Server{log: slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelInfo}))}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	r := httptest.NewRequest(http.MethodGet, "/api/v1/library/rows", nil).WithContext(ctx)
	w := httptest.NewRecorder()
	s.serverError(w, r, "build the library's rows", fmt.Errorf("count film states: %w", context.Canceled))
	if w.Code != statusClientWentAway || strings.Contains(logs.String(), "ERROR") {
		t.Fatalf("a cancelled request: %d, logged %q", w.Code, logs.String())
	}
	// The same error while the browser is still there is a real failure.
	r = httptest.NewRequest(http.MethodGet, "/api/v1/library/rows", nil)
	w = httptest.NewRecorder()
	s.serverError(w, r, "build the library's rows", errors.New("disk I/O error"))
	if w.Code != http.StatusInternalServerError || !strings.Contains(logs.String(), "ERROR") {
		t.Fatalf("a real failure: %d, logged %q", w.Code, logs.String())
	}
}
