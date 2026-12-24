package config

import (
	"os"
	"path/filepath"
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
