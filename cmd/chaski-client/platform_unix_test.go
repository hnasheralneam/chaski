//go:build !windows

package main

import (
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestUnixDialogIncludesPasswordPrompt(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("zenity argument check is specific to Linux")
	}
	bin := t.TempDir()
	argsFile := filepath.Join(t.TempDir(), "args")
	script := "#!/bin/sh\nprintf '%s\\n' \"$@\" > \"$ZENITY_ARGS\"\nprintf 'secret'\n"
	if err := os.WriteFile(filepath.Join(bin, "zenity"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ZENITY_ARGS", argsFile)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	out, err := dialog(t.Context(), "password", "Sign-in token for example")
	if err != nil || out != "secret" {
		t.Fatalf("dialog = %q, %v", out, err)
	}
	raw, err := os.ReadFile(argsFile)
	if err != nil {
		t.Fatal(err)
	}
	args := string(raw)
	for _, want := range []string{"--password", "--no-markup", "--text=Sign-in token for example"} {
		if !strings.Contains(args, want) {
			t.Errorf("zenity arguments %q do not contain %q", args, want)
		}
	}
}

func TestUnixCommandKillsDescendants(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	pidFile := filepath.Join(t.TempDir(), "child.pid")
	cmd := shell(ctx, "sleep 30 & echo $! > "+pidFile)
	cmd.Stdout, cmd.Stderr = io.Discard, io.Discard
	cmd.WaitDelay = 50 * time.Millisecond
	done := make(chan error, 1)
	go func() { done <- runCommand(cmd, "") }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	raw, err := os.ReadFile(pidFile)
	if err != nil {
		t.Fatal(err)
	}
	pid := strings.TrimSpace(string(raw))
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		out, err := exec.Command("ps", "-p", pid, "-o", "stat=").Output()
		status := strings.TrimSpace(string(out))
		if err != nil || status == "" || strings.HasPrefix(status, "Z") {
			return
		}
	}
	t.Fatalf("background child %s survived command completion", pid)
}
