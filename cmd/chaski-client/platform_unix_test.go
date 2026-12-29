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

func TestUnixDialogIncludesPrompt(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("zenity argument check is specific to Linux")
	}
	bin := t.TempDir()
	argsFile := filepath.Join(t.TempDir(), "args")
	script := "#!/bin/sh\nprintf '%s\\n' \"$@\" > \"$ZENITY_ARGS\"\n"
	if err := os.WriteFile(filepath.Join(bin, "zenity"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ZENITY_ARGS", argsFile)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	out, err := dialog(t.Context(), "question", "Allow example?")
	if err != nil || out != "" {
		t.Fatalf("dialog = %q, %v", out, err)
	}
	raw, err := os.ReadFile(argsFile)
	if err != nil {
		t.Fatal(err)
	}
	args := string(raw)
	for _, want := range []string{"--question", "--no-markup", "--default-cancel", "--text=Allow example?"} {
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

// fakeHome is a home with a terminal that runs its command without a window.
func fakeHome(t *testing.T) string {
	if runtime.GOOS != "linux" {
		t.Skip("the terminal is a stand-in for one on Linux")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("PATH", home+string(os.PathListSeparator)+os.Getenv("PATH"))
	write(t, filepath.Join(home, "xdg-terminal-exec"), "#!/bin/sh\nexec \"$@\" </dev/null >\"$HOME/terminal.log\" 2>&1\n")
	return home
}

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o755); err != nil {
		t.Fatal(err)
	}
}

func TestInstallHere(t *testing.T) {
	home := fakeHome(t)
	if found := findInstallation(t.Context()); found != nil {
		t.Fatalf("found %+v", found)
	}
	installer := filepath.Join(home, "it's", "install.sh")
	t.Setenv("CHASKI_INSTALL_URL", "file://"+installer)

	write(t, installer, "exit 1\n")
	if err := install(t.Context()); err == nil {
		t.Fatal("a failed installation passed")
	}
	// The user stops it.
	write(t, installer, "kill -INT $PPID; sleep 0.2; exit 130\n")
	if err := install(t.Context()); err == nil {
		t.Fatal("a stopped installation passed")
	}

	write(t, filepath.Join(home, "chaski", "README.md"), "a clone of the source")
	write(t, installer, `[ "$1 $2 $4" = "--yes --dir --port" ] || exit 9
mkdir -p "$3" && printf 'AUTH_TOKEN=secret\nCHASKI_PORT=%s\n' "$5" >"$3/.env"
`)
	if err := install(t.Context()); err != nil {
		log, _ := os.ReadFile(filepath.Join(home, "terminal.log"))
		t.Fatalf("%v: %s", err, log)
	}
	found := findInstallation(t.Context())
	if found == nil || found.dir != filepath.Join(home, "chaski-app") || found.token != "secret" {
		t.Fatalf("found %+v", found)
	}
	write(t, filepath.Join(found.dir, ".installing"), "")
	if found := findInstallation(t.Context()); found != nil {
		t.Fatalf("found an unfinished installation: %+v", found)
	}
}

func TestStartsAnInstallationThatIsOff(t *testing.T) {
	home := fakeHome(t)
	dir := filepath.Join(home, "chaski")
	write(t, filepath.Join(dir, "compose"), "#!/bin/sh\necho \"$@\" >started\n")
	_, _ = hostScript(t.Context(), startScript(dir))
	if raw, _ := os.ReadFile(filepath.Join(dir, "started")); strings.TrimSpace(string(raw)) != "up -d" {
		t.Fatalf("started with %q", raw)
	}
}
