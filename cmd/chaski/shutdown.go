package main

import (
	"context"
	"log"
	"os"
	"os/signal"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"chaski/internal/logs"
	"chaski/internal/procs"
)

// shutdownLimit bounds the whole cleanup. Docker kills a container 10 seconds after asking it to stop.
const shutdownLimit = 8 * time.Second

// stopper ends the server in an orderly way, or by force when that takes too long.
type stopper struct {
	mu      sync.Mutex
	pending []string // parts of the cleanup that have not finished
}

// watch cancels the server's context at the first signal. Once the context has ended, for whatever reason, the cleanup
// has shutdownLimit to finish; a second signal ends it early.
func (s *stopper) watch(ctx context.Context, shutdown func()) {
	signals := []os.Signal{syscall.SIGINT, syscall.SIGTERM}
	if !signal.Ignored(syscall.SIGHUP) { // as it is under nohup
		signals = append(signals, syscall.SIGHUP)
	}
	received := make(chan os.Signal, 4)
	signal.Notify(received, signals...)
	go func() {
		select {
		case sig := <-received:
			logs.Info("stopping (%v); a second signal stops at once", sig)
			shutdown()
		case <-ctx.Done():
		}
		// The reader of the output may be gone already, as in "chaski | tee". Writing to it must not end the cleanup.
		signal.Notify(make(chan os.Signal, 1), syscall.SIGPIPE)
		deadline := time.After(shutdownLimit)
		for {
			select {
			case sig := <-received:
				if sig == syscall.SIGHUP {
					continue // a closing terminal may send several
				}
				s.force("a second signal")
			case <-deadline:
				s.force("the time limit")
			}
		}
	}()
}

// step runs one part of the cleanup, which a forced exit names if it has not finished.
func (s *stopper) step(name string, fn func()) {
	s.mu.Lock()
	s.pending = append(s.pending, name)
	s.mu.Unlock()
	fn()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pending = slices.DeleteFunc(s.pending, func(p string) bool { return p == name })
}

func (s *stopper) force(why string) {
	procs.KillAll()
	s.mu.Lock()
	unfinished := strings.Join(s.pending, ", ")
	s.mu.Unlock()
	log.Printf("stopped by %s before the cleanup was done; unfinished: %s", why, unfinished)
	os.Exit(1)
}
