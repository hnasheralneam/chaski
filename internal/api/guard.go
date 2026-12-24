package api

import (
	"errors"
	"net"
	"net/http"
	"strings"
)

const maxBodyBytes = 16 << 20

// guard rejects requests that other websites make through the user's browser. The API can run shell commands,
// so this matters most when no token is set.
func (s *Server) guard(next http.Handler) http.Handler {
	csrf := http.NewCrossOriginProtection()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.cfg.Server.AuthToken == "" && !isPrivateHost(r.Host) {
			writeErr(w, http.StatusForbidden, errors.New("set AUTH_TOKEN to serve Chaski under a public host name"))
			return
		}
		if err := csrf.Check(r); err != nil {
			writeErr(w, http.StatusForbidden, err)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
		next.ServeHTTP(w, r)
	})
}

// isPrivateHost accepts names that public DNS cannot point here. This stops DNS rebinding, where an attacker's
// domain resolves to this machine and so passes every same-origin check.
func isPrivateHost(hostport string) bool {
	host := hostport
	if h, _, err := net.SplitHostPort(hostport); err == nil {
		host = h
	}
	host = strings.ToLower(strings.Trim(host, "[]"))
	if net.ParseIP(host) != nil || !strings.Contains(host, ".") {
		return true
	}
	for _, suffix := range []string{".localhost", ".local", ".lan", ".internal", ".home.arpa", ".ts.net"} {
		if strings.HasSuffix(host, suffix) {
			return true
		}
	}
	return false
}
