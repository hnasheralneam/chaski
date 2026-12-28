// Command chaski-desktop runs inside the desktop container. It keeps the desktop going, gives the agent tools to use it
// over MCP, and streams it to the page of Chaski's Desktop plugin.
package main

import (
	"cmp"
	"context"
	"crypto/subtle"
	"errors"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"time"
)

var sizePattern = regexp.MustCompile(`^[1-9][0-9]{2,3}x[1-9][0-9]{2,3}$`)

func main() {
	token := os.Getenv("DESKTOP_TOKEN")
	_ = os.Unsetenv("DESKTOP_TOKEN") // programs on the desktop have no use for it
	if len(token) < 16 {
		log.Fatal("set DESKTOP_TOKEN to a secret of at least 16 characters")
	}
	size := cmp.Or(os.Getenv("DESKTOP_SIZE"), "1280x800")
	if !sizePattern.MatchString(size) {
		log.Fatalf("DESKTOP_SIZE must look like 1280x800, not %q", size)
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	vnc := filepath.Join(os.Getenv("XDG_RUNTIME_DIR"), "vnc.sock")
	bus, _ := strings.CutPrefix(os.Getenv("DBUS_SESSION_BUS_ADDRESS"), "unix:path=")
	// Taking over the bus of a desktop session that is in use would cut its programs off.
	if c, err := net.Dial("unix", bus); err == nil || bus == "" {
		if c != nil {
			_ = c.Close()
		}
		log.Fatalf("%q is not a free address for a session bus; run this in its container", bus)
	}
	var procs sync.WaitGroup
	procs.Add(4)
	go func() {
		defer procs.Done()
		keep(ctx, "display", "Xtigervnc", ":1", "-geometry", size, "-depth", "24", "-rfbunixpath", vnc, "-rfbport", "-1",
			"-SecurityTypes", "None", "-AlwaysShared", "-nolisten", "tcp", "-ac", "-dpi", "96")
	}()
	go func() {
		defer procs.Done()
		keep(ctx, "session bus", "dbus-daemon", "--session", "--nofork", "--address=unix:path="+bus)
	}()
	go func() {
		defer procs.Done()
		waitFor(ctx, "/tmp/.X11-unix/X1", bus)
		keep(ctx, "panel", "tint2")
	}()
	go func() {
		defer procs.Done()
		waitFor(ctx, "/tmp/.X11-unix/X1", bus)
		keep(ctx, "window manager", "openbox-session")
	}()

	d := &desktop{}
	v := newViewers(vnc)
	control := http.NewServeMux()
	control.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		if exec.CommandContext(r.Context(), "xdotool", "search", "--onlyvisible", "--class", "tint2").Run() != nil &&
			exec.CommandContext(r.Context(), "pgrep", "-x", "openbox").Run() != nil {
			http.Error(w, "the desktop is starting", http.StatusServiceUnavailable)
		}
	})
	control.Handle("/mcp", authorized(token, d.handler(v)))
	control.Handle("POST /ticket", authorized(token, http.HandlerFunc(v.handleTicket)))
	control.Handle("POST /control", authorized(token, http.HandlerFunc(v.handleControl)))
	view := http.NewServeMux()
	view.HandleFunc("GET /vnc", v.serve)

	var servers []*http.Server
	for addr, h := range map[string]http.Handler{":9000": control, ":6080": view} {
		srv := &http.Server{Addr: addr, Handler: h, ReadHeaderTimeout: 10 * time.Second}
		servers = append(servers, srv)
		go func() {
			if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
				log.Fatal(err)
			}
		}()
	}
	log.Printf("desktop of %s: tools on :9000, live view on :6080", size)
	<-ctx.Done()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var wg sync.WaitGroup
	for _, srv := range servers {
		wg.Go(func() { _ = srv.Shutdown(shutdownCtx) })
	}
	wg.Wait()
	procs.Wait()
}

// authorized lets requests with the token through. Actions of plugin pages cannot set headers, so they send it as key.
func authorized(token string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		got = cmp.Or(got, r.URL.Query().Get("key"))
		if subtle.ConstantTimeCompare([]byte(got), []byte(token)) != 1 {
			http.Error(w, "wrong token", http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// keep runs a program, and starts it again when it ends.
func keep(ctx context.Context, what, name string, args ...string) {
	for ctx.Err() == nil {
		start := time.Now()
		cmd := exec.CommandContext(ctx, name, args...)
		cmd.Stderr = os.Stderr
		cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
		err := cmd.Run()
		if ctx.Err() != nil {
			return
		}
		log.Printf("the %s ended (%v); starting it again", what, err)
		if time.Since(start) < 5*time.Second {
			select {
			case <-ctx.Done():
			case <-time.After(2 * time.Second):
			}
		}
	}
}

func waitFor(ctx context.Context, paths ...string) {
	for _, p := range paths {
		for ctx.Err() == nil {
			if _, err := os.Stat(p); err == nil {
				break
			}
			time.Sleep(100 * time.Millisecond)
		}
	}
}
