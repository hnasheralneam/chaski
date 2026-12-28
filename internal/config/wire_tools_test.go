package config

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestBuildWireToolsCompactsLargeToolset(t *testing.T) {
	specs := []ToolSpec{
		{Name: "read", Description: "Read a file", Handler: "builtin", Parameters: json.RawMessage(`{"type":"object","properties":{"path":{"type":"string"}}}`)},
		{Name: "edit", Description: "Edit a file", Handler: "builtin", Parameters: json.RawMessage(`{"type":"object","properties":{"path":{"type":"string"}}}`)},
		{Name: "write", Description: "Write a file", Handler: "builtin", Parameters: json.RawMessage(`{"type":"object","properties":{"path":{"type":"string"}}}`)},
		{Name: "execute", Description: "Run a command", Handler: "builtin", Parameters: json.RawMessage(`{"type":"object","properties":{"command":{"type":"string"}}}`)},
		{Name: "glob", Description: "Find files", Handler: "builtin", Parameters: json.RawMessage(`{"type":"object","properties":{"pattern":{"type":"string"}}}`)},
		{Name: "grep", Description: "Search files", Handler: "builtin", Parameters: json.RawMessage(`{"type":"object","properties":{"pattern":{"type":"string"}}}`)},
		{Name: "question", Description: "Ask user", Handler: "builtin", Parameters: json.RawMessage(`{"type":"object","properties":{}}`)},
		{Name: "wiki_list", Description: "List wiki", Handler: "builtin", Parameters: json.RawMessage(`{"type":"object","properties":{}}`)},
		{Name: "wiki_read", Description: "Read wiki", Handler: "builtin", Parameters: json.RawMessage(`{"type":"object","properties":{}}`)},
		{Name: "wiki_write", Description: "Write wiki", Handler: "builtin", Parameters: json.RawMessage(`{"type":"object","properties":{}}`)},
		{Name: "session_search", Description: "Search sessions", Handler: "builtin", Parameters: json.RawMessage(`{"type":"object","properties":{}}`)},
		{Name: "session_read", Description: "Read session", Handler: "builtin", Parameters: json.RawMessage(`{"type":"object","properties":{}}`)},
		{Name: "web_search", Description: "Search web", Handler: "builtin", Parameters: json.RawMessage(`{"type":"object","properties":{}}`)},
		{Name: "schedule", Description: "Schedule", Handler: "builtin", Parameters: json.RawMessage(`{"type":"object","properties":{}}`)},
		{Name: "infra_status", Description: "Infra status", Handler: "exec", PluginID: "infra", Parameters: json.RawMessage(`{"type":"object","properties":{}}`)},
		{Name: "mcp__blender", Description: "Blender MCP", Handler: "mcp", Parameters: json.RawMessage(`{"type":"object","properties":{}}`)},
	}

	h, err := newHeader("Be concise.", specs)
	if err != nil {
		t.Fatal(err)
	}
	// RequestHeader.Tools retains every full ToolSpec.
	if len(h.Tools) != len(specs) {
		t.Fatalf("expected %d full ToolSpecs, got %d", len(specs), len(h.Tools))
	}
	// Wire ToolsJSON has 7 core + wiki + session + use_tool = 10 tools.
	var wire []struct {
		Function struct {
			Name        string `json:"name"`
			Description string `json:"description"`
		} `json:"function"`
	}
	if err := json.Unmarshal(h.ToolsJSON, &wire); err != nil {
		t.Fatal(err)
	}
	if len(wire) != 10 {
		t.Fatalf("expected 10 wire tools, got %d: %+v", len(wire), wire)
	}
	var useToolDesc string
	for _, w := range wire {
		if w.Function.Name == "use_tool" {
			useToolDesc = w.Function.Description
		}
	}
	for _, want := range []string{"web_search", "schedule", "infra(infra_status)", "mcp__blender"} {
		if !strings.Contains(useToolDesc, want) {
			t.Fatalf("expected use_tool description to mention %q, got: %s", want, useToolDesc)
		}
	}
}
