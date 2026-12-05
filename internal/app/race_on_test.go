//go:build race

package app_test

// raceEnabled: the race detector slows the pure-Go SQLite many times over,
// so timing budgets are only enforced without it, and then only in CI's
// budgets stage, where they have the machine to themselves (budgets_test.go,
// field notes item 146).
const raceEnabled = true

// raceShrink: under the race detector the 10k-library tests seed a tenth of
// their library (field notes item 79). The detector looks for unsafe
// sharing, which a thousand films show as well as ten thousand; at full size
// the two tests held up CI's browser lanes for about 9.5 minutes. The full
// 10k is still seeded and timed without it, in CI's budgets stage.
const raceShrink = 10
