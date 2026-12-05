package itemlock

// SetWaitHook has f hear each goroutine about to wait for a turn (nil: no
// one), for the re-entry guard's tests. It is global: a test that sets it
// doesn't run in parallel with the package's others.
func SetWaitHook(f func(kind string, id int64)) {
	if f == nil {
		waitHook.Store(nil)
		return
	}
	waitHook.Store(&f)
}
