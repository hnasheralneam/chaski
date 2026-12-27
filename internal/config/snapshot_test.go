package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadSnapshotDeterministic(t *testing.T) {
	dir := t.TempDir()
	toolsDir := filepath.Join(dir, "tools")
	if err := os.MkdirAll(toolsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "system_prompt.md"), []byte("Be concise.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	toolB := `{"name":"zeta","description":"Z tool","parameters":{"properties":{"b":{"type":"string"},"a":{"type":"integer"}},"type":"object"},"handler":"exec","command":["./bin/z.sh"]}`
	toolA := `{"name":"alpha","description":"A tool","parameters":{"type":"object","properties":{"x":{"type":"string"}}},"handler":"builtin"}`
	if err := os.WriteFile(filepath.Join(toolsDir, "zeta.json"), []byte(toolB), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(toolsDir, "alpha.json"), []byte(toolA), 0o644); err != nil {
		t.Fatal(err)
	}

	h1, err := LoadSnapshot(dir)
	if err != nil {
		t.Fatal(err)
	}
	h2, err := LoadSnapshot(dir)
	if err != nil {
		t.Fatal(err)
	}

	if len(h1.Tools) != 2 || h1.Tools[0].Name != "alpha" || h1.Tools[1].Name != "zeta" {
		t.Fatalf("expected alphabetical tool order, got %+v", h1.Tools)
	}
	if h1.HeaderHash != h2.HeaderHash {
		t.Fatalf("header hash mismatch: %s != %s", h1.HeaderHash, h2.HeaderHash)
	}
	if string(h1.ToolsJSON) != string(h2.ToolsJSON) {
		t.Fatalf("tools_json not byte-identical")
	}

	stripped, err := h1.StripTools("zeta")
	if err != nil {
		t.Fatal(err)
	}
	if len(stripped.Tools) != 1 || stripped.Tools[0].Name != "alpha" {
		t.Fatalf("expected zeta stripped, got %+v", stripped.Tools)
	}
}

func TestWireDescriptionsCapped(t *testing.T) {
	dir := t.TempDir()
	toolsDir := filepath.Join(dir, "tools")
	if err := os.MkdirAll(toolsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "system_prompt.md"), []byte("Be concise.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	longDesc := "This is a deliberately very long tool description that keeps going and going well past the wire description limit so that we can verify it gets trimmed cleanly on the wire while remaining intact in ToolSpec."
	longParam := "This parameter description is also much longer than sixty characters so it should be trimmed on the wire."
	toolJSON := `{"name":"verbose","description":"` + longDesc + `","parameters":{"type":"object","properties":{"x":{"type":"string","description":"` + longParam + `"}}},"handler":"builtin"}`
	if err := os.WriteFile(filepath.Join(toolsDir, "verbose.json"), []byte(toolJSON), 0o644); err != nil {
		t.Fatal(err)
	}
	h, err := LoadSnapshot(dir)
	if err != nil {
		t.Fatal(err)
	}
	// Full description is preserved on ToolSpec for tool_help.
	if h.Tools[0].Description != longDesc {
		t.Fatalf("expected full description preserved on ToolSpec, got %q", h.Tools[0].Description)
	}
	// Wire JSON caps descriptions and includes the (tool_help) hint.
	var wire []struct {
		Function struct {
			Description string `json:"description"`
			Parameters  struct {
				Properties map[string]struct {
					Description string `json:"description"`
				} `json:"properties"`
			} `json:"parameters"`
		} `json:"function"`
	}
	if err := json.Unmarshal(h.ToolsJSON, &wire); err != nil {
		t.Fatal(err)
	}
	gotDesc := wire[0].Function.Description
	gotParam := wire[0].Function.Parameters.Properties["x"].Description
	if len([]rune(gotDesc)) > MaxWireToolDesc || !strings.HasSuffix(gotDesc, " (tool_help)") {
		t.Fatalf("expected capped description with (tool_help), got (%d): %q", len([]rune(gotDesc)), gotDesc)
	}
	if len([]rune(gotParam)) > MaxWireParamDesc || !strings.HasSuffix(gotParam, "…") {
		t.Fatalf("expected capped param description, got (%d): %q", len([]rune(gotParam)), gotParam)
	}
}
