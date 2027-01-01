package api

import (
	"encoding/json"
	"net/http"
	"net/netip"
	"net"
	"os"
	"path/filepath"
	"strings"

	"chaski/internal/folderpick"
)

var errNativePickerUnavailable = folderpick.ErrUnavailable

// pickNativeFolder opens the OS folder selector and returns (path, cancelled, err).
// It is a variable so tests can substitute a fake picker.
var pickNativeFolder = folderpick.Pick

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
