package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

var today = time.Date(2026, 11, 27, 0, 0, 0, 0, time.UTC)

func readRaw(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "raw", name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

type want struct {
	id, where string
	fails     bool
}

func TestParsers(t *testing.T) {
	cases := []struct {
		tool string
		want []want
	}{
		// Only the called vulnerability fails (reachability-aware); the
		// module-level one is a note. Two traces of one OSV are one finding.
		{"govulncheck", []want{{"GO-2026-0001", "example.org/web@v1.2.3", true}, {"GO-2026-0002", "example.org/zip@v0.9.0", false}}},
		{"osv", []want{{"GHSA-aaaa-bbbb-cccc", "npm left-pad@1.0.0", true}}},
		// The advisory counts once, on its own package; "via" names only point at it.
		{"npm-audit", []want{{"GHSA-aaaa-bbbb-cccc", "left-pad", true}}},
		// Build-time packages fail at high and critical only.
		{"npm-audit-dev", []want{{"GHSA-dddd-eeee-ffff", "vite-helper", false}}},
		{"gitleaks", []want{{"0123456789abcdef0123456789abcdef01234567:testdata/fake/keys.txt:generic-api-key:3", "testdata/fake/keys.txt:3", true}}},
		{"trivy-image", []want{
			{"CVE-2026-2222", "libexample 1.0-r0", true},
			{"CVE-2026-3333", "libother 2.0-r0", false},
			{"private-key", "/etc/ssl/key.pem:1", true},
		}},
		// A passing misconfiguration isn't a finding; a low one is a note.
		{"trivy-fs", []want{{"DS026", "deploy/Dockerfile", false}}},
		{"hadolint", []want{{"DL3018", "deploy/Dockerfile:12", true}, {"DL3059", "deploy/Dockerfile:20", false}}},
		{"zap", []want{{"10038", "http://stayarr:6262", true}, {"10109", "http://stayarr:6262", false}}},
		{"egress", []want{{"dns:api.themoviedb.org", "", true}, {"connect:192.0.2.10:443", "", true}}},
	}
	for _, c := range cases {
		t.Run(c.tool, func(t *testing.T) {
			got, err := parse(c.tool, readRaw(t, c.tool+".json"))
			if err != nil {
				t.Fatal(err)
			}
			if len(got) != len(c.want) {
				t.Fatalf("%d findings, want %d: %+v", len(got), len(c.want), got)
			}
			for i, w := range c.want {
				g := got[i]
				if g.ID != w.id || g.Where != w.where || g.Fails != w.fails {
					t.Errorf("finding %d = {%q %q fails=%v}, want {%q %q fails=%v}", i, g.ID, g.Where, g.Fails, w.id, w.where, w.fails)
				}
				if g.Title == "" || g.Level == "" {
					t.Errorf("finding %d has no title or level: %+v", i, g)
				}
			}
		})
	}
}

// The report never carries a secret, a matched line or a commit author.
func TestNothingSecretInFindings(t *testing.T) {
	for _, tool := range []string{"gitleaks", "trivy-image"} {
		got, err := parse(tool, readRaw(t, tool+".json"))
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range got {
			s := strings.Join([]string{f.ID, f.Where, f.Title, f.Level}, " ")
			for _, bad := range []string{"REDACTED", "MATCHED-TEXT-STAYS-OUT", "someone@example.com", "Someone"} {
				if strings.Contains(s, bad) {
					t.Errorf("%s finding carries %q: %s", tool, bad, s)
				}
			}
		}
	}
}

func TestBadInputIsAnError(t *testing.T) {
	for _, tool := range []string{"osv", "npm-audit", "gitleaks", "trivy-fs", "hadolint", "zap", "egress"} {
		if _, err := parse(tool, []byte("not json")); err == nil {
			t.Errorf("%s: no error for bad JSON", tool)
		}
	}
	if _, err := parse("nmap", []byte("{}")); err == nil {
		t.Error("an unknown tool isn't an error")
	}
}

// What npm 11 printed on stdout (exit 1) for npm audit --json against a
// registry that answered 503, and one it couldn't reach: npm's error, not a
// report. npm audit also exits 1 when it finds something, so only the
// document can tell the two apart.
const (
	npmAudit503 = `{
  "message": "503 Service Unavailable - POST https://registry.npmjs.org/-/npm/v1/security/advisories/bulk",
  "method": "POST",
  "uri": "https://registry.npmjs.org/-/npm/v1/security/advisories/bulk",
  "headers": {"content-type": ["text/plain"], "x-fetch-attempts": ["1"]},
  "statusCode": 503,
  "body": "Service Unavailable",
  "error": {"summary": "", "detail": ""}
}`
	npmAuditUnreachable = `{
  "message": "request to https://registry.npmjs.org/-/npm/v1/security/advisories/bulk failed, reason: connect ECONNREFUSED 192.0.2.1:443",
  "error": {"summary": "", "detail": ""}
}`
)

// A scanner that couldn't finish may still leave JSON: every parser refuses
// what isn't its report, so the check fails rather than reading as clean.
func TestNotAReportIsAnError(t *testing.T) {
	docs := map[string]string{
		"an error object":      `{"error": "the database could not be reached"}`,
		"an empty object":      `{}`,
		"npm's 503":            npmAudit503,
		"npm's refused socket": npmAuditUnreachable,
		"null":                 `null`,
	}
	for _, tool := range tools {
		for what, doc := range docs {
			if (tool.name == "gitleaks" || tool.name == "hadolint") && what == "null" {
				continue // their reports are lists: null is an empty one
			}
			if _, err := parse(tool.name, []byte(doc)); err == nil {
				t.Errorf("%s: %s read as a report", tool.name, what)
			}
		}
	}
	_, err := parse("npm-audit", []byte(npmAudit503))
	if err == nil || !strings.Contains(err.Error(), "503 Service Unavailable") {
		t.Errorf("npm's own words aren't in the error: %v", err)
	}
	// A govulncheck stream that never said its config: not a run.
	if _, err := parse("govulncheck", []byte(`{"progress":{"message":"Scanning..."}}`)); err == nil {
		t.Error("govulncheck: a stream with no config read as a report")
	}
}

// The release's report says a check failed, not passed, when npm audit
// never reached the registry.
func TestNpmAuditThatNeverRanFails(t *testing.T) {
	for name, body := range map[string]string{"registry answers 503": npmAudit503, "registry unreachable": npmAuditUnreachable} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			for _, f := range []string{"npm-audit.json", "npm-audit-dev.json"} {
				if err := os.WriteFile(filepath.Join(dir, f), []byte(body), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			res, err := evaluate(dir, nil, today, []string{"npm-audit", "npm-audit-dev"})
			if err != nil {
				t.Fatal(err)
			}
			if res.Passed() {
				t.Fatalf("passed: %s", res.Summary())
			}
			for _, c := range res.Checks {
				if c.OK() || c.Err == "" {
					t.Errorf("%s: ok=%v err=%q", c.Tool, c.OK(), c.Err)
				}
			}
		})
	}
}

func TestAllowlist(t *testing.T) {
	yaml := `
entries:
  - tool: govulncheck
    id: GO-2026-0001
    reason: Only reachable from the admin-only header parser; fixed upstream in v1.2.4, which needs Go 1.27.
    expires: 2027-01-31
    reviewed: 2026-11-27
  - tool: trivy-image
    id: CVE-2026-*
    where: libexample *
    reason: Alpine has no fixed build yet; libexample is only linked by ffmpeg's unused demuxer.
    expires: 2026-11-01
    reviewed: 2026-10-01
  - tool: zap
    id: "99999"
    reason: An old ZAP rule that no longer fires, kept to show a stale entry.
    expires: 2027-01-01
    reviewed: 2026-11-27
`
	entries, errs := loadAllowlist([]byte(yaml), today)
	if len(errs) != 0 {
		t.Fatalf("errors: %v", errs)
	}
	findings := []Finding{
		{Tool: "govulncheck", ID: "GO-2026-0001", Where: "example.org/web@v1.2.3", Fails: true},
		{Tool: "trivy-image", ID: "CVE-2026-2222", Where: "libexample 1.0-r0", Fails: true},
		{Tool: "osv", ID: "GO-2026-0001", Fails: true}, // the same ID from another tool isn't covered
	}
	stale := apply(findings, entries, today)
	if findings[0].Allowed == nil || findings[0].Open() {
		t.Error("the listed govulncheck finding is still open")
	}
	if findings[1].Allowed != nil || !findings[1].Open() || !strings.Contains(findings[1].Expired, "2026-11-01") {
		t.Errorf("an expired entry still allows: %+v", findings[1])
	}
	if !findings[2].Open() {
		t.Error("an entry for one tool allowed another tool's finding")
	}
	if len(stale) != 1 || stale[0].ID != "99999" {
		t.Errorf("stale = %+v, want the zap entry", stale)
	}
}

func TestAllowlistRules(t *testing.T) {
	cases := map[string]string{
		"no reason":    "entries:\n  - {tool: zap, id: '1', expires: 2027-01-01, reviewed: 2026-11-27}\n",
		"short reason": "entries:\n  - {tool: zap, id: '1', reason: fine, expires: 2027-01-01, reviewed: 2026-11-27}\n",
		"no expiry":    "entries:\n  - {tool: zap, id: '1', reason: a long enough reason here, reviewed: 2026-11-27}\n",
		"bad date":     "entries:\n  - {tool: zap, id: '1', reason: a long enough reason here, expires: soon, reviewed: 2026-11-27}\n",
		"too far":      "entries:\n  - {tool: zap, id: '1', reason: a long enough reason here, expires: 2027-12-01, reviewed: 2026-11-27}\n",
		"unknown tool": "entries:\n  - {tool: nmap, id: '1', reason: a long enough reason here, expires: 2027-01-01, reviewed: 2026-11-27}\n",
		"no id":        "entries:\n  - {tool: zap, reason: a long enough reason here, expires: 2027-01-01, reviewed: 2026-11-27}\n",
		"not reviewed": "entries:\n  - {tool: zap, id: '1', reason: a long enough reason here, expires: 2027-01-01}\n",
		"unknown key":  "entries:\n  - {tool: zap, id: '1', reason: a long enough reason here, expires: 2027-01-01, reviewed: 2026-11-27, owner: me}\n",
	}
	for name, yaml := range cases {
		if _, errs := loadAllowlist([]byte(yaml), today); len(errs) == 0 {
			t.Errorf("%s: accepted", name)
		}
	}
}

// The committed allowlist reads cleanly: a broken one would fail every release.
func TestCommittedAllowlist(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "deploy", "security", "allowlist.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if _, errs := loadAllowlist(data, time.Now().UTC()); len(errs) != 0 {
		t.Fatalf("deploy/security/allowlist.yaml: %v", errs)
	}
}

func TestEvaluateAndReport(t *testing.T) {
	allow := []Entry{{Tool: "govulncheck", ID: "GO-2026-0001", Reason: "reviewed, see the notes for 0.4.0", Expires: "2027-01-31", Reviewed: "2026-11-27"}}
	res, err := evaluate(filepath.Join("testdata", "raw"), allow, today, []string{"govulncheck", "osv", "sbom-missing"})
	if err != nil {
		t.Fatal(err)
	}
	if res.Passed() {
		t.Fatal("passed with open findings")
	}
	// Each tool's file in the folder ran; the required tool without a file failed as not run.
	byTool := map[string]Check{}
	for _, c := range res.Checks {
		byTool[c.Tool] = c
	}
	if c := byTool["sbom-missing"]; c.Ran || c.OK() {
		t.Errorf("a required check with no output: %+v", c)
	}
	if c := byTool["govulncheck"]; !c.OK() {
		t.Errorf("govulncheck's only failing finding is allowlisted, yet: %+v", c)
	}
	if c := byTool["Signed checksums"]; c.OK() {
		t.Error("a failed extra check passed")
	}
	md := res.Markdown(Meta{Version: "v0.4.0", Commit: "0123456789ab", Date: today})
	for _, s := range []string{
		"# StayArrwhile v0.4.0 · security report",
		"✕ ", "● ", "○ not run",
		"GO-2026-0001", "reviewed, see the notes for 0.4.0", "2027-01-31",
		"dns:api.themoviedb.org",
		"SBOM (CycloneDX) for the image",
	} {
		if !strings.Contains(md, s) {
			t.Errorf("report lacks %q:\n%s", s, md)
		}
	}
	if strings.Contains(md, "someone@example.com") {
		t.Error("the report names a commit author")
	}
}

func TestCleanRunPasses(t *testing.T) {
	dir := t.TempDir()
	for name, body := range map[string]string{
		"govulncheck.json": `{"config":{"scan_level":"symbol"}}`,
		"osv.json":         `{"results":[]}`,
		"gitleaks.json":    `[]`,
		"hadolint.json":    `[]`,
		"egress.json":      `{"configured":["fakes"],"attempts":[{"kind":"dns","name":"fakes","allowed":true,"count":3}]}`,
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	// Several checks files (CI's web check, the release's image checks) all count.
	if err := os.WriteFile(filepath.Join(dir, "checks-web.json"), []byte(`[{"name":"web bundle","ok":true,"detail":"3 hosts"}]`), 0o600); err != nil {
		t.Fatal(err)
	}
	res, err := evaluate(dir, nil, today, []string{"govulncheck", "osv", "gitleaks", "hadolint", "egress"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(res.Markdown(Meta{Version: "v0.4.0", Date: today}), "web bundle") {
		t.Error("checks-web.json wasn't read")
	}
	if !res.Passed() {
		t.Fatalf("a clean run failed:\n%s", res.Markdown(Meta{Version: "v0.4.0", Date: today}))
	}
	if !strings.Contains(res.Summary(), "0 open findings") {
		t.Errorf("summary = %q", res.Summary())
	}
}

// An entry is stale only if its tool ran and found nothing it covers; a
// tool that didn't run here (the code scans, when only the image is
// checked) says nothing about its entries.
func TestStaleOnlyForToolsThatRan(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "gitleaks.json"), []byte(`[]`), 0o600); err != nil {
		t.Fatal(err)
	}
	allow := []Entry{
		{Tool: "gitleaks", ID: "old-fingerprint", Reason: "a leak fixed since then", Expires: "2027-01-01", Reviewed: "2026-11-27"},
		{Tool: "hadolint", ID: "DL3018", Reason: "packages float within the branch", Expires: "2027-01-01", Reviewed: "2026-11-27"},
	}
	res, err := evaluate(dir, allow, today, []string{"gitleaks"})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Stale) != 1 || res.Stale[0].Tool != "gitleaks" {
		t.Fatalf("stale = %+v, want only the gitleaks entry", res.Stale)
	}
}
