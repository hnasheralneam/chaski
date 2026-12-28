package api

import (
	"errors"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
)

const (
	maxBodyBytes   = 16 << 20
	maxUploadBytes = 100 << 20 // goes to disk as it arrives
)

// guard rejects requests that other websites make through the user's browser. The API can run shell commands,
// so this matters most when no token is set.
func (s *Server) guard(next http.Handler) http.Handler {
	csrf := http.NewCrossOriginProtection()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		xfh := forwardedHost(r)
		if s.cfg.AuthToken() == "" && (!isPrivateHost(r.Host) || (xfh != "" && !isPrivateHost(xfh))) {
			writeErr(w, http.StatusForbidden, errors.New("set AUTH_TOKEN to serve Chaski under a public host name"))
			return
		}
		if err := csrf.Check(r); err != nil {
			// Behind a reverse proxy / tunnel that rewrites Host, accept Origin matching X-Forwarded-Host
			// only when the request arrived from a local/private proxy and Sec-Fetch-Site isn't cross-site.
			if r.Header.Get("Sec-Fetch-Site") != "" || xfh == "" || !isTrustedProxyAddr(r.RemoteAddr) || !originMatchesHost(r.Header.Get("Origin"), xfh) {
				writeErr(w, http.StatusForbidden, err)
				return
			}
		}
		if r.URL.Path != backupImportPath { // goes to disk as it arrives, and may be large
			limit := int64(maxBodyBytes)
			if r.URL.Path == "/api/uploads" {
				limit = maxUploadBytes
			}
			r.Body = http.MaxBytesReader(w, r.Body, limit)
		}
		next.ServeHTTP(w, r)
	})
}

func forwardedHost(r *http.Request) string {
	raw, _, _ := strings.Cut(r.Header.Get("X-Forwarded-Host"), ",")
	host := strings.TrimSpace(raw)
	if host == "" || strings.ContainsAny(host, " \t\r\n/@\\") {
		return ""
	}
	return host
}

func originMatchesHost(origin, host string) bool {
	if origin == "" || host == "" {
		return false
	}
	u, err := url.Parse(origin)
	return err == nil && u.Host != "" && strings.EqualFold(u.Host, host)
}

func isTrustedProxyAddr(remoteAddr string) bool {
	host := remoteAddr
	if h, _, err := net.SplitHostPort(remoteAddr); err == nil {
		host = h
	}
	addr, err := netip.ParseAddr(strings.Trim(strings.TrimSpace(host), "[]"))
	if err != nil {
		return false
	}
	addr = addr.Unmap()
	if addr.IsLoopback() || addr.IsPrivate() || addr.IsLinkLocalUnicast() {
		return true
	}
	if addr.Is4() {
		b := addr.As4()
		return b[0] == 100 && b[1] >= 64 && b[1] <= 127 // Tailscale / CGNAT
	}
	return false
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
