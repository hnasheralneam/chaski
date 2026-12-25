package mcp

import (
	"context"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

type writerFunc func([]byte) (int, error)

func (f writerFunc) Write(p []byte) (int, error) { return f(p) }

// The server log hides secrets, and asks the manager for them on every line. A line written under the manager's lock
// would freeze it.
func TestFailureIsLoggedWithoutTheLock(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	defer srv.Close()
	m := New(context.Background(), filepath.Join(t.TempDir(), "mcp.json"), t.TempDir(), nil)
	logged := make(chan struct{}, 10)
	log.SetOutput(writerFunc(func(p []byte) (int, error) {
		m.Secrets()
		logged <- struct{}{}
		return len(p), nil
	}))
	defer log.SetOutput(os.Stderr)
	done := m.connect("gone", Server{URL: srv.URL})
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("a failed connection froze the manager")
	}
	if len(logged) != 1 {
		t.Fatalf("%d lines logged, want 1", len(logged))
	}
	m.Close()
}
