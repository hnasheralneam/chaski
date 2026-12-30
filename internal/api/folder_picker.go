package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

var errNativePickerUnavailable = errors.New("native folder picker unavailable")

// pickNativeFolder opens the OS folder selector and returns (path, cancelled, err).
// It is a variable so tests can substitute a fake picker.
var pickNativeFolder = defaultPickNativeFolder

type pickFolderRequest struct {
	Initial string `json:"initial"`
}

type pickFolderResponse struct {
	Available bool   `json:"available"`
	Path      string `json:"path,omitempty"`
	Cancelled bool   `json:"cancelled,omitempty"`
}

// handlePickFolder opens the OS folder picker when Chaski is accessed directly from the same desktop machine.
// On remote or headless setups it returns available: false so the UI falls back to the built-in FolderPicker.
func (s *Server) handlePickFolder(w http.ResponseWriter, r *http.Request) {
	if !isLocalDesktopRequest(r) {
		writeJSON(w, http.StatusOK, pickFolderResponse{Available: false})
		return
	}
	var req pickFolderRequest
	if r.Body != nil {
		_ = json.NewDecoder(r.Body).Decode(&req)
	}
	initial := expandHome(strings.TrimSpace(req.Initial))
	if initial == "" {
		initial = expandHome("~")
	}
	if initial != "" {
		if info, err := os.Stat(initial); err != nil || !info.IsDir() {
			initial = expandHome("~")
		}
	}

	path, cancelled, err := pickNativeFolder(r.Context(), initial)
	if err != nil {
		writeJSON(w, http.StatusOK, pickFolderResponse{Available: false})
		return
	}
	if cancelled {
		writeJSON(w, http.StatusOK, pickFolderResponse{Available: true, Cancelled: true})
		return
	}
	path = strings.TrimSpace(path)
	if path == "" {
		writeJSON(w, http.StatusOK, pickFolderResponse{Available: true, Cancelled: true})
		return
	}
	writeJSON(w, http.StatusOK, pickFolderResponse{Available: true, Path: filepath.Clean(path)})
}

// isLocalDesktopRequest reports whether the request arrived directly from loopback
// without proxy forwarding headers, indicating the browser is on the server's desktop.
func isLocalDesktopRequest(r *http.Request) bool {
	if r.Header.Get("X-Forwarded-For") != "" || r.Header.Get("X-Forwarded-Host") != "" || r.Header.Get("Forwarded") != "" {
		return false
	}
	return isLoopbackAddr(r.RemoteAddr) && isLoopbackHost(r.Host)
}

func isLoopbackAddr(remoteAddr string) bool {
	host := remoteAddr
	if h, _, err := net.SplitHostPort(remoteAddr); err == nil {
		host = h
	}
	addr, err := netip.ParseAddr(strings.Trim(strings.TrimSpace(host), "[]"))
	return err == nil && addr.Unmap().IsLoopback()
}

func isLoopbackHost(hostport string) bool {
	host := hostport
	if h, _, err := net.SplitHostPort(hostport); err == nil {
		host = h
	}
	host = strings.ToLower(strings.Trim(strings.TrimSpace(host), "[]"))
	if host == "localhost" {
		return true
	}
	addr, err := netip.ParseAddr(host)
	return err == nil && addr.Unmap().IsLoopback()
}

func defaultPickNativeFolder(ctx context.Context, initial string) (string, bool, error) {
	switch runtime.GOOS {
	case "darwin":
		return pickFolderDarwin(ctx, initial)
	case "linux":
		return pickFolderLinux(ctx, initial)
	case "windows":
		return pickFolderWindows(ctx, initial)
	default:
		return "", false, errNativePickerUnavailable
	}
}

func pickFolderDarwin(ctx context.Context, initial string) (string, bool, error) {
	if _, err := exec.LookPath("osascript"); err != nil {
		return "", false, errNativePickerUnavailable
	}
	var cmd *exec.Cmd
	if initial != "" {
		script := "on run argv\nPOSIX path of (choose folder with prompt \"Choose a project folder\" default location (POSIX file (item 1 of argv)))\nend run"
		cmd = exec.CommandContext(ctx, "osascript", "-e", script, "--", initial)
	} else {
		script := "POSIX path of (choose folder with prompt \"Choose a project folder\")"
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

func pickFolderLinux(ctx context.Context, initial string) (string, bool, error) {
	if os.Getenv("DISPLAY") == "" && os.Getenv("WAYLAND_DISPLAY") == "" {
		return "", false, errNativePickerUnavailable
	}
	if _, err := exec.LookPath("zenity"); err == nil {
		args := []string{"--file-selection", "--directory", "--title=Choose a project folder"}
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
		out, err := exec.CommandContext(ctx, "kdialog", "--getexistingdirectory", start, "--title", "Choose a project folder").Output()
		if err != nil {
			var exit *exec.ExitError
			if errors.As(err, &exit) && exit.ExitCode() == 1 {
				return "", true, nil
			}
			return "", false, err
		}
		return strings.TrimSuffix(string(out), "\n"), false, nil
	}
	return "", false, errNativePickerUnavailable
}

func pickFolderWindows(ctx context.Context, initial string) (string, bool, error) {
	ps, err := exec.LookPath("powershell.exe")
	if err != nil {
		return "", false, errNativePickerUnavailable
	}
	script := `
$ErrorActionPreference = 'Stop'
Add-Type -AssemblyName System.Windows.Forms
[Console]::InputEncoding = [Text.UTF8Encoding]::new($false)
[Console]::OutputEncoding = [Text.UTF8Encoding]::new($false)
$req = [Console]::In.ReadToEnd() | ConvertFrom-Json
$dlg = New-Object System.Windows.Forms.FolderBrowserDialog
$dlg.Description = 'Choose a project folder'
$dlg.ShowNewFolderButton = $true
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
	data, err := json.Marshal(pickFolderRequest{Initial: initial})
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
