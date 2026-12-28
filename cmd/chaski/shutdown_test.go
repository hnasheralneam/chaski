package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"chaski/internal/config"
	"chaski/internal/llmtest"
	"chaski/internal/store"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// server is the real program, in the middle of a turn that has two background commands: one that cleans up when asked
// to end, and one that ignores the request.
type server struct {
	t        *testing.T
	dir      string
	st       *store.Store
	session  uuid.UUID
	cmd      *exec.Cmd
	exited   chan error
	stubborn int
	frozen   atomic.Bool // the database no longer answers
}

func buildChaski(t *testing.T) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "chaski")
	if out, err := exec.Command("go", "build", "-o", bin, ".").CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	return bin
}

func eventually(t *testing.T, what string, cond func() bool) {
	t.Helper()
	for deadline := time.Now().Add(20 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if cond() {
			return
		}
	}
	t.Fatalf("timed out waiting for %s", what)
}

func startBusyServer(t *testing.T, bin string) *server {
	t.Helper()
	base := os.Getenv("TEST_DATABASE_URL")
	if base == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	ctx := context.Background()
	s := &server{t: t, dir: t.TempDir(), exited: make(chan error, 1)}

	admin, err := pgx.Connect(ctx, base)
	if err != nil {
		t.Fatal(err)
	}
	name := "chaski_test_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+name); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = admin.Exec(ctx, "DROP DATABASE "+name+" WITH (FORCE)")
		_ = admin.Close(ctx)
	})
	direct, err := url.Parse(base)
	if err != nil {
		t.Fatal(err)
	}
	direct.Path = "/" + name
	if s.st, err = store.New(ctx, direct.String()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.st.Close)
	proxied := *direct
	proxied.Host = s.proxy(direct.Host)

	command := func(script string) map[string]any {
		return map[string]any{"command": script, "run_in_background": true}
	}
	gw := httptest.NewServer(llmtest.New(func(r llmtest.Request) llmtest.Reply {
		if strings.HasPrefix(r.Last().Content, "Generate a crisp") {
			return llmtest.Say("Title")
		}
		if r.Last().Role != "tool" {
			return llmtest.Do("execute", command("trap 'echo bye > "+s.path("bye")+"; exit' TERM; touch "+s.path("ready")+"; while :; do sleep 0.1; done"))
		}
		if !s.exists("pid") {
			reply := llmtest.Do("execute", command("trap '' TERM; echo $$ > "+s.path("pid.tmp")+"; mv "+s.path("pid.tmp")+" "+s.path("pid")+"; while :; do sleep 0.1; done"))
			if s.exists("asked") {
				return llmtest.Reply{Hang: true}
			}
			_ = os.WriteFile(s.path("asked"), nil, 0o600)
			return reply
		}
		return llmtest.Reply{Hang: true}
	}))
	t.Cleanup(gw.Close)

	if err := os.WriteFile(s.path("pi"), []byte("#!/bin/sh\necho 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	_ = l.Close()
	out, err := os.Create(s.path("output"))
	if err != nil {
		t.Fatal(err)
	}
	s.cmd = exec.Command(bin, "--home", s.path("home"))
	s.cmd.Env = []string{
		"PATH=" + s.dir + ":" + os.Getenv("PATH"), "HOME=" + s.dir, "CHASKI_LISTEN_ADDR=" + addr, "CHASKI_UPDATE_CHECKS=no",
		"DATABASE_URL=" + proxied.String(), "LITELLM_BASE_URL=" + gw.URL, "LITELLM_MODEL=m",
	}
	s.cmd.Stdout, s.cmd.Stderr = out, out
	if err := s.cmd.Start(); err != nil {
		t.Fatal(err)
	}
	go func() { s.exited <- s.cmd.Wait(); _ = out.Close() }()
	t.Cleanup(func() {
		_ = s.cmd.Process.Kill()
		if s.stubborn != 0 {
			_ = syscall.Kill(-s.stubborn, syscall.SIGKILL)
		}
		if t.Failed() {
			raw, _ := os.ReadFile(s.path("output"))
			t.Logf("output of the server:\n%s", raw)
		}
	})
	eventually(t, "the server", func() bool {
		resp, err := http.Get("http://" + addr + "/api/auth/status")
		if err != nil {
			return false
		}
		_ = resp.Body.Close()
		return true
	})

	header, err := config.LoadSnapshot(s.path("home"))
	if err != nil {
		t.Fatal(err)
	}
	sess, err := s.st.CreateSession(ctx, store.NewSession{Title: "t", WorkspacePath: s.dir, Header: header, Approval: store.ApprovalFull})
	if err != nil {
		t.Fatal(err)
	}
	s.session = sess.ID
	resp, err := http.Post(fmt.Sprintf("http://%s/api/sessions/%s/messages", addr, sess.ID), "application/json", strings.NewReader(`{"text":"go"}`))
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("send: %s", resp.Status)
	}
	eventually(t, "both commands", func() bool { return s.exists("ready") && s.exists("pid") })
	raw, _ := os.ReadFile(s.path("pid"))
	if s.stubborn, err = strconv.Atoi(strings.TrimSpace(string(raw))); err != nil {
		t.Fatal(err)
	}
	return s
}

func (s *server) path(name string) string { return filepath.Join(s.dir, name) }

func (s *server) exists(name string) bool {
	_, err := os.Stat(s.path(name))
	return err == nil
}

// proxy forwards to the database until it is frozen, after which connections stay open and silent.
func (s *server) proxy(target string) string {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		s.t.Fatal(err)
	}
	s.t.Cleanup(func() { _ = l.Close() })
	pipe := func(dst, src net.Conn) {
		defer dst.Close()
		buf := make([]byte, 32<<10)
		for {
			n, err := src.Read(buf)
			if s.frozen.Load() {
				_, _ = io.Copy(io.Discard, src)
				return
			}
			if _, werr := dst.Write(buf[:n]); err != nil || werr != nil {
				return
			}
		}
	}
	go func() {
		for {
			client, err := l.Accept()
			if err != nil {
				return
			}
			db, err := net.Dial("tcp", target)
			if err != nil {
				_ = client.Close()
				continue
			}
			go pipe(db, client)
			go pipe(client, db)
		}
	}()
	return l.Addr().String()
}

func (s *server) signal(sig syscall.Signal) {
	s.t.Helper()
	if err := s.cmd.Process.Signal(sig); err != nil {
		s.t.Fatal(err)
	}
}

// wantExit checks the exit status, and that no command outlived the server.
func (s *server) wantExit(code int, within time.Duration) {
	s.t.Helper()
	select {
	case err := <-s.exited:
		got := 0
		if exit, ok := errors.AsType[*exec.ExitError](err); ok {
			got = exit.ExitCode()
		}
		if got != code {
			s.t.Fatalf("exit status %d (%v), want %d", got, err, code)
		}
	case <-time.After(within):
		s.t.Fatalf("still running after %s", within)
	}
	eventually(s.t, "the stubborn command to end", func() bool { return syscall.Kill(-s.stubborn, 0) != nil })
}

func TestShutdown(t *testing.T) {
	bin := buildChaski(t)

	for _, sig := range []syscall.Signal{syscall.SIGTERM, syscall.SIGHUP} {
		t.Run("cleans up after "+sig.String(), func(t *testing.T) {
			t.Parallel()
			s := startBusyServer(t, bin)
			s.signal(sig)
			s.wantExit(0, shutdownLimit)
			if !s.exists("bye") {
				t.Error("the background command had no chance to clean up")
			}
			events, err := s.st.ListEvents(context.Background(), s.session)
			if err != nil {
				t.Fatal(err)
			}
			last := events[len(events)-1]
			if last.Kind != store.KindRunInterrupted || !strings.Contains(string(last.Payload), `"restart"`) {
				t.Errorf("the turn did not record where it stopped: %s %s", last.Kind, last.Payload)
			}
		})
	}

	t.Run("a second signal stops at once", func(t *testing.T) {
		t.Parallel()
		s := startBusyServer(t, bin)
		s.frozen.Store(true)
		s.signal(syscall.SIGINT)
		time.Sleep(300 * time.Millisecond)
		s.signal(syscall.SIGINT)
		s.wantExit(1, 2*time.Second)
	})

	t.Run("a stalled database cannot hold it up", func(t *testing.T) {
		t.Parallel()
		s := startBusyServer(t, bin)
		s.frozen.Store(true)
		s.signal(syscall.SIGTERM)
		s.wantExit(1, shutdownLimit+time.Second)
	})
}
