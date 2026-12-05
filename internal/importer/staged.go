package importer

import "sync"

// liveStaged is the set of staged files imports are working on now.
// cleanPartials never takes one: a staged hardlink or usenet move keeps the
// download's modified time, so the age it goes by says nothing about them
// (audit R3-9). The zero value is ready to use.
type liveStaged struct {
	mu    sync.Mutex
	paths map[string]bool
}

func (l *liveStaged) add(p string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.paths == nil {
		l.paths = map[string]bool{}
	}
	l.paths[p] = true
}

func (l *liveStaged) done(p string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.paths, p)
}

func (l *liveStaged) has(p string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.paths[p]
}
