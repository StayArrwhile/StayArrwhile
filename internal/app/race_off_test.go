//go:build !race

package app_test

const raceEnabled = false

// raceShrink: the 10k-library tests seed their full size without the race
// detector (see race_on_test.go).
const raceShrink = 1
