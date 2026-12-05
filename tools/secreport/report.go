package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Check is one scanner's run, or one of the release's own checks (checks*.json).
type Check struct {
	Tool     string    `json:"tool"`
	Title    string    `json:"title"`
	Ran      bool      `json:"ran"`
	Err      string    `json:"error,omitempty"`
	Findings []Finding `json:"findings"`
	// An extra check (SBOM, signatures …) passes or fails as a whole.
	Extra   bool   `json:"extra,omitempty"`
	ExtraOK bool   `json:"extraOk,omitempty"`
	Detail  string `json:"detail,omitempty"`
}

// OK reports whether the check ran and left nothing open.
func (c Check) OK() bool {
	if !c.Ran || c.Err != "" {
		return false
	}
	if c.Extra {
		return c.ExtraOK
	}
	for _, f := range c.Findings {
		if f.Open() {
			return false
		}
	}
	return true
}

func (c Check) count(pred func(Finding) bool) int {
	n := 0
	for _, f := range c.Findings {
		if pred(f) {
			n++
		}
	}
	return n
}

// Result is the whole report.
type Result struct {
	Checks      []Check  `json:"checks"`
	Stale       []Entry  `json:"staleAllowlistEntries,omitempty"`
	AllowErrors []string `json:"allowlistErrors,omitempty"`
}

// Passed reports whether the release may go ahead.
func (r Result) Passed() bool {
	if len(r.AllowErrors) > 0 {
		return false
	}
	for _, c := range r.Checks {
		if !c.OK() {
			return false
		}
	}
	return true
}

func (r Result) open() int {
	n := 0
	for _, c := range r.Checks {
		n += c.count(Finding.Open)
	}
	return n
}

func (r Result) allowed() int {
	n := 0
	for _, c := range r.Checks {
		n += c.count(func(f Finding) bool { return f.Allowed != nil })
	}
	return n
}

// Summary is the one line for the release notes.
func (r Result) Summary() string {
	parts := []string{fmt.Sprintf("%d open findings", r.open())}
	if a := r.allowed(); a > 0 {
		parts = append(parts, fmt.Sprintf("%d allowlisted", a))
	}
	failed, notRun := 0, 0
	for _, c := range r.Checks {
		switch {
		case !c.Ran:
			notRun++
		case !c.OK():
			failed++
		}
	}
	parts = append(parts, fmt.Sprintf("%d of %d checks passed", len(r.Checks)-failed-notRun, len(r.Checks)))
	if notRun > 0 {
		parts = append(parts, fmt.Sprintf("%d not run", notRun))
	}
	mark := "● passed"
	if !r.Passed() {
		mark = "✕ failed"
	}
	return mark + ": " + strings.Join(parts, " · ")
}

// evaluate reads <tool>.json for every scanner in dir (and checks*.json),
// applies the allowlist, and lists `required` tools that left no output as
// not run.
func evaluate(dir string, allow []Entry, today time.Time, required []string) (Result, error) {
	var res Result
	var all []Finding
	present := map[string]bool{}
	for _, t := range tools {
		data, err := os.ReadFile(filepath.Join(dir, t.name+".json")) //nolint:gosec // a folder the caller names
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return res, err
		}
		present[t.name] = true
		c := Check{Tool: t.name, Title: t.title, Ran: true}
		if found, err := parse(t.name, data); err != nil {
			c.Err = err.Error()
		} else {
			c.Findings = found
		}
		res.Checks = append(res.Checks, c)
	}
	for _, name := range required {
		if present[name] {
			continue
		}
		title := name
		for _, t := range tools {
			if t.name == name {
				title = t.title
			}
		}
		res.Checks = append(res.Checks, Check{Tool: name, Title: title})
	}
	// The release's own checks: checks.json, checks-web.json … (each step writes its own).
	extraFiles, err := filepath.Glob(filepath.Join(dir, "checks*.json"))
	if err != nil {
		return res, err
	}
	for _, file := range extraFiles {
		data, err := os.ReadFile(file) //nolint:gosec // a folder the caller names
		if err != nil {
			return res, err
		}
		var extra []struct {
			Name   string `json:"name"`
			OK     bool   `json:"ok"`
			Detail string `json:"detail"`
		}
		if err := json.Unmarshal(data, &extra); err != nil {
			res.Checks = append(res.Checks, Check{Tool: filepath.Base(file), Title: "The release's own checks", Ran: true, Err: err.Error()})
		}
		for _, e := range extra {
			res.Checks = append(res.Checks, Check{Tool: e.Name, Title: e.Name, Ran: true, Extra: true, ExtraOK: e.OK, Detail: e.Detail})
		}
	}
	for i := range res.Checks {
		all = append(all, res.Checks[i].Findings...)
	}
	// An entry is stale only if its tool ran here and found nothing it covers.
	ran := map[string]bool{}
	for _, c := range res.Checks {
		if c.Ran {
			ran[c.Tool] = true
		}
	}
	for _, e := range apply(all, allow, today) {
		if ran[e.Tool] {
			res.Stale = append(res.Stale, e)
		}
	}
	// apply marked the copies: put them back.
	k := 0
	for i := range res.Checks {
		for j := range res.Checks[i].Findings {
			res.Checks[i].Findings[j] = all[k]
			k++
		}
	}
	return res, nil
}

// Meta says which release the report is for.
type Meta struct {
	Version string
	Commit  string
	Date    time.Time
}

// Markdown is the report the release notes link to.
func (r Result) Markdown(m Meta) string {
	var b strings.Builder
	w := func(format string, a ...any) { fmt.Fprintf(&b, format, a...) }
	w("# StayArrwhile %s · security report\n\n", m.Version)
	commit := m.Commit
	if len(commit) > 12 {
		commit = commit[:12]
	}
	if commit != "" {
		w("Commit %s · checked %s · field notes F27\n\n", commit, m.Date.Format("2 January 2006"))
	}
	w("**%s**\n\n", r.Summary())
	w("A finding fails the release unless `deploy/security/allowlist.yaml` lists it with a reason and an expiry date. Below the failing level, findings are notes.\n\n")
	w("| Check | Result | Open | Allowlisted | Notes |\n|---|---|---|---|---|\n")
	for _, c := range r.Checks {
		status := "● passed"
		switch {
		case !c.Ran:
			status = "○ not run"
		case !c.OK():
			status = "✕ failed"
		}
		if c.Extra {
			w("| %s | %s | | | %s |\n", cell(c.Title), status, cell(c.Detail))
			continue
		}
		notes := c.count(func(f Finding) bool { return !f.Fails })
		detail := ""
		if c.Err != "" {
			detail = " (" + cell(c.Err) + ")"
		}
		w("| %s%s | %s | %d | %d | %d |\n", cell(c.Title), detail, status, c.count(Finding.Open), c.count(func(f Finding) bool { return f.Allowed != nil }), notes)
	}
	section := func(title string, pred func(Finding) bool, withReason bool) {
		var rows []Finding
		for _, c := range r.Checks {
			for _, f := range c.Findings {
				if pred(f) {
					rows = append(rows, f)
				}
			}
		}
		if len(rows) == 0 {
			return
		}
		w("\n## %s\n\n", title)
		if withReason {
			w("| Tool | ID | Where | What | Reason | Reviewed | Expires |\n|---|---|---|---|---|---|---|\n")
			for _, f := range rows {
				w("| %s | %s | %s | %s | %s | %s | %s |\n", f.Tool, cell(f.ID), cell(f.Where), cell(f.Title), cell(f.Allowed.Reason), f.Allowed.Reviewed, f.Allowed.Expires)
			}
			return
		}
		w("| Tool | ID | Where | What | Level |\n|---|---|---|---|---|\n")
		for _, f := range rows {
			level := f.Level
			if f.Expired != "" {
				level += "; " + f.Expired
			}
			w("| %s | %s | %s | %s | %s |\n", f.Tool, cell(f.ID), cell(f.Where), cell(f.Title), cell(level))
		}
	}
	section("✕ Open findings (these fail the release)", Finding.Open, false)
	section("Allowlisted (reviewed)", func(f Finding) bool { return f.Allowed != nil }, true)
	section("Notes (below the failing level)", func(f Finding) bool { return !f.Fails }, false)
	if len(r.AllowErrors) > 0 {
		w("\n## ✕ Allowlist problems\n\n")
		for _, e := range r.AllowErrors {
			w("- %s\n", e)
		}
	}
	if len(r.Stale) > 0 {
		w("\n## Allowlist entries that matched nothing\n\nThe finding is gone: remove the entry.\n\n")
		for _, e := range r.Stale {
			w("- %s %s%s (expires %s)\n", e.Tool, e.ID, map[bool]string{true: " at " + e.Where, false: ""}[e.Where != ""], e.Expires)
		}
	}
	return b.String()
}

// cell keeps a value inside its table cell.
func cell(s string) string {
	s = strings.ReplaceAll(s, "|", "\\|")
	s = strings.ReplaceAll(s, "\n", " ")
	if len(s) > 160 {
		s = s[:157] + "…"
	}
	return s
}
