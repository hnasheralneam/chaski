package tools

import (
	"path/filepath"
	"sync"
)

// pathLocks lets one call at a time read, check, and write a file, so agents that share a workspace do not overwrite
// each other. The zero value is ready.
type pathLocks struct {
	mu    sync.Mutex
	locks map[string]*pathLock
}

type pathLock struct {
	sync.Mutex
	users int
}

func (p *pathLocks) lock(path string) (unlock func()) {
	if real, err := filepath.EvalSymlinks(path); err == nil {
		path = real
	}
	p.mu.Lock()
	l := p.locks[path]
	if l == nil {
		if p.locks == nil {
			p.locks = make(map[string]*pathLock)
		}
		l = &pathLock{}
		p.locks[path] = l
	}
	l.users++
	p.mu.Unlock()
	l.Lock()
	return func() {
		l.Unlock()
		p.mu.Lock()
		defer p.mu.Unlock()
		if l.users--; l.users == 0 {
			delete(p.locks, path)
		}
	}
}
