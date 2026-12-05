package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"path"
	"sort"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// Entry is one reviewed finding that doesn't fail a release
// (deploy/security/allowlist.yaml).
type Entry struct {
	Tool string `yaml:"tool" json:"tool"`
	// ID is the finding's ID as the report shows it; * and ? match like a file name.
	ID string `yaml:"id" json:"id"`
	// Where, if set, limits it to one place (a package, file or image package), with the same wildcards.
	Where    string `yaml:"where,omitempty" json:"where,omitempty"`
	Reason   string `yaml:"reason" json:"reason"`
	Expires  string `yaml:"expires" json:"expires"`
	Reviewed string `yaml:"reviewed" json:"reviewed"`
}

// An entry lasts at most this long after it was reviewed: then someone looks again.
const maxAllow = 180 * 24 * time.Hour

const dateLayout = "2006-01-02"

// loadAllowlist reads the allowlist and checks every entry. Entries with
// problems are left out and returned as errors, which fail the release:
// an allowlist that can't be read allows nothing.
func loadAllowlist(data []byte, today time.Time) ([]Entry, []error) {
	var doc struct {
		Entries []Entry `yaml:"entries"`
	}
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(&doc); err != nil && !errors.Is(err, io.EOF) {
		return nil, []error{fmt.Errorf("allowlist: %w", err)}
	}
	var ok []Entry
	var errs []error
	for i, e := range doc.Entries {
		bad := func(msg string) {
			errs = append(errs, fmt.Errorf("allowlist entry %d (%s %s): %s", i+1, e.Tool, e.ID, msg))
		}
		reviewed, rerr := time.Parse(dateLayout, e.Reviewed)
		expires, xerr := time.Parse(dateLayout, e.Expires)
		switch {
		case !knownTool(e.Tool):
			bad("tool must be one of " + toolNames())
		case strings.TrimSpace(e.ID) == "":
			bad("it needs the finding's id")
		case len(strings.TrimSpace(e.Reason)) < 20:
			bad("it needs a reason a reviewer can check (20 characters or more)")
		case rerr != nil:
			bad("reviewed must be a date like 2026-11-27")
		case xerr != nil:
			bad("expires must be a date like 2027-02-28")
		case expires.Sub(reviewed) > maxAllow:
			bad("expires is more than 180 days after it was reviewed: review it again sooner")
		case reviewed.After(today):
			bad("reviewed is in the future")
		default:
			ok = append(ok, e)
		}
	}
	return ok, errs
}

func toolNames() string {
	names := make([]string, 0, len(tools))
	for _, t := range tools {
		names = append(names, t.name)
	}
	return strings.Join(names, ", ")
}

func (e Entry) matches(f Finding) bool {
	if e.Tool != f.Tool {
		return false
	}
	if ok, _ := path.Match(e.ID, f.ID); !ok && e.ID != f.ID {
		return false
	}
	if e.Where == "" {
		return true
	}
	ok, _ := path.Match(e.Where, f.Where)
	return ok || e.Where == f.Where
}

func (e Entry) expired(today time.Time) bool {
	t, err := time.Parse(dateLayout, e.Expires)
	return err != nil || today.After(t)
}

// apply marks the findings the entries cover, and returns the entries that
// covered nothing (stale: the finding is gone, so the entry can go too).
func apply(findings []Finding, entries []Entry, today time.Time) []Entry {
	used := make([]bool, len(entries))
	for i := range findings {
		f := &findings[i]
		for j, e := range entries {
			if !e.matches(*f) {
				continue
			}
			used[j] = true
			if e.expired(today) {
				f.Expired = "allowlist entry expired on " + e.Expires
				continue
			}
			entry := e
			f.Allowed = &entry
			f.Expired = ""
			break
		}
	}
	var stale []Entry
	for j, e := range entries {
		if !used[j] {
			stale = append(stale, e)
		}
	}
	return stale
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
