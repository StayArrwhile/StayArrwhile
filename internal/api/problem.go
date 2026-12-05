package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	apigen "github.com/stayarrwhile/stayarrwhile/internal/api/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/auth"
	"github.com/stayarrwhile/stayarrwhile/internal/indexers"
	"github.com/stayarrwhile/stayarrwhile/internal/settings"
)

// writeJSON writes v with status.
func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// problem writes an application/problem+json error in plain words.
func problem(w http.ResponseWriter, status int, title, detail, fix string) {
	writeProblem(w, apigen.Problem{Status: status, Title: title, Detail: detail, Fix: strPtr(fix)})
}

func writeProblem(w http.ResponseWriter, p apigen.Problem) {
	if p.Fix != nil && *p.Fix == "" {
		p.Fix = nil
	}
	w.Header().Set("Content-Type", "application/problem+json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(p.Status)
	_ = json.NewEncoder(w).Encode(p)
}

func strPtr(s string) *string { return &s }

// fieldsProblem reports validation errors (422). With one field at fault,
// the message itself is the detail, so the banner says what is wrong even
// when the field is off screen (field notes item 8).
func fieldsProblem(w http.ResponseWriter, fields []apigen.FieldError) {
	p := apigen.Problem{
		Status: http.StatusUnprocessableEntity,
		Title:  "Some fields need attention",
		Detail: "A few values can't be saved as they are.",
		Fix:    strPtr("Correct the highlighted fields and try again."),
		Fields: &fields,
	}
	if len(fields) == 1 {
		p.Title, p.Detail, p.Fix = "One field needs attention", fields[0].Message, strPtr("Correct the highlighted field and try again.")
	}
	writeProblem(w, p)
}

// indexerTestProblem reports an indexer that didn't pass its test before
// saving (422). A known step goes with its name and fix in `step` (field
// notes item 62); any other failure reads as before, on the address field.
func indexerTestProblem(w http.ResponseWriter, te *indexers.TestError) {
	if te.Step == "" {
		fieldsProblem(w, []apigen.FieldError{{Field: "url", Message: te.Detail()}})
		return
	}
	step := apigen.ProblemStep(te.Step)
	writeProblem(w, apigen.Problem{Status: http.StatusUnprocessableEntity, Title: te.Title(), Detail: te.Detail(),
		Fix: strPtr(te.Fix()), Step: &step})
}

// decode reads a JSON body (max 1 MiB) into dst, writing a 400 on failure.
func decode(w http.ResponseWriter, r *http.Request, dst any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		problem(w, http.StatusBadRequest, "That request couldn't be read",
			"The body isn't the JSON this endpoint expects: "+err.Error(),
			"If you're calling the API directly, compare your request with openapi.yaml.")
		return false
	}
	return true
}

// serverError logs err with context and writes a generic 500.
func (s *Server) serverError(w http.ResponseWriter, r *http.Request, what string, err error) {
	// The browser left (a page closed or moved on) and the work stopped:
	// nothing failed. It was logged as an ERROR with a 500 (field notes
	// item 120); it's "client went away", 499 (nginx's word), at DEBUG.
	if r.Context().Err() != nil && errors.Is(err, context.Canceled) {
		s.log.Debug("client went away", "while", what, "method", r.Method, "path", r.URL.Path)
		w.WriteHeader(statusClientWentAway)
		return
	}
	s.log.Error(what, "err", err, "method", r.Method, "path", r.URL.Path)
	problem(w, http.StatusInternalServerError, "Something went wrong",
		"StayArrwhile couldn't "+what+".",
		"Try again. If it keeps happening, the logs at /config/logs have the details.")
}

// errorFor maps known domain errors to responses; returns false if unknown.
func errorFor(w http.ResponseWriter, err error, clockLoc *time.Location) bool {
	var av *auth.ValidationError
	if errors.As(err, &av) {
		fields := make([]apigen.FieldError, len(av.Fields))
		for i, f := range av.Fields {
			fields[i] = apigen.FieldError{Field: f.Field, Message: f.Message}
		}
		fieldsProblem(w, fields)
		return true
	}
	var sv *settings.ValidationError
	if errors.As(err, &sv) {
		fields := make([]apigen.FieldError, len(sv.Fields))
		for i, f := range sv.Fields {
			fields[i] = apigen.FieldError{Field: f.Field, Message: f.Message}
		}
		fieldsProblem(w, fields)
		return true
	}
	var le *auth.LockedError
	if errors.As(err, &le) {
		until := le.Until.In(clockLoc).Format("15:04")
		detail := "Too many failed sign-ins for this account."
		if le.ByIP {
			detail = "Too many failed sign-ins from this device."
		}
		retry := le.Until.UnixMilli()
		writeProblem(w, apigen.Problem{
			Status: http.StatusLocked, Title: "Sign-in locked", Detail: detail,
			Fix:     strPtr("Wait until " + until + " and try again."),
			RetryAt: &retry,
		})
		return true
	}
	switch {
	case errors.Is(err, auth.ErrInvalidCredentials):
		problem(w, http.StatusUnauthorized, "Sign-in failed", "That username and password don't match.",
			"Check the username and password. After 10 failed tries, sign-in pauses for 15 minutes.")
		return true
	case errors.Is(err, auth.ErrOwnerExists):
		problem(w, http.StatusConflict, "Setup is already done", "An owner account already exists on this install.",
			"Sign in with the owner account instead.")
		return true
	}
	return false
}

// statusClientWentAway is the status logged for a request whose browser
// left before it finished (nginx's 499, "client closed request").
const statusClientWentAway = 499
