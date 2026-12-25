package plugins

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const deskManifest = `{"env":["DESK_HOST","DESK_TOKEN"],
	"mcp":{"url":"http://${DESK_HOST}:9000/mcp","headers":{"Authorization":"Bearer ${DESK_TOKEN}","Accept-Language":"en-US,en;q=0.5"}},
	"network":["wss://${DESK_HOST}:6080","https://fixed.example"]}`

func accessOf(t *testing.T, m *Manager, id string) Access {
	t.Helper()
	for _, s := range listed(t, m) {
		if s.ID == id {
			if s.Error != "" || s.Access == nil {
				t.Fatalf("%+v", s)
			}
			return *s.Access
		}
	}
	t.Fatalf("no plugin %s", id)
	return Access{}
}

func TestAccessWaitsForApproval(t *testing.T) {
	unset(t, "DESK_HOST")
	unset(t, "DESK_TOKEN")
	home := t.TempDir()
	dotEnv := func(host, token string) {
		writeFile(t, filepath.Join(home, ".env"), "DESK_HOST="+host+"\nDESK_TOKEN="+token+"\n", 0o600)
	}
	dotEnv("desk.local", "tok-123456789")
	install(t, home, "desk", map[string]string{"plugin.json": deskManifest, "ui/index.html": "x", "tools/go.json": tool("go")})
	m := manager(t, home)
	changes := 0
	m.OnChange = func() { changes++ }
	network := func() []string {
		t.Helper()
		_, _, n, err := m.UIHTML("desk")
		if err != nil {
			t.Fatal(err)
		}
		return n
	}

	a := accessOf(t, m, "desk")
	if !a.Pending || a.MCP != "http://desk.local:9000/mcp" || !slices.Equal(a.Network, []string{"wss://desk.local:6080", "https://fixed.example"}) || !slices.Equal(a.Sends, []string{"DESK_TOKEN"}) {
		t.Fatalf("%+v", a)
	}
	if len(m.MCPServers()) != 0 || len(network()) != 0 || len(m.Tools()) != 1 {
		t.Fatal("requests must stay off, and the rest must work, until they are approved")
	}

	// Only what was shown can be approved.
	for _, g := range []Grant{{MCP: "http://desk.local:9001/mcp"}, {Network: []string{"wss://evil.example"}}} {
		if err := m.Update("desk", nil, &g); !errors.Is(err, ErrNotRequested) {
			t.Fatalf("%+v: %v", g, err)
		}
	}
	if err := m.Update("desk", nil, &Grant{MCP: a.MCP, Network: a.Network}); err != nil {
		t.Fatal(err)
	}
	if a = accessOf(t, m, "desk"); a.Pending || len(network()) != 2 {
		t.Fatalf("%+v", a)
	}
	if s := m.MCPServers()["desk"]; s.URL != a.MCP || s.Headers["Authorization"] != "Bearer tok-123456789" {
		t.Fatalf("%+v", s)
	}
	raw, _ := os.ReadFile(m.statePath())
	if strings.Contains(string(raw), "tok-123456789") || !strings.Contains(string(raw), "wss://desk.local:6080") {
		t.Fatalf("state.json: %s", raw)
	}
	if secrets := m.Secrets(); !slices.Contains(secrets, "Bearer tok-123456789") || slices.Contains(secrets, "en-US,en;q=0.5") {
		t.Fatalf("%q", secrets)
	}

	// A new token needs no approval, but the server has to be connected again.
	before := changes
	dotEnv("desk.local", "tok-987654321")
	if accessOf(t, m, "desk").Pending || m.MCPServers()["desk"].Headers["Authorization"] != "Bearer tok-987654321" || changes != before+1 {
		t.Fatalf("after a new token: %d changes", changes-before)
	}

	// A new address does; what did not change stays approved, also after a restart.
	dotEnv("other.local", "tok-987654321")
	m = manager(t, home)
	if a = accessOf(t, m, "desk"); !a.Pending || a.Approved.MCP != "" || !slices.Equal(network(), []string{"https://fixed.example"}) || len(m.MCPServers()) != 0 {
		t.Fatalf("%+v", a)
	}
	dotEnv("desk.local", "tok-987654321")
	if accessOf(t, m, "desk").Pending {
		t.Fatal("the approved addresses are back")
	}

	if err := m.SetEnabled("desk", false); err != nil || len(m.MCPServers()) != 0 {
		t.Fatalf("a plugin that is off keeps its server: %v", err)
	}
	if err := m.SetEnabled("desk", true); err != nil || len(m.MCPServers()) != 1 {
		t.Fatalf("turning a plugin on again forgot its approval: %v", err)
	}
	m.NoNetwork = true
	if a = accessOf(t, m, "desk"); len(network()) != 0 || len(a.Network) != 0 || a.Pending || !strings.Contains(a.Problem, "managed") {
		t.Fatalf("a managed instance lets pages out: %+v", a)
	}
	m.NoNetwork = false

	if err := m.Update("desk", nil, &Grant{}); err != nil || !accessOf(t, m, "desk").Pending {
		t.Fatalf("access cannot be taken back: %v", err)
	}
	if err := m.Update("desk", nil, &Grant{MCP: "http://desk.local:9000/mcp"}); err != nil {
		t.Fatal(err)
	}
	if err := m.Uninstall("desk"); err != nil {
		t.Fatal(err)
	}
	install(t, home, "desk", map[string]string{"plugin.json": deskManifest})
	if a = accessOf(t, m, "desk"); a.Approved.MCP != "" {
		t.Fatalf("a removed plugin is still approved: %+v", a)
	}
}

func TestMissingVariablesOnlyStopAccess(t *testing.T) {
	unset(t, "DESK_HOST")
	unset(t, "DESK_TOKEN")
	home := t.TempDir()
	install(t, home, "desk", map[string]string{"plugin.json": deskManifest, "tools/go.json": tool("go")})
	m := manager(t, home)
	a := accessOf(t, m, "desk")
	if a.MCP != "" || !slices.Equal(a.Network, []string{"https://fixed.example"}) || !strings.Contains(a.Problem, "DESK_HOST, DESK_TOKEN") || len(m.Tools()) != 1 {
		t.Fatalf("%+v", a)
	}
	writeFile(t, filepath.Join(home, ".env"), "DESK_HOST=a.example/x\nDESK_TOKEN=t\n", 0o600)
	if a = accessOf(t, m, "desk"); len(a.Network) != 1 || !strings.Contains(a.Problem, "Check DESK_HOST") {
		t.Fatalf("a value that is no host got through: %+v", a)
	}
}

func TestBadRequestsAreRefused(t *testing.T) {
	for _, bad := range []string{
		`"network":["*"]`, `"network":["https://*.example.com"]`, `"network":["https://a.example/path"]`, `"network":["https://a.example/"]`,
		`"network":["https://u:p@a.example"]`, `"network":["https://a.example; script-src *"]`, `"network":["https://a.example\" x=\""]`,
		`"network":["https://a.example:0"]`, `"network":["https://a.example:70000"]`, `"network":["https:"]`, `"network":["ftp://a.example"]`,
		`"network":["a.example"]`, `"network":["https://a.example\nhttps://b.example"]`, `"network":["https://${OTHER}"]`, `"network":[""]`,
		`"env":["X_TOKEN"],"network":["https://${X_TOKEN}.example"]`,
		`"mcp":{"url":"ftp://a.example"}`, `"mcp":{"url":"http://u:p@a.example"}`, `"mcp":{"url":""}`, `"mcp":{"url":"http://a.example/?t=${X_TOKEN}"}`,
		`"env":["X_TOKEN"],"mcp":{"url":"http://a.example/?t=${X_TOKEN}"}`, `"mcp":{"url":"http://a.example","headers":{"A":"${LITELLM_API_KEY}"}}`,
	} {
		home := t.TempDir()
		install(t, home, "p", map[string]string{"plugin.json": "{" + bad + "}"})
		if s := listed(t, manager(t, home))[0]; s.Error == "" {
			t.Errorf("%s was accepted: %+v", bad, s.Access)
		}
	}
	for in, want := range map[string]string{"WSS://Desk.Local:6080": "wss://desk.local:6080", "http://127.0.0.1:80": "http://127.0.0.1:80"} {
		if got, err := origin(in); got != want || err != nil {
			t.Errorf("origin(%q) = %q, %v", in, got, err)
		}
	}
}
