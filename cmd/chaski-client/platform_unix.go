//go:build !windows

package main

import (
	"context"
	"os/exec"
	"runtime"
	"strings"
	"syscall"
)

func dialog(ctx context.Context, kind, prompt string) (string, error) {
	var cmd *exec.Cmd
	if runtime.GOOS == "darwin" {
		options := map[string]string{"password": "default answer \"\" with hidden answer", "entry": "default answer \"https://\"", "question": "buttons {\"Cancel\", \"Allow\"} default button \"Cancel\"", "info": "buttons {\"OK\"}"}[kind]
		script := "on run argv\nset answer to display dialog (item 1 of argv) with title \"Chaski\" " + options + "\n"
		if kind == "password" || kind == "entry" {
			script += "return text returned of answer\n"
		}
		cmd = exec.CommandContext(ctx, "osascript", "-e", script+"end run", "--", prompt)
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

func browserPath() string {
	browser := "google-chrome"
	if runtime.GOOS == "darwin" {
		browser = "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome"
	} else if _, err := exec.LookPath(browser); err != nil {
		browser = "chromium"
	}
	return browser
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
