package agent

import (
	"testing"

	"chaski/internal/config"
)

// Plan mode reads documents through a plugin but lets no plugin write.
func TestPlanModeAllowsOnlyReadOnlyPluginTools(t *testing.T) {
	for _, tc := range []struct {
		name string
		spec config.ToolSpec
		want bool
	}{
		{"read-only plugin tool", config.ToolSpec{Handler: "exec", PluginID: "office", ReadOnly: true}, true},
		{"plugin tool that says nothing", config.ToolSpec{Handler: "exec", PluginID: "office"}, false},
		{"plugin tool that writes a file", config.ToolSpec{Handler: "exec", PluginID: "office", ReadOnly: true, Writes: "path"}, false},
		{"command tool outside a plugin", config.ToolSpec{Handler: "exec", ReadOnly: true}, false},
		{"read-only MCP tool", config.ToolSpec{Handler: "mcp", ReadOnly: true}, true},
		{"other MCP tool", config.ToolSpec{Handler: "mcp"}, false},
	} {
		if got := isPlanAllowed(tc.spec); got != tc.want {
			t.Errorf("%s: allowed = %v, want %v", tc.name, got, tc.want)
		}
	}
}
