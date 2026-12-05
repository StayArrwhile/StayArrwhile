// Command secreport turns the release's security scans into one report and
// one verdict (field notes F27, v0.4.0). Each scanner writes its JSON into
// a folder as <tool>.json (govulncheck, osv, npm-audit, npm-audit-dev,
// gitleaks, trivy-fs, trivy-image, hadolint, zap, egress), and the release's
// own checks (SBOM, signatures) go in checks.json. A finding at the failing
// level fails the release unless deploy/security/allowlist.yaml lists it
// with a reason, a review date and an expiry date.
//
//	go run ./tools/secreport -in out/security -require govulncheck,osv,gitleaks \
//	    -version v0.4.0 -commit $(git rev-parse HEAD) -md report.md -json report.json
//
// It exits 0 when the release may go ahead, 1 when it may not, and 2 when
// it couldn't read its input. It reads files only: it contacts nothing.
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"strings"
	"time"
)

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(args []string) int {
	fset := flag.NewFlagSet("secreport", flag.ContinueOnError)
	in := fset.String("in", "", "folder with the scanners' <tool>.json files")
	allowPath := fset.String("allowlist", "deploy/security/allowlist.yaml", "the reviewed allowlist")
	require := fset.String("require", "", "tools that must have run, comma-separated")
	version := fset.String("version", "", "the release, e.g. v0.4.0")
	commit := fset.String("commit", "", "the commit checked")
	mdPath := fset.String("md", "", "write the Markdown report here")
	jsonPath := fset.String("json", "", "write the JSON report here")
	todayFlag := fset.String("today", "", "the date to judge expiry by (YYYY-MM-DD; default today)")
	if err := fset.Parse(args); err != nil {
		return 2
	}
	if *in == "" {
		fmt.Fprintln(os.Stderr, "secreport: -in is required")
		return 2
	}
	today := time.Now().UTC().Truncate(24 * time.Hour)
	if *todayFlag != "" {
		t, err := time.Parse(dateLayout, *todayFlag)
		if err != nil {
			fmt.Fprintln(os.Stderr, "secreport: -today must be a date like 2026-11-27")
			return 2
		}
		today = t
	}
	var entries []Entry
	var allowErrs []error
	if data, err := os.ReadFile(*allowPath); err == nil {
		entries, allowErrs = loadAllowlist(data, today)
	} else if !errors.Is(err, fs.ErrNotExist) {
		fmt.Fprintln(os.Stderr, "secreport:", err)
		return 2
	}
	var req []string
	for _, r := range strings.Split(*require, ",") {
		if r = strings.TrimSpace(r); r != "" {
			req = append(req, r)
		}
	}
	res, err := evaluate(*in, entries, today, req)
	if err != nil {
		fmt.Fprintln(os.Stderr, "secreport:", err)
		return 2
	}
	for _, e := range allowErrs {
		res.AllowErrors = append(res.AllowErrors, e.Error())
	}
	meta := Meta{Version: *version, Commit: *commit, Date: today}
	if *mdPath != "" {
		if err := os.WriteFile(*mdPath, []byte(res.Markdown(meta)), 0o600); err != nil {
			fmt.Fprintln(os.Stderr, "secreport:", err)
			return 2
		}
	}
	if *jsonPath != "" {
		b, _ := json.MarshalIndent(struct {
			Version string `json:"version"`
			Commit  string `json:"commit"`
			Date    string `json:"date"`
			Passed  bool   `json:"passed"`
			Summary string `json:"summary"`
			Result
		}{*version, *commit, today.Format(dateLayout), res.Passed(), res.Summary(), res}, "", "  ")
		if err := os.WriteFile(*jsonPath, append(b, '\n'), 0o600); err != nil {
			fmt.Fprintln(os.Stderr, "secreport:", err)
			return 2
		}
	}
	fmt.Println(res.Summary())
	for _, c := range res.Checks {
		status := "● passed"
		switch {
		case !c.Ran:
			status = "○ not run"
		case !c.OK():
			status = "✕ failed"
		}
		fmt.Printf("  %-10s %s\n", status, c.Title)
		for _, f := range c.Findings {
			if f.Open() {
				fmt.Printf("             ✕ %s %s %s\n", f.ID, f.Where, f.Expired)
			}
		}
	}
	for _, e := range res.AllowErrors {
		fmt.Println("  ✕ " + e)
	}
	if !res.Passed() {
		return 1
	}
	return 0
}
