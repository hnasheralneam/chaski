package tools

import (
	"encoding/json"
	"testing"

	"chaski/internal/config"
)

func TestResolveGateways(t *testing.T) {
	r := &Registry{}
	specs := []config.ToolSpec{
		{Name: "wiki_read", Handler: "builtin"},
		{Name: "wiki_write", Handler: "builtin"},
		{Name: "session_search", Handler: "builtin"},
		{Name: "web_search", Handler: "builtin"},
		{Name: "infra_status", Handler: "exec", PluginID: "infra"},
		{Name: "mcp__blender", Handler: "mcp"},
	}

	// wiki(action=read) -> wiki_read
	spec, _, err := r.Resolve(specs, "wiki", json.RawMessage(`{"action":"read","slug":"user"}`))
	if err != nil || spec.Name != "wiki_read" {
		t.Fatalf("wiki read resolve = (%s, %v)", spec.Name, err)
	}

	// session(action=search) -> session_search
	spec, _, err = r.Resolve(specs, "session", json.RawMessage(`{"action":"search","query":"foo"}`))
	if err != nil || spec.Name != "session_search" {
		t.Fatalf("session search resolve = (%s, %v)", spec.Name, err)
	}

	// use_tool(describe) -> read-only use_tool
	spec, _, err = r.Resolve(specs, UseToolName, json.RawMessage(`{"describe":["web_search","infra_status"]}`))
	if err != nil || spec.Name != UseToolName || !spec.ReadOnly {
		t.Fatalf("use_tool describe resolve = (%+v, %v)", spec, err)
	}

	// use_tool(tool=infra_status) -> infra_status with unwrapped arguments
	spec, args, err := r.Resolve(specs, UseToolName, json.RawMessage(`{"tool":"infra_status","arguments":{"host":"pve1"}}`))
	if err != nil || spec.Name != "infra_status" || string(args) != `{"host":"pve1"}` {
		t.Fatalf("use_tool call resolve = (%s, %s, %v)", spec.Name, args, err)
	}

	// use_tool(tool=mcp__blender) chains into ResolveMCP
	r.ResolveMCP = func(s config.ToolSpec, raw json.RawMessage) (config.ToolSpec, json.RawMessage, error) {
		return config.ToolSpec{Name: "mcp__blender__render", Handler: "mcp", ReadOnly: true}, raw, nil
	}
	spec, _, err = r.Resolve(specs, UseToolName, json.RawMessage(`{"tool":"mcp__blender","arguments":{"tool":"render","arguments":{}}}`))
	if err != nil || spec.Name != "mcp__blender__render" || !spec.ReadOnly {
		t.Fatalf("use_tool mcp resolve = (%+v, %v)", spec, err)
	}
}
