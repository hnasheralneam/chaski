// Package folderpick opens the native OS folder chooser dialog on macOS, Linux, and Windows.
package folderpick

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"runtime"
	"strings"
)

// ErrUnavailable is returned when this platform or session has no native folder chooser.
var ErrUnavailable = errors.New("native folder picker unavailable")

// Pick opens the OS folder selector starting near initial (if non-empty) and returns (path, cancelled, err).
func Pick(ctx context.Context, initial string) (string, bool, error) {
	switch runtime.GOOS {
	case "darwin":
		return pickDarwin(ctx, initial)
	case "linux":
		return pickLinux(ctx, initial)
	case "windows":
		return pickWindows(ctx, initial)
	default:
		return "", false, ErrUnavailable
	}
}

func pickDarwin(ctx context.Context, initial string) (string, bool, error) {
	if _, err := exec.LookPath("osascript"); err != nil {
		return "", false, ErrUnavailable
	}
	var cmd *exec.Cmd
	if initial != "" {
		script := "on run argv\nPOSIX path of (choose folder with prompt \"Choose a folder\" default location (POSIX file (item 1 of argv)))\nend run"
		cmd = exec.CommandContext(ctx, "osascript", "-e", script, "--", initial)
	} else {
		script := "POSIX path of (choose folder with prompt \"Choose a folder\")"
		cmd = exec.CommandContext(ctx, "osascript", "-e", script)
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) && (strings.Contains(stderr.String(), "(-128)") || strings.Contains(stderr.String(), "User canceled")) {
			return "", true, nil
		}
		return "", false, err
	}
	return strings.TrimSpace(string(out)), false, nil
}

func pickLinux(ctx context.Context, initial string) (string, bool, error) {
	if os.Getenv("DISPLAY") == "" && os.Getenv("WAYLAND_DISPLAY") == "" {
		return "", false, ErrUnavailable
	}
	if _, err := exec.LookPath("zenity"); err == nil {
		args := []string{"--file-selection", "--directory", "--title=Choose a folder"}
		if initial != "" {
			args = append(args, "--filename="+strings.TrimRight(initial, "/")+"/")
		}
		out, err := exec.CommandContext(ctx, "zenity", args...).Output()
		if err != nil {
			var exit *exec.ExitError
			if errors.As(err, &exit) && exit.ExitCode() == 1 {
				return "", true, nil
			}
			return "", false, err
		}
		return strings.TrimSuffix(string(out), "\n"), false, nil
	}
	if _, err := exec.LookPath("kdialog"); err == nil {
		start := initial
		if start == "" {
			start = "."
		}
		out, err := exec.CommandContext(ctx, "kdialog", "--getexistingdirectory", start, "--title", "Choose a folder").Output()
		if err != nil {
			var exit *exec.ExitError
			if errors.As(err, &exit) && exit.ExitCode() == 1 {
				return "", true, nil
			}
			return "", false, err
		}
		return strings.TrimSuffix(string(out), "\n"), false, nil
	}
	return "", false, ErrUnavailable
}

func pickWindows(ctx context.Context, initial string) (string, bool, error) {
	ps, err := exec.LookPath("powershell.exe")
	if err != nil {
		return "", false, ErrUnavailable
	}
	script := `
$ErrorActionPreference = 'Stop'
Add-Type -AssemblyName System.Windows.Forms
[Console]::InputEncoding = [Text.UTF8Encoding]::new($false)
[Console]::OutputEncoding = [Text.UTF8Encoding]::new($false)
$req = [Console]::In.ReadToEnd() | ConvertFrom-Json
$dlg = New-Object System.Windows.Forms.FolderBrowserDialog
$dlg.Description = 'Choose a folder'
$dlg.ShowNewFolderButton = $false
if ($req.initial -and (Test-Path -LiteralPath $req.initial -PathType Container)) {
    $dlg.SelectedPath = $req.initial
}
$result = $dlg.ShowDialog()
if ($result -eq [System.Windows.Forms.DialogResult]::OK -and $dlg.SelectedPath) {
    [Console]::Write($dlg.SelectedPath)
    exit 0
}
exit 1
`
	data, err := json.Marshal(struct {
		Initial string `json:"initial"`
	}{Initial: initial})
	if err != nil {
		return "", false, err
	}
	cmd := exec.CommandContext(ctx, ps, "-NoLogo", "-NoProfile", "-NonInteractive", "-STA", "-Command", script)
	cmd.Stdin = bytes.NewReader(data)
	out, err := cmd.Output()
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) && exit.ExitCode() == 1 {
			return "", true, nil
		}
		return "", false, err
	}
	return strings.TrimSpace(string(out)), false, nil
}
