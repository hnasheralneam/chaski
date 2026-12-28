package api

import (
	"errors"
	"net"
	"net/http"
	"net/netip"
	"strings"
)

const maxBodyBytes = 16 << 20

// guard rejects requests that other websites make through the user's browser. The API can run shell commands,
// so this matters most when no token is set.
func (s *Server) guard(next http.Handler) http.Handler {
	csrf := http.NewCrossOriginProtection()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.cfg.AuthToken() == "" && !isPrivateHost(r.Host) {
			writeErr(w, http.StatusForbidden, errors.New("set AUTH_TOKEN to serve Chaski under a public host name"))
			return
		}
		if err := csrf.Check(r); err != nil {
			writeErr(w, http.StatusForbidden, err)
			return
		}
		if r.URL.Path != backupImportPath { // goes to disk as it arrives, and may be large
			r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
		}
		next.ServeHTTP(w, r)
	})
}

// isPrivateHost accepts private and local addresses: names public DNS cannot point here and IPs that are not
// routable on the internet. This stops DNS rebinding, where an attacker's domain resolves to this machine and so
// passes every same-origin check.
func isPrivateHost(hostport string) bool {
	host := hostport
	if h, _, err := net.SplitHostPort(hostport); err == nil {
		host = h
	}
	host = strings.ToLower(strings.Trim(strings.TrimSpace(host), "[]"))
	if host == "" {
		return false
	}
	if addr, err := netip.ParseAddr(host); err == nil {
		addr = addr.Unmap()
		if addr.IsLoopback() || addr.IsPrivate() || addr.IsLinkLocalUnicast() || addr.IsLinkLocalMulticast() || addr.IsUnspecified() {
			return true
		}
		if addr.Is4() {
			b := addr.As4()
			return b[0] == 100 && b[1] >= 64 && b[1] <= 127 // Tailscale and other carrier-grade NAT networks
		}
		return false
	}
	if !strings.Contains(host, ".") {
		return true
	}
	for _, suffix := range []string{".localhost", ".local", ".lan", ".internal", ".home.arpa", ".ts.net"} {
		if strings.HasSuffix(host, suffix) {
			return true
		}
	}
	return false
}
