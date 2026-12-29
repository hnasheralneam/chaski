//go:build !windows

package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"
)

func dialog(ctx context.Context, kind, prompt string) (string, error) {
	var cmd *exec.Cmd
	if runtime.GOOS == "darwin" {
		options := map[string]string{"question": "buttons {\"Cancel\", \"Allow\"} default button \"Cancel\"", "info": "buttons {\"OK\"}"}[kind]
		script := "on run argv\ndisplay dialog (item 1 of argv) with title \"Chaski\" " + options + "\nend run"
		cmd = exec.CommandContext(ctx, "osascript", "-e", script, "--", prompt)
	} else {
		args := []string{"--title=Chaski", "--" + kind, "--no-markup", "--text=" + prompt}
		if kind == "question" {
			args = append(args, "--default-cancel", "--ok-label=Allow")
		}
		cmd = exec.CommandContext(ctx, "zenity", args...)
	}
	out, err := cmd.Output()
	return strings.TrimSuffix(string(out), "\n"), err
}

// Flatpaks name their commands after the app.
var linuxBrowsers = []string{"google-chrome", "google-chrome-stable", "chromium", "chromium-browser", "microsoft-edge", "microsoft-edge-stable", "brave-browser", "vivaldi"}
var flatpakBrowsers = []string{"com.google.Chrome", "org.chromium.Chromium", "com.microsoft.Edge", "com.brave.Browser"}
var macBrowsers = []string{"Google Chrome", "Chromium", "Microsoft Edge", "Brave Browser", "Vivaldi"}

// browserPath finds a browser that can show Chaski in a window of its own, or returns "".
func browserPath() string {
	home, _ := os.UserHomeDir()
	if runtime.GOOS == "darwin" {
		for _, name := range macBrowsers {
			for _, root := range []string{"/Applications", filepath.Join(home, "Applications")} {
				if path := filepath.Join(root, name+".app/Contents/MacOS", name); isFile(path) {
					return path
				}
			}
		}
		return ""
	}
	for _, name := range linuxBrowsers {
		if path, err := exec.LookPath(name); err == nil {
			return path
		}
	}
	for _, name := range flatpakBrowsers {
		for _, root := range []string{"/var/lib/flatpak/exports/bin", filepath.Join(home, ".local/share/flatpak/exports/bin")} {
			if path := filepath.Join(root, name); isFile(path) {
				return path
			}
		}
	}
	return ""
}

func isFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

// profileRoot is a folder where the browser may keep a profile. Snaps and Flatpaks see neither /tmp nor hidden
// folders, except their own.
func profileRoot(browser string) string {
	home, _ := os.UserHomeDir()
	root := ""
	if real, err := filepath.EvalSymlinks(browser); strings.HasPrefix(browser, "/snap/") || (err == nil && real == "/usr/bin/snap") {
		root = filepath.Join(home, "snap", filepath.Base(browser), "common")
	} else if strings.Contains(browser, "/flatpak/exports/bin/") {
		root = filepath.Join(home, ".var/app", filepath.Base(browser), "data")
	}
	if root == "" || os.MkdirAll(root, 0o700) != nil {
		return ""
	}
	return root
}

// missing names what this computer lacks to ask for approval, or is "".
func missing() string {
	if runtime.GOOS == "linux" {
		if _, err := exec.LookPath("zenity"); err != nil {
			return "Chaski asks for your approval with Zenity, which is not installed. Install the zenity package, then open Chaski again."
		}
	}
	return ""
}

// installBlocker says what has to be set up before Chaski can be installed here.
func installBlocker(context.Context) *blocker {
	if runtime.GOOS != "darwin" {
		return nil
	}
	home, _ := os.UserHomeDir()
	for _, path := range []string{"/Applications/Docker.app/Contents/Info.plist", "/usr/local/bin/docker", "/opt/homebrew/bin/docker", filepath.Join(home, ".docker/bin/docker"), filepath.Join(home, ".orbstack/bin/docker")} {
		if isFile(path) {
			return nil
		}
	}
	return &blocker{Title: "Get Docker Desktop first", Link: "https://www.docker.com/products/docker-desktop/", Steps: []string{
		"Download and install Docker Desktop.", "Open it once and wait until it says it is running.", "Come back here and check again.",
	}}
}

// hostScript runs a script where Chaski is installed.
func hostScript(ctx context.Context, script string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "sh", "-c", script)
	cmd.WaitDelay = time.Second
	return cmd.Output()
}

// keepHostAwake has nothing to do here: only WSL goes to sleep.
func keepHostAwake(context.Context) {}

// terminals and what comes before the command to run in them.
var terminals = [][]string{
	{"xdg-terminal-exec"}, {"ptyxis", "--standalone", "--"}, {"kgx", "--"}, {"gnome-terminal", "--"}, {"konsole", "-e"}, {"xfce4-terminal", "-x"},
	{"mate-terminal", "-x"}, {"tilix", "-e"}, {"lxterminal", "-e"}, {"alacritty", "-e"}, {"kitty"}, {"foot"}, {"wezterm", "start", "--"},
	{"x-terminal-emulator", "-e"}, {"xterm", "-e"},
}

// runInTerminal runs the script in a window the user sees, since it may ask for a password. The result is its exit code.
func runInTerminal(ctx context.Context, script string) (int, error) {
	dir, err := os.MkdirTemp("", "chaski-install-")
	if err != nil {
		return 0, err
	}
	defer os.RemoveAll(dir)
	path, status := filepath.Join(dir, "install.command"), filepath.Join(dir, "status")
	// Closing the window stops the installer, which must not look as if it were still at work.
	wrapped := "#!/bin/sh\nstatus=" + quote(status) + "\ntrap 'echo 129 >\"$status\"; exit 129' HUP INT TERM\n(\n" + script +
		"\n)\ncode=$?\necho $code >\"$status\"\n" + waitForEnter + "exit $code\n"
	if err := os.WriteFile(path, []byte(wrapped), 0o700); err != nil {
		return 0, err
	}
	command := []string{"open", path}
	if runtime.GOOS != "darwin" {
		if command = terminal(); command == nil {
			return 0, notice("No terminal program was found. Install Chaski from a terminal as shown on mychaski.dev, then open it here.")
		}
		command = append(command, "sh", path)
	}
	cmd := exec.Command(command[0], command[1:]...)
	if err := cmd.Start(); err != nil {
		return 0, err
	}
	go func() { _ = cmd.Wait() }() // many terminals hand over to a running one and exit at once
	tick := time.NewTicker(300 * time.Millisecond)
	defer tick.Stop()
	for {
		if raw, err := os.ReadFile(status); err == nil {
			if code, err := strconv.Atoi(strings.TrimSpace(string(raw))); err == nil {
				return code, nil
			}
		}
		select {
		case <-ctx.Done():
			return 0, ctx.Err()
		case <-tick.C:
		}
	}
}

func terminal() []string {
	for _, t := range terminals {
		if path, err := exec.LookPath(t[0]); err == nil {
			return append([]string{path}, t[1:]...)
		}
	}
	return nil
}

func shell(ctx context.Context, command string) *exec.Cmd {
	return exec.CommandContext(ctx, "bash", "-lc", command)
}

func runCommand(cmd *exec.Cmd, command string) error {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	if err := cmd.Start(); err != nil {
		return err
	}
	// A shell can exit while one of its background children still owns the
	// output pipes. Kill the whole group after Wait so revocation and normal
	// completion cannot leave that child running without a job to cancel it.
	defer func() { _ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }()
	return commandResult(cmd, cmd.Wait())
}
