// Command stress runs the Go test suite many times under the race detector,
// each time in a new shuffled order, and writes down every failure with the
// seed that reproduces it. It exists to find timing-sensitive tests and real
// concurrency bugs before a release is tagged (v0.2.3; docs/hardening-0.2.3.md).
//
//	go run ./tools/stress -n 10                      # the whole suite, ten times
//	go run ./tools/stress -n 50 -pkgs ./internal/downloads,./internal/jobs
//	go run ./tools/stress -n 20 -run 'TestImport' -pkgs ./internal/app -load 4
//
// It is meant to run in the CI image with a CPU limit (`make stress`, or
// tools/stress/run.ps1 on Windows), where a starved machine shows the races
// a fast one hides. It never contacts a real service: it only runs `go test`.
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"math/rand/v2"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// event is one line of `go test -json`.
type event struct {
	Action  string
	Package string
	Test    string
	Output  string
}

// failure is one failed test (or one package that failed outside any test:
// a timeout, a panic or a build error) in one iteration.
type failure struct {
	Iteration int    `json:"iteration"`
	Seed      int64  `json:"seed"`
	Package   string `json:"package"`
	Test      string `json:"test"` // "" for a package-level failure
	Race      bool   `json:"race"` // the race detector reported a data race
	File      string `json:"file"` // where the output was saved
}

type options struct {
	iterations int
	pkgs       []string
	run        string
	load       int
	timeout    string
	out        string
	race       bool
	count      int
	parallel   int
	seed       int64
}

// maxOutput caps what is kept of one test's output (a looping test can print
// megabytes; the end is what explains a failure).
const maxOutput = 256 << 10

func main() {
	var o options
	var pkgs string
	flag.IntVar(&o.iterations, "n", 10, "how many times to run the tests")
	flag.StringVar(&pkgs, "pkgs", "./...", "packages, separated by commas or spaces")
	flag.StringVar(&o.run, "run", "", "only tests matching this pattern (go test -run)")
	flag.IntVar(&o.load, "load", 0, "busy loops to run alongside, to starve the tests of CPU")
	flag.StringVar(&o.timeout, "timeout", "30m", "go test -timeout for each iteration")
	flag.StringVar(&o.out, "out", ".stress", "folder for the results")
	flag.BoolVar(&o.race, "race", true, "run under the race detector")
	flag.IntVar(&o.count, "count", 1, "go test -count within each iteration")
	flag.IntVar(&o.parallel, "p", 0, "go test -p (packages at once); 0 leaves go's default")
	flag.Int64Var(&o.seed, "seed", 0, "shuffle seed for the first iteration (to repeat a failure); 0 picks one")
	flag.Parse()
	o.pkgs = strings.FieldsFunc(pkgs, func(r rune) bool { return r == ',' || r == ' ' })

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	failed, err := stress(ctx, o, os.Stdout)
	if err != nil {
		fmt.Fprintln(os.Stderr, "stress:", err)
		os.Exit(2)
	}
	if failed > 0 {
		os.Exit(1)
	}
}

func stress(ctx context.Context, o options, log io.Writer) (int, error) {
	if err := os.MkdirAll(filepath.Join(o.out, "failures"), 0o755); err != nil { //nolint:gosec // results are for the person running it (often root in a container)
		return 0, fmt.Errorf("make the results folder: %w", err)
	}
	for range o.load {
		go func() {
			for ctx.Err() == nil { //nolint:revive // a busy loop on purpose
			}
		}()
	}

	var all []failure
	done := 0
	started := time.Now()
	for i := 1; i <= o.iterations && ctx.Err() == nil; i++ {
		seed := o.seed
		if seed == 0 || i > 1 {
			seed = rand.Int64N(1 << 40) //nolint:gosec // a shuffle seed, not a secret
		}
		t0 := time.Now()
		fails, err := runOnce(ctx, o, i, seed)
		if err != nil {
			return len(all), err
		}
		if ctx.Err() != nil {
			break // interrupted: this iteration's failures are ours, not the tests'
		}
		done++
		all = append(all, fails...)
		verdict := "ok"
		if len(fails) > 0 {
			names := make([]string, 0, len(fails))
			for _, f := range fails {
				names = append(names, f.name())
			}
			verdict = fmt.Sprintf("FAIL %s", strings.Join(names, ", "))
		}
		_, _ = fmt.Fprintf(log, "iteration %d/%d  seed %d  %s  %s\n", i, o.iterations, seed, time.Since(t0).Round(time.Second), verdict)
		if err := writeSummary(o, done, all, time.Since(started)); err != nil {
			return len(all), err
		}
	}
	_, _ = fmt.Fprintf(log, "%d iterations, %d failures; see %s\n", done, len(all), filepath.Join(o.out, "summary.md"))
	return len(all), nil
}

func (f failure) name() string {
	if f.Test == "" {
		return f.Package + " (package)"
	}
	return f.Test
}

// goTestArgs is the `go test` command line of one iteration.
func goTestArgs(o options, seed int64) []string {
	args := []string{"test", "-json", fmt.Sprintf("-count=%d", o.count), fmt.Sprintf("-shuffle=%d", seed), "-timeout", o.timeout}
	if o.race {
		args = append(args, "-race")
	}
	if o.run != "" {
		args = append(args, "-run", o.run)
	}
	if o.parallel > 0 {
		args = append(args, fmt.Sprintf("-p=%d", o.parallel))
	}
	return append(args, o.pkgs...)
}

func runOnce(ctx context.Context, o options, iteration int, seed int64) ([]failure, error) {
	args := goTestArgs(o, seed)
	cmd := exec.CommandContext(ctx, "go", args...) //nolint:gosec // go test with the flags given on our own command line
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, fmt.Errorf("go test: %w", err)
	}
	cmd.Stderr = cmd.Stdout
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("start go test: %w", err)
	}
	found := collect(stdout)
	waitErr := cmd.Wait()
	if len(found) == 0 && waitErr != nil && ctx.Err() == nil {
		// go test failed without a failing test or package in its JSON
		// (a build error prints plain text): keep whatever it said.
		found = append(found, result{pkg: "go test", output: fmt.Sprintf("go test ended with %v and reported no failing test", waitErr)})
	}

	fails := make([]failure, 0, len(found))
	for n, r := range found {
		f := failure{Iteration: iteration, Seed: seed, Package: r.pkg, Test: r.test, Race: strings.Contains(r.output, "WARNING: DATA RACE")}
		f.File = filepath.Join("failures", fmt.Sprintf("iter-%03d-%02d-%s.txt", iteration, n+1, safeName(f.name())))
		repro := "go " + strings.Join(goTestArgs(options{count: 1, timeout: o.timeout, race: o.race, run: reproPattern(r.test), parallel: o.parallel, pkgs: []string{r.pkg}}, seed), " ")
		head := fmt.Sprintf("test:      %s\npackage:   %s\niteration: %d\nseed:      %d\nran as:    go %s\nalone:     %s\n\n",
			f.name(), r.pkg, iteration, seed, strings.Join(args, " "), strings.Replace(repro, " -json", " -v", 1))
		if err := os.WriteFile(filepath.Join(o.out, f.File), []byte(head+r.output), 0o644); err != nil { //nolint:gosec // results, readable outside the container
			return nil, fmt.Errorf("save the failure: %w", err)
		}
		fails = append(fails, f)
	}
	return fails, nil
}

func reproPattern(test string) string {
	if test == "" {
		return ""
	}
	top, _, _ := strings.Cut(test, "/")
	return "^" + top + "$"
}

type result struct{ pkg, test, output string }

// collect reads a `go test -json` stream and returns what failed: each failed
// test with its output, and each package that failed with no failed test (a
// timeout or panic), with the package's own output and that of the tests
// still running when it died.
func collect(r io.Reader) []result {
	type key struct{ pkg, test string }
	output := map[key]*strings.Builder{}
	failedIn := map[string]int{}
	var results []result
	var plain strings.Builder

	add := func(k key, s string) {
		b := output[k]
		if b == nil {
			b = &strings.Builder{}
			output[k] = b
		}
		b.WriteString(s)
		if b.Len() > 2*maxOutput {
			tail := b.String()[b.Len()-maxOutput:]
			b.Reset()
			b.WriteString("… (earlier output dropped)\n" + tail)
		}
	}
	take := func(k key) string {
		b := output[k]
		delete(output, k)
		if b == nil {
			return ""
		}
		return b.String()
	}

	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 1<<20), 64<<20)
	for sc.Scan() {
		line := sc.Bytes()
		var ev event
		if len(line) == 0 || line[0] != '{' || json.Unmarshal(line, &ev) != nil {
			plain.Write(line)
			plain.WriteByte('\n')
			continue
		}
		k := key{ev.Package, ev.Test}
		switch ev.Action {
		case "output":
			add(k, ev.Output)
		case "pass", "skip":
			take(k)
		case "fail":
			if ev.Test != "" {
				failedIn[ev.Package]++
				results = append(results, result{ev.Package, ev.Test, take(k)})
				continue
			}
			out := take(k)
			if failedIn[ev.Package] > 0 {
				continue // its failed tests are already recorded
			}
			// No test failed: a timeout, a panic or a build error. The tests
			// that never finished are the suspects.
			var running []string
			for other := range output {
				if other.pkg == ev.Package && other.test != "" {
					running = append(running, other.test)
				}
			}
			sort.Strings(running)
			var b strings.Builder
			b.WriteString(out)
			for _, test := range running {
				fmt.Fprintf(&b, "\n--- still running when the package failed: %s\n%s", test, take(key{ev.Package, test}))
			}
			results = append(results, result{ev.Package, "", b.String()})
		}
	}
	if plain.Len() > 0 && len(results) > 0 {
		results[0].output += "\n--- plain output from go test\n" + plain.String()
	} else if plain.Len() > 0 && strings.Contains(plain.String(), "FAIL") {
		results = append(results, result{pkg: "go test", output: plain.String()})
	}
	// A parent test fails with its subtest: keep the subtest, which has the
	// message, and drop a parent that adds nothing.
	kept := results[:0]
	for _, r := range results {
		parent := false
		for _, other := range results {
			if other.pkg == r.pkg && strings.HasPrefix(other.test, r.test+"/") {
				parent = true
				break
			}
		}
		if !parent || r.test == "" {
			kept = append(kept, r)
		}
	}
	return kept
}

func safeName(s string) string {
	s = strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_', r == '.':
			return r
		}
		return '_'
	}, s)
	if len(s) > 80 {
		s = s[len(s)-80:]
	}
	return s
}

// writeSummary rewrites summary.md and summary.json after every iteration, so
// a run that is stopped early still leaves its findings.
func writeSummary(o options, done int, all []failure, took time.Duration) error {
	type row struct {
		name  string
		pkg   string
		races int
		seeds []string
		files []string
	}
	rows := map[string]*row{}
	for _, f := range all {
		k := f.Package + " " + f.Test
		r := rows[k]
		if r == nil {
			r = &row{name: f.name(), pkg: f.Package}
			rows[k] = r
		}
		if f.Race {
			r.races++
		}
		r.seeds = append(r.seeds, fmt.Sprint(f.Seed))
		r.files = append(r.files, f.File)
	}
	sorted := make([]*row, 0, len(rows))
	for _, r := range rows {
		sorted = append(sorted, r)
	}
	sort.Slice(sorted, func(i, j int) bool {
		if len(sorted[i].seeds) != len(sorted[j].seeds) {
			return len(sorted[i].seeds) > len(sorted[j].seeds)
		}
		return sorted[i].name < sorted[j].name
	})

	var b strings.Builder
	fmt.Fprintf(&b, "# Stress run\n\n")
	fmt.Fprintf(&b, "- Command: `go %s` (a new seed each iteration)\n", strings.Replace(strings.Join(goTestArgs(o, 0), " "), "-shuffle=0", "-shuffle=<seed>", 1))
	fmt.Fprintf(&b, "- Iterations finished: %d of %d, in %s\n", done, o.iterations, took.Round(time.Second))
	fmt.Fprintf(&b, "- Background load: %d busy loops; CPUs visible: %s\n", o.load, cpus())
	fmt.Fprintf(&b, "- Failures: %d, in %d tests\n\n", len(all), len(sorted))
	if len(sorted) > 0 {
		b.WriteString("| Test | Package | Failed | Data race | Seeds | Output |\n|---|---|---|---|---|---|\n")
		for _, r := range sorted {
			race := "no"
			if r.races > 0 {
				race = fmt.Sprintf("yes (%d)", r.races)
			}
			fmt.Fprintf(&b, "| %s | %s | %d of %d | %s | %s | %s |\n", r.name, strings.TrimPrefix(r.pkg, "github.com/stayarrwhile/stayarrwhile/"),
				len(r.seeds), done, race, strings.Join(r.seeds, ", "), strings.Join(r.files, ", "))
		}
	}
	if err := os.WriteFile(filepath.Join(o.out, "summary.md"), []byte(b.String()), 0o644); err != nil { //nolint:gosec // results, readable outside the container
		return fmt.Errorf("write the summary: %w", err)
	}
	raw, err := json.MarshalIndent(map[string]any{"iterations": done, "failures": all}, "", "  ")
	if err != nil {
		return fmt.Errorf("write the summary: %w", err)
	}
	if err := os.WriteFile(filepath.Join(o.out, "summary.json"), raw, 0o644); err != nil { //nolint:gosec // results, readable outside the container
		return fmt.Errorf("write the summary: %w", err)
	}
	return nil
}

// cpus reports the container's CPU limit when there is one (cgroup v2), for
// the record in the summary.
func cpus() string {
	raw, err := os.ReadFile("/sys/fs/cgroup/cpu.max")
	if err != nil {
		return "unknown"
	}
	var quota, period float64
	if _, err := fmt.Sscanf(strings.TrimSpace(string(raw)), "%f %f", &quota, &period); err != nil || period == 0 {
		return "no limit"
	}
	return fmt.Sprintf("%.1f", quota/period)
}
