//go:build race

package parser

// raceEnabled shrinks the fuzz sample under -race (about 10× slower); CI
// runs the full million in a separate step without -race.
const raceEnabled = true
