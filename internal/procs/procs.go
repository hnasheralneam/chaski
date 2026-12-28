// Package procs keeps track of the process groups Chaski started, so that none outlives a forced exit.
package procs

import (
	"os/exec"
	"sync"
	"syscall"
)

var (
	mu     sync.Mutex
	groups = map[int]struct{}{}
)

// Track notes a started command that leads its own process group. Call the returned function once it was waited for.
func Track(cmd *exec.Cmd) (done func()) {
	pid := cmd.Process.Pid
	mu.Lock()
	defer mu.Unlock()
	groups[pid] = struct{}{}
	return func() {
		mu.Lock()
		defer mu.Unlock()
		delete(groups, pid)
	}
}

// KillAll kills every tracked group at once. It is for a process that is about to exit.
func KillAll() {
	mu.Lock()
	defer mu.Unlock()
	for pid := range groups {
		_ = syscall.Kill(-pid, syscall.SIGKILL)
	}
}
