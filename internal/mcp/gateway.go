package mcp

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"chaski/internal/config"
	"chaski/internal/store"
	"chaski/internal/tools"
)

// The model sees one tool per server instead of every tool's schema. It names the tools, describes them on request,
// and runs them, so a server's size barely affects the request header and the header never changes during a session.

const toolPrefix = "mcp__"

var gatewayParams = json.RawMessage(`{"properties":{` +
	`"arguments":{"description":"Arguments for tool, matching its described parameters","type":"object"},` +
	`"describe":{"description":"Names of tools to describe, with their parameters","items":{"type":"string"},"type":"array"},` +
	`"tool":{"description":"Name of the tool to run","type":"string"}},"type":"object"}`)

type gatewayArgs struct {
	Describe  []string        `json:"describe"`
	Tool      string          `json:"tool"`
	Arguments json.RawMessage `json:"arguments"`
}

// gatewayServer returns the server a gateway tool stands for. Server names have no underscores, so a gateway's name
// is never that of a server's own tool.
func gatewayServer(tool string) (string, bool) {
	server, ok := strings.CutPrefix(tool, toolPrefix)
	return server, ok && !strings.Contains(server, "__")
}

// toolNames lists the server's own names for its tools, sorted so that the request header stays the same.
func (c *conn) toolNames() []string {
	names := []string{}
	for _, r := range c.remote {
		names = append(names, r)
	}
	slices.Sort(names)
	return names
}

func (c *conn) spec(tool string) (config.ToolSpec, bool) {
	i := slices.IndexFunc(c.specs, func(s config.ToolSpec) bool { return c.remote[s.Name] == tool || s.Name == tool })
	if i < 0 {
		return config.ToolSpec{}, false
	}
	return c.specs[i], true
}

// pluginID ties a plugin's server to the plugin, so that its rules apply and its calls end when it is turned off.
func (c *conn) pluginID(name string) string {
	if c.server.plugin {
		return name
	}
	return ""
}

// Tools returns one gateway tool for every connected server that has tools.
func (m *Manager) Tools() []config.ToolSpec {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []config.ToolSpec
	for name, c := range m.conns {
		if len(c.specs) == 0 {
			continue
		}
		out = append(out, config.ToolSpec{
			PluginID: c.pluginID(name),
			Name:     toolPrefix + name, Handler: "mcp", Parameters: gatewayParams,
			Description: fmt.Sprintf("Tools of the MCP server %q. Before using one for the first time, pass its name in describe to get its parameters. "+
				"Then run it with tool and arguments. Without arguments, this lists what each tool does. Tools: %s", name, strings.Join(c.toolNames(), ", ")),
		})
	}
	return out
}

// Resolve turns a call to a gateway into the call it stands for, so that approvals judge the server's own tool.
// Descriptions stay calls to the gateway, which change nothing. Other calls are returned as they are.
func (m *Manager) Resolve(spec config.ToolSpec, raw json.RawMessage) (config.ToolSpec, json.RawMessage, error) {
	server, ok := gatewayServer(spec.Name)
	if !ok {
		return spec, raw, nil
	}
	a, err := parseGatewayArgs(raw)
	if err != nil {
		return spec, raw, err
	}
	if a.Tool == "" {
		if len(a.Arguments) > 0 {
			return spec, raw, fmt.Errorf("pass the name of the tool to run in \"tool\"")
		}
		spec.ReadOnly = true
		return spec, raw, nil
	}
	if len(a.Describe) > 0 {
		return spec, raw, fmt.Errorf("pass either describe or tool, not both")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	c := m.conns[server]
	if c == nil || len(c.specs) == 0 {
		return spec, raw, fmt.Errorf("the MCP server %s is not connected", server)
	}
	inner, ok := c.spec(a.Tool)
	if !ok {
		return spec, raw, fmt.Errorf("%s has no tool %q. Its tools: %s", server, a.Tool, strings.Join(c.toolNames(), ", "))
	}
	return inner, a.Arguments, nil
}

func parseGatewayArgs(raw json.RawMessage) (gatewayArgs, error) {
	var a gatewayArgs
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &a); err != nil {
			return a, fmt.Errorf("invalid arguments: %w", err)
		}
	}
	// Some models send the nested object as a string.
	var text string
	if json.Unmarshal(a.Arguments, &text) == nil && text != "" {
		a.Arguments = json.RawMessage(text)
	}
	if string(a.Arguments) == "null" || string(a.Arguments) == `""` {
		a.Arguments = nil
	}
	if a.Tool != "" && a.Arguments == nil {
		a.Arguments = json.RawMessage("{}")
	}
	if a.Arguments != nil {
		var object map[string]json.RawMessage
		if err := json.Unmarshal(a.Arguments, &object); err != nil {
			return a, fmt.Errorf("\"arguments\" must be a JSON object")
		}
	}
	return a, nil
}

// describe answers a gateway call that runs nothing: full descriptions of the named tools, or a line about each.
func (m *Manager) describe(server string, raw json.RawMessage) (tools.Output, error) {
	a, err := parseGatewayArgs(raw)
	if err != nil {
		return tools.Output{}, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	c := m.conns[server]
	if c == nil || len(c.specs) == 0 {
		return tools.Output{}, fmt.Errorf("the MCP server %s is not connected", server)
	}
	var out []string
	if len(a.Describe) == 0 {
		for _, name := range c.toolNames() {
			spec, _ := c.spec(name)
			line, _, _ := strings.Cut(strings.TrimSpace(spec.Description), "\n")
			out = append(out, name+": "+store.Truncate(line, 200))
		}
		return tools.Output{Text: strings.Join(out, "\n")}, nil
	}
	for _, name := range a.Describe {
		spec, ok := c.spec(name)
		if !ok {
			out = append(out, fmt.Sprintf("%s: no such tool. The tools are: %s", name, strings.Join(c.toolNames(), ", ")))
			continue
		}
		out = append(out, fmt.Sprintf("%s: %s\nParameters: %s", c.remote[spec.Name], strings.TrimSpace(spec.Description), spec.Parameters))
	}
	return tools.Output{Text: strings.Join(out, "\n\n")}, nil
}
