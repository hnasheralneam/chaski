package plugins

import (
	"errors"
	"fmt"
	"maps"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"chaski/internal/config"
	"chaski/internal/mcp"
)

// A plugin can ask for an MCP server and for its page to connect to other addresses. Both stay off until the user has
// approved the exact addresses, and an address that changes has to be approved again.

// MCPRequest is the MCP server a plugin declares. Its values may use ${NAME} for variables listed in env.
type MCPRequest struct {
	URL     string            `json:"url"`
	Headers map[string]string `json:"headers,omitempty"`
}

// Grant is what the user approved for a plugin.
type Grant struct {
	MCP     string   `json:"mcp,omitempty"`
	Network []string `json:"network,omitempty"`
}

func (g Grant) empty() bool { return g.MCP == "" && len(g.Network) == 0 }

// Access describes a plugin's requests to the user.
type Access struct {
	MCP string `json:"mcp,omitempty"`
	// Sends lists the variables whose values go to the MCP server.
	Sends    []string `json:"sends"`
	Network  []string `json:"network"`
	Approved Grant    `json:"approved"`
	// Pending means that something is waiting for approval.
	Pending bool `json:"pending"`
	// Problem says why a request cannot be granted as it is.
	Problem    string `json:"problem,omitempty"`
	MCPState   string `json:"mcp_state,omitempty"` // as in mcp.Status
	MCPProblem string `json:"mcp_problem,omitempty"`
}

// access holds a plugin's requests with the variables filled in.
type access struct {
	asks     bool
	mcp      string
	headers  map[string]string
	sent     []string // variables used in headers
	secrets  []string // values that must not show up elsewhere
	network  []string
	problems []string
}

// ErrNotRequested is returned for approving something the plugin does not ask for, or no longer does.
var ErrNotRequested = errors.New("does not ask for this access any more; look at its request again")

const maxNetwork = 10

var (
	originPattern  = regexp.MustCompile(`^(https?|wss?)://([a-z0-9](?:[a-z0-9.-]*[a-z0-9])?)(?::([0-9]{1,5}))?$`)
	varNamePattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
)

// origin checks an address for a page's policy. Only what cannot be misread there gets through: no wildcards, paths,
// or credentials. A policy cannot name an IPv6 address either.
func origin(raw string) (string, error) {
	raw = strings.ToLower(strings.TrimSpace(raw))
	m := originPattern.FindStringSubmatch(raw)
	if m != nil && m[3] != "" {
		if port, _ := strconv.Atoi(m[3]); port < 1 || port > 65535 {
			m = nil
		}
	}
	if m == nil {
		return "", fmt.Errorf("network address %q must be just a scheme (http, https, ws, or wss), a host, and an optional port", raw)
	}
	return raw, nil
}

func mcpAddress(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "http" && u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Fragment != "" {
		return "", fmt.Errorf("MCP server address %q must be an http or https URL without a user name or password", raw)
	}
	return raw, nil
}

// resolveAccess reads a plugin's requests. An error is the plugin's own mistake. What only the user's variables can fix
// becomes a problem, and the rest of the plugin still works.
func resolveAccess(m Manifest, env map[string]string) (access, error) {
	a := access{asks: m.MCP != nil || len(m.Network) > 0}
	var used []string // variables in the text expanded last
	var missing []string
	expand := func(raw string) (text string, err error) {
		used = nil
		gap := false
		text = os.Expand(raw, func(name string) string {
			if !varNamePattern.MatchString(name) || !slices.ContainsFunc(m.Env, func(e string) bool { return strings.TrimSpace(e) == name }) {
				err = errors.Join(err, fmt.Errorf("${%s} is not listed in env", name))
				return ""
			}
			used = append(used, name)
			if env[name] == "" {
				gap = true
				if !slices.Contains(missing, name) {
					missing = append(missing, name)
				}
			}
			return env[name]
		})
		if gap {
			text = ""
		}
		return text, err
	}
	// address expands and checks an address. The user sees and approves it in full, so it must hold no secret.
	address := func(raw string, check func(string) (string, error)) (string, error) {
		text, err := expand(raw)
		if err != nil {
			return "", err
		}
		for _, name := range used {
			if config.IsSecretName(name) {
				return "", fmt.Errorf("${%s} looks like a secret; use it in the headers of mcp, not in an address", name)
			}
		}
		if text == "" && len(used) > 0 {
			return "", nil
		}
		checked, err := check(text)
		if err != nil && len(used) > 0 {
			a.problems = append(a.problems, fmt.Sprintf("Check %s: %v.", strings.Join(used, " and "), err))
			return "", nil
		}
		return checked, err
	}

	if m.MCP != nil {
		addr, err := address(m.MCP.URL, mcpAddress)
		if err != nil {
			return a, fmt.Errorf("mcp: %w", err)
		}
		a.headers = map[string]string{}
		complete := true
		for _, k := range slices.Sorted(maps.Keys(m.MCP.Headers)) {
			v, err := expand(m.MCP.Headers[k])
			if err != nil {
				return a, fmt.Errorf("mcp header %s: %w", k, err)
			}
			a.sent = append(a.sent, used...)
			if v == "" && len(used) > 0 {
				complete = false
				continue
			}
			a.headers[k] = v
			if config.IsSecretName(k) || strings.Contains(strings.ToLower(k), "cookie") || slices.ContainsFunc(used, config.IsSecretName) {
				a.secrets = append(a.secrets, v)
				if _, token, ok := strings.Cut(v, " "); ok {
					a.secrets = append(a.secrets, strings.TrimSpace(token))
				}
			}
		}
		slices.Sort(a.sent)
		a.sent = slices.Compact(a.sent)
		if complete {
			a.mcp = addr
		}
	}
	if len(m.Network) > maxNetwork {
		return a, fmt.Errorf("network lists more than %d addresses", maxNetwork)
	}
	for _, raw := range m.Network {
		addr, err := address(raw, origin)
		if err != nil {
			return a, err
		}
		if addr != "" && !slices.Contains(a.network, addr) {
			a.network = append(a.network, addr)
		}
	}
	if len(missing) > 0 {
		a.problems = append(a.problems, "Set "+strings.Join(missing, ", ")+" in .env.")
	}
	return a, nil
}

// covers checks that a grant holds nothing the plugin does not ask for now, so that nobody approves an address other
// than the one they were shown.
func (a access) covers(g Grant) error {
	ok := g.MCP == "" || g.MCP == a.mcp
	for _, n := range g.Network {
		ok = ok && slices.Contains(a.network, n)
	}
	if !ok {
		return fmt.Errorf("the plugin %w", ErrNotRequested)
	}
	return nil
}

// grantedLocked returns the part of a plugin's requests that is approved.
func (m *Manager) grantedLocked(p *loaded) Grant {
	approved := m.state.approved[p.id]
	g := Grant{Network: []string{}}
	if p.access.mcp == approved.MCP {
		g.MCP = p.access.mcp
	}
	for _, n := range p.access.network {
		if !m.NoNetwork && slices.Contains(approved.Network, n) {
			g.Network = append(g.Network, n)
		}
	}
	return g
}

func (m *Manager) accessLocked(p *loaded) *Access {
	a := p.access
	if !a.asks {
		return nil
	}
	out := &Access{MCP: a.mcp, Sends: append([]string{}, a.sent...), Network: append([]string{}, a.network...), Approved: m.grantedLocked(p)}
	problems := slices.Clone(a.problems)
	if m.NoNetwork && len(p.manifest.Network) > 0 {
		out.Network = []string{}
		problems = append(problems, "On a managed instance, plugin pages cannot connect to other addresses.")
	}
	out.Problem = strings.Join(problems, " ")
	out.Pending = out.MCP != out.Approved.MCP || len(out.Network) != len(out.Approved.Network)
	return out
}

// MCPServers returns the approved MCP servers of the plugins that are on, by plugin ID.
func (m *Manager) MCPServers() map[string]mcp.Server {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := map[string]mcp.Server{}
	for id, p := range m.plugins {
		if addr := m.grantedLocked(p).MCP; addr != "" && m.on(p) {
			out[id] = mcp.PluginServer(addr, maps.Clone(p.access.headers))
		}
	}
	return out
}
