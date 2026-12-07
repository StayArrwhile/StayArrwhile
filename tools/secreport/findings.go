package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

// Finding is one thing a scanner reported. Fails says whether it is at the
// level that fails a release; below it, it is listed as a note.
type Finding struct {
	Tool  string `json:"tool"`
	ID    string `json:"id"`
	Where string `json:"where,omitempty"`
	Title string `json:"title"`
	Level string `json:"level"`
	Fails bool   `json:"fails"`
	// Allowed is the allowlist entry that covers it, if any.
	Allowed *Entry `json:"allowed,omitempty"`
	// Expired names an entry that would have covered it but has run out.
	Expired string `json:"expired,omitempty"`
}

// Open reports whether the finding fails the release.
func (f Finding) Open() bool { return f.Fails && f.Allowed == nil }

// tools are the scanners this reads, each from <tool>.json, with what it checks.
var tools = []struct{ name, title string }{
	{"govulncheck", "govulncheck: Go dependencies, called code only"},
	{"osv", "OSV-Scanner: go.sum and package-lock.json"},
	{"npm-audit", "npm audit: the web app's runtime packages"},
	{"npm-audit-dev", "npm audit: build-time packages (high and critical)"},
	{"gitleaks", "gitleaks: secrets in the commits since the last release"},
	{"trivy-fs", "Trivy: the source tree (dependencies, Dockerfiles, secrets)"},
	{"trivy-image", "Trivy: the image (Alpine, ffmpeg, alass, the binary)"},
	{"hadolint", "hadolint: the Dockerfiles"},
	{"zap", "OWASP ZAP baseline: the running app (headers, cookies, redirects)"},
	{"egress", "Egress: the app reaches only the services it was given"},
}

func knownTool(name string) bool {
	for _, t := range tools {
		if t.name == name {
			return true
		}
	}
	return false
}

func parse(tool string, data []byte) ([]Finding, error) {
	switch tool {
	case "govulncheck":
		return parseGovulncheck(data)
	case "osv":
		return parseOSV(data)
	case "npm-audit":
		return parseNpmAudit(data, false)
	case "npm-audit-dev":
		return parseNpmAudit(data, true)
	case "gitleaks":
		return parseGitleaks(data)
	case "trivy-fs", "trivy-image":
		return parseTrivy(tool, data)
	case "hadolint":
		return parseHadolint(data)
	case "zap":
		return parseZAP(data)
	case "egress":
		return parseEgress(data)
	}
	return nil, fmt.Errorf("unknown tool %q", tool)
}

// reportKey refuses a JSON object that isn't the scanner's report: one
// without the key every report of its kind carries. A scanner that couldn't
// reach its database may still print JSON (npm audit prints its error as
// {"message": ..., "error": ...} and exits 1, as it does for a finding),
// and an object with none of the report's keys would read as a clean run.
func reportKey(tool string, data []byte, key string) error {
	var doc map[string]json.RawMessage
	if err := json.Unmarshal(data, &doc); err != nil {
		return fmt.Errorf("%s: %w", tool, err)
	}
	if _, ok := doc[key]; ok {
		return nil
	}
	said := ""
	var msg string
	if json.Unmarshal(doc["message"], &msg) == nil && strings.TrimSpace(msg) != "" {
		if len(msg) > 200 {
			msg = msg[:200] + "..."
		}
		said = "; it said: " + msg
	}
	return fmt.Errorf("%s: not a report (no %q in it), so the scan didn't run to the end%s", tool, key, said)
}

// govulncheck -json: a stream of messages, the first its config. A finding
// whose trace starts at a function is in code this program calls; one
// without is only in a module or package it imports (a note).
func parseGovulncheck(data []byte) ([]Finding, error) {
	type frame struct{ Module, Version, Package, Function string }
	type msg struct {
		Config json.RawMessage `json:"config"`
		OSV    *struct {
			ID      string `json:"id"`
			Summary string `json:"summary"`
		} `json:"osv"`
		Finding *struct {
			OSV          string  `json:"osv"`
			FixedVersion string  `json:"fixed_version"`
			Trace        []frame `json:"trace"`
		} `json:"finding"`
	}
	summaries := map[string]string{}
	byID := map[string]*Finding{}
	var order []string
	configured := false
	dec := json.NewDecoder(bytes.NewReader(data))
	for dec.More() {
		var m msg
		if err := dec.Decode(&m); err != nil {
			return nil, fmt.Errorf("govulncheck: %w", err)
		}
		if m.Config != nil {
			configured = true
		}
		if m.OSV != nil {
			summaries[m.OSV.ID] = m.OSV.Summary
		}
		if m.Finding == nil || len(m.Finding.Trace) == 0 {
			continue
		}
		top := m.Finding.Trace[0]
		called := top.Function != ""
		f, ok := byID[m.Finding.OSV]
		if !ok {
			f = &Finding{Tool: "govulncheck", ID: m.Finding.OSV, Where: top.Module + "@" + top.Version}
			byID[m.Finding.OSV] = f
			order = append(order, m.Finding.OSV)
		}
		if called {
			f.Fails = true
		}
		f.Level = "imported, not called"
		if f.Fails {
			f.Level = "called"
		}
		if m.Finding.FixedVersion != "" {
			f.Level += ", fixed in " + m.Finding.FixedVersion
		}
	}
	if !configured {
		return nil, fmt.Errorf("govulncheck: not a report (no %q message in it), so the scan didn't run to the end", "config")
	}
	out := make([]Finding, 0, len(order))
	for _, id := range order {
		f := byID[id]
		f.Title = orDefault(summaries[id], id)
		out = append(out, *f)
	}
	return out, nil
}

// osv-scanner --format json: one finding per group of aliases.
func parseOSV(data []byte) ([]Finding, error) {
	var doc struct {
		Results []struct {
			Packages []struct {
				Package struct{ Name, Version, Ecosystem string } `json:"package"`
				Vulns   []struct {
					ID      string `json:"id"`
					Summary string `json:"summary"`
				} `json:"vulnerabilities"`
				Groups []struct {
					IDs         []string `json:"ids"`
					MaxSeverity string   `json:"max_severity"`
				} `json:"groups"`
			} `json:"packages"`
		} `json:"results"`
	}
	if err := reportKey("osv", data, "results"); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("osv: %w", err)
	}
	var out []Finding
	for _, r := range doc.Results {
		for _, p := range r.Packages {
			summary := map[string]string{}
			for _, v := range p.Vulns {
				summary[v.ID] = v.Summary
			}
			for _, g := range p.Groups {
				if len(g.IDs) == 0 {
					continue
				}
				title := ""
				for _, id := range g.IDs {
					if summary[id] != "" {
						title = summary[id]
						break
					}
				}
				level := "severity " + orDefault(g.MaxSeverity, "unknown")
				out = append(out, Finding{Tool: "osv", ID: g.IDs[0], Where: strings.ToLower(p.Package.Ecosystem) + " " + p.Package.Name + "@" + p.Package.Version,
					Title: orDefault(title, g.IDs[0]), Level: level, Fails: true})
			}
		}
	}
	return out, nil
}

// npm audit --json (report version 2): each advisory once, on its own
// package. Runtime packages fail at any level; build-time ones (dev) at
// high and critical. A report names its auditReportVersion; npm's error
// when it can't reach the registry has message and error instead.
func parseNpmAudit(data []byte, dev bool) ([]Finding, error) {
	tool := "npm-audit"
	if dev {
		tool = "npm-audit-dev"
	}
	var doc struct {
		Vulnerabilities map[string]struct {
			Name string            `json:"name"`
			Via  []json.RawMessage `json:"via"`
		} `json:"vulnerabilities"`
	}
	if err := reportKey(tool, data, "auditReportVersion"); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("%s: %w", tool, err)
	}
	var out []Finding
	for _, name := range sortedKeys(doc.Vulnerabilities) {
		v := doc.Vulnerabilities[name]
		for _, raw := range v.Via {
			var adv struct {
				Source   int    `json:"source"`
				Title    string `json:"title"`
				URL      string `json:"url"`
				Severity string `json:"severity"`
			}
			if json.Unmarshal(raw, &adv) != nil || adv.Title == "" {
				continue // a package name: the advisory is listed under that package
			}
			id := "npm-" + strconv.Itoa(adv.Source)
			if i := strings.LastIndex(adv.URL, "/"); i >= 0 && strings.HasPrefix(adv.URL[i+1:], "GHSA-") {
				id = adv.URL[i+1:]
			}
			fails := !dev || adv.Severity == "high" || adv.Severity == "critical"
			out = append(out, Finding{Tool: tool, ID: id, Where: orDefault(v.Name, name), Title: adv.Title, Level: adv.Severity, Fails: fails})
		}
	}
	return out, nil
}

// gitleaks --report-format json (run with --redact). Only the rule, file,
// line and commit are kept: never the match, the secret or the author.
func parseGitleaks(data []byte) ([]Finding, error) {
	var leaks []struct {
		RuleID      string
		Description string
		File        string
		StartLine   int
		Commit      string
		Fingerprint string
	}
	if err := json.Unmarshal(data, &leaks); err != nil {
		return nil, fmt.Errorf("gitleaks: %w", err)
	}
	out := make([]Finding, 0, len(leaks))
	for _, l := range leaks {
		commit := l.Commit
		if len(commit) > 7 {
			commit = commit[:7]
		}
		out = append(out, Finding{Tool: "gitleaks", ID: l.Fingerprint, Where: fmt.Sprintf("%s:%d", l.File, l.StartLine),
			Title: orDefault(l.Description, l.RuleID) + " (" + l.RuleID + ", commit " + commit + ")", Level: "secret", Fails: true})
	}
	return out, nil
}

// trivy --format json: vulnerabilities and misconfigurations fail at HIGH
// and CRITICAL; secrets always (only the rule and the place are kept).
func parseTrivy(tool string, data []byte) ([]Finding, error) {
	var doc struct {
		Results []struct {
			Target          string
			Vulnerabilities []struct {
				VulnerabilityID, PkgName, InstalledVersion, FixedVersion, Severity, Title string
			}
			Misconfigurations []struct {
				ID, Title, Severity, Status string
			}
			Secrets []struct {
				RuleID, Title, Severity string
				StartLine               int
			}
		}
	}
	if err := reportKey(tool, data, "SchemaVersion"); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("%s: %w", tool, err)
	}
	high := func(s string) bool { return s == "HIGH" || s == "CRITICAL" }
	var out []Finding
	for _, r := range doc.Results {
		for _, v := range r.Vulnerabilities {
			level := strings.ToLower(v.Severity)
			if v.FixedVersion != "" {
				level += ", fixed in " + v.FixedVersion
			} else {
				level += ", no fix yet"
			}
			out = append(out, Finding{Tool: tool, ID: v.VulnerabilityID, Where: v.PkgName + " " + v.InstalledVersion,
				Title: orDefault(v.Title, v.VulnerabilityID), Level: level, Fails: high(v.Severity)})
		}
		for _, m := range r.Misconfigurations {
			if m.Status == "PASS" {
				continue
			}
			out = append(out, Finding{Tool: tool, ID: m.ID, Where: r.Target, Title: m.Title, Level: strings.ToLower(m.Severity), Fails: high(m.Severity)})
		}
		for _, s := range r.Secrets {
			out = append(out, Finding{Tool: tool, ID: s.RuleID, Where: fmt.Sprintf("%s:%d", r.Target, s.StartLine),
				Title: s.Title, Level: "secret, " + strings.ToLower(s.Severity), Fails: true})
		}
	}
	return out, nil
}

// hadolint --format json: errors and warnings fail; info and style are notes.
func parseHadolint(data []byte) ([]Finding, error) {
	var rows []struct {
		Code, File, Level, Message string
		Line                       int
	}
	if err := json.Unmarshal(data, &rows); err != nil {
		return nil, fmt.Errorf("hadolint: %w", err)
	}
	out := make([]Finding, 0, len(rows))
	for _, r := range rows {
		out = append(out, Finding{Tool: "hadolint", ID: r.Code, Where: fmt.Sprintf("%s:%d", r.File, r.Line), Title: r.Message,
			Level: r.Level, Fails: r.Level == "error" || r.Level == "warning"})
	}
	return out, nil
}

// ZAP's JSON report: Low, Medium and High alerts fail; Informational ones are notes.
func parseZAP(data []byte) ([]Finding, error) {
	var doc struct {
		Site []struct {
			Name   string `json:"@name"`
			Alerts []struct {
				PluginID string `json:"pluginid"`
				Alert    string `json:"alert"`
				RiskCode string `json:"riskcode"`
				RiskDesc string `json:"riskdesc"`
				Count    string `json:"count"`
			} `json:"alerts"`
		} `json:"site"`
	}
	if err := reportKey("zap", data, "site"); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("zap: %w", err)
	}
	var out []Finding
	for _, s := range doc.Site {
		for _, a := range s.Alerts {
			risk, _ := strconv.Atoi(a.RiskCode)
			level := strings.ToLower(a.RiskDesc)
			if a.Count != "" {
				level += ", " + a.Count + " URLs"
			}
			out = append(out, Finding{Tool: "zap", ID: a.PluginID, Where: s.Name, Title: a.Alert, Level: level, Fails: risk >= 1})
		}
	}
	return out, nil
}

// The egress test's own record (tools/security/egress.ps1): every name the
// app looked up and every address it tried, and whether the test gave it.
func parseEgress(data []byte) ([]Finding, error) {
	var doc struct {
		Attempts []struct {
			Kind    string `json:"kind"`
			Name    string `json:"name"`
			Allowed bool   `json:"allowed"`
			Count   int    `json:"count"`
		} `json:"attempts"`
	}
	if err := reportKey("egress", data, "attempts"); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("egress: %w", err)
	}
	var out []Finding
	for _, a := range doc.Attempts {
		if a.Allowed {
			continue
		}
		what := "looked up a name the test didn't give it"
		if a.Kind == "connect" {
			what = "tried to connect to an address the test didn't give it"
		}
		out = append(out, Finding{Tool: "egress", ID: a.Kind + ":" + a.Name, Title: what, Level: fmt.Sprintf("%d times", max(a.Count, 1)), Fails: true})
	}
	return out, nil
}

func orDefault(s, d string) string {
	if strings.TrimSpace(s) == "" {
		return d
	}
	return s
}
