package app_test

import (
	"fmt"
	"os"
	"testing"
	"time"
)

// The 10k-library timing budgets (the Films page in 300 ms, every hot API's
// p95 under 150 ms, a 10,000-film bulk plan in 300 ms) are asserted only
// where the tests have the machine to themselves: CI's budgets stage, which
// sets STAYARR_BUDGETS=1 (deploy/ci.Dockerfile). Anywhere else, such as a
// local `go test ./...` or `make test`, the tests still run and log their
// times, because the other packages' test binaries run beside them and the
// budget would be measured on a busy machine (field notes item 146: the
// overview at 145–186 ms in a full local run, 66 ms in the budgets stage).
// Never under the race detector (race_on_test.go). STAYARR_PERF_SLACK
// triples every budget.

// budgetsAsserted: a test over its budget fails (CI's budgets stage), rather
// than logging it.
func budgetsAsserted() bool {
	return os.Getenv("STAYARR_BUDGETS") != "" && !raceEnabled
}

// budget is the time allowed: d, or three times d with STAYARR_PERF_SLACK.
func budget(d time.Duration) time.Duration {
	if os.Getenv("STAYARR_PERF_SLACK") != "" {
		return d * 3
	}
	return d
}

// overBudget fails the test when what was measured took longer than limit
// and the budgets are asserted; otherwise it says so in the log.
func overBudget(t *testing.T, took, limit time.Duration, format string, args ...any) {
	t.Helper()
	if took <= limit {
		return
	}
	what := fmt.Sprintf(format, args...)
	if budgetsAsserted() {
		t.Errorf("%s: %s, the budget is %s", what, took.Round(time.Millisecond), limit)
		return
	}
	t.Logf("%s: %s, over its %s budget (asserted only with STAYARR_BUDGETS=1, in CI's budgets stage)",
		what, took.Round(time.Millisecond), limit)
}

func TestBudgetsOnlyInTheirOwnStage(t *testing.T) {
	t.Setenv("STAYARR_BUDGETS", "")
	t.Setenv("STAYARR_PERF_SLACK", "")
	if budgetsAsserted() {
		t.Error("budgets asserted without STAYARR_BUDGETS")
	}
	if got := budget(150 * time.Millisecond); got != 150*time.Millisecond {
		t.Errorf("budget = %s", got)
	}
	t.Setenv("STAYARR_BUDGETS", "1")
	if budgetsAsserted() == raceEnabled {
		t.Errorf("with STAYARR_BUDGETS=1, asserted = %v under race = %v", budgetsAsserted(), raceEnabled)
	}
	t.Setenv("STAYARR_PERF_SLACK", "1")
	if got := budget(150 * time.Millisecond); got != 450*time.Millisecond {
		t.Errorf("budget with slack = %s", got)
	}
}
