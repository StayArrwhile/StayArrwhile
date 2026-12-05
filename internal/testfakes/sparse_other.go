//go:build !windows

package testfakes

import "os"

// markSparse is a no-op here: on Linux and macOS a file extended past its
// written bytes already has a hole, not allocated blocks.
func markSparse(*os.File) {}
