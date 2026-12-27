package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestRedactReplacesEveryFormOfEverySecret(t *testing.T) {
	c := &Config{
		Database: DatabaseConfig{DSN: "postgres://u:hunter2pass@db/x"},
		LiteLLM:  LiteLLMConfig{APIKey: "tok/with space+plus"},
	}
	got := c.Redact("dsn postgres://u:hunter2pass@db/x key tok%2Fwith+space%2Bplus")
	if strings.Contains(got, "hunter2pass") || strings.Contains(got, "tok%2Fwith") {
		t.Fatalf("a secret stayed in %q", got)
	}
	if strings.Count(got, "[redacted]") != 2 {
		t.Fatalf("want two redactions, got %q", got)
	}
	// A secret shorter than 8 characters would redact ordinary text, so it is left alone.
	c.Server.AuthToken = "short"
	if got := c.Redact("key short"); got != "key short" {
		t.Fatalf("a short secret was redacted: %q", got)
	}
}

func TestRedactFollowsTheSetOfSecrets(t *testing.T) {
	c := &Config{endpoints: map[string]Endpoint{}}
	c.Server.AuthToken = "token-one-123456"
	if got := c.Redact("a token-one-123456 b"); got != "a [redacted] b" {
		t.Fatalf("got %q", got)
	}
	// A key added to an endpoint joins the redactor.
	c.endpoints["e"] = Endpoint{Name: "E", APIKey: "endpoint-key-two"}
	got := c.Redact("token-one-123456 endpoint-key-two")
	if strings.Contains(got, "token-one") || strings.Contains(got, "endpoint-key-two") {
		t.Fatalf("a new endpoint key was not redacted: %q", got)
	}
	// Plugin and MCP secrets can change without this package being told, so they are read every time.
	c.ExtraSecrets = func() []string { return []string{"plugin-secret-three"} }
	if strings.Contains(c.Redact("x plugin-secret-three"), "plugin-secret-three") {
		t.Fatal("an extra secret was not redacted")
	}
	c.ExtraSecrets = nil
	if got := c.Redact("x plugin-secret-three"); !strings.Contains(got, "plugin-secret-three") {
		t.Fatalf("a secret that is gone must stay in the text: %q", got)
	}
}

func TestSnapshotIsReusedAndCopied(t *testing.T) {
	dir := t.TempDir()
	toolsDir := filepath.Join(dir, "tools")
	if err := os.MkdirAll(toolsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "system_prompt.md"), []byte("Be brief.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	alpha := `{"name":"alpha","description":"A","parameters":{"type":"object"},"handler":"builtin"}`
	if err := os.WriteFile(filepath.Join(toolsDir, "alpha.json"), []byte(alpha), 0o644); err != nil {
		t.Fatal(err)
	}
	c := &Config{Workspace: WorkspaceConfig{ConfigDir: dir}}

	a, err := c.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	b, err := c.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	if a.HeaderHash != b.HeaderHash || string(a.ToolsJSON) != string(b.ToolsJSON) {
		t.Fatal("two snapshots of the same files differ")
	}
	// A caller changing a header it was given must not change the one kept for the next caller.
	b.Tools[0].Parameters[0] = ' '
	b.ToolsJSON[0] = ' '
	a.Tools[0].Parameters[0] = ' '
	a.ToolsJSON[0] = ' '
	again, err := c.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	if again.Tools[0].Parameters[0] != '{' || again.ToolsJSON[0] != '[' {
		t.Fatalf("the cached header changed with the caller's copy: %q, %q", again.Tools[0].Parameters, again.ToolsJSON)
	}

	// Tools offered at run time are part of the header while they are offered, and the memo follows that.
	c.ExtraTools = func() []ToolSpec {
		return []ToolSpec{{Name: "zeta", Description: "Z", Parameters: json.RawMessage(`{"type":"object"}`), Handler: "builtin"}}
	}
	withExtra, err := c.Snapshot()
	if err != nil || !slices.ContainsFunc(withExtra.Tools, func(s ToolSpec) bool { return s.Name == "zeta" }) {
		t.Fatalf("the extra tool is missing: %+v (%v)", withExtra, err)
	}
	c.ExtraTools = nil
	without, err := c.Snapshot()
	if err != nil || slices.ContainsFunc(without.Tools, func(s ToolSpec) bool { return s.Name == "zeta" }) {
		t.Fatalf("the extra tool outlived its source: %+v (%v)", without, err)
	}

	// A changed tool file changes the header.
	if err := os.WriteFile(filepath.Join(toolsDir, "alpha.json"), []byte(strings.Replace(alpha, `"A"`, `"A longer text"`, 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	changed, err := c.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	if changed.HeaderHash == a.HeaderHash {
		t.Fatal("a changed tool file left the header as it was")
	}
}
