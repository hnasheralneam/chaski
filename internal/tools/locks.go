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

func resolveLockPath(p string) string {
	var tail []string
	cur := filepath.Clean(p)
	for {
		if real, err := filepath.EvalSymlinks(cur); err == nil {
			for i := len(tail) - 1; i >= 0; i-- {
				real = filepath.Join(real, tail[i])
			}
			return filepath.Clean(real)
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return filepath.Clean(p)
		}
		tail = append(tail, filepath.Base(cur))
		cur = parent
	}
}

func (p *pathLocks) lock(path string) (unlock func()) {
	path = resolveLockPath(path)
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
