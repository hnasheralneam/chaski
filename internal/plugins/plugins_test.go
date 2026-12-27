package plugins

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"chaski/internal/config"
	"chaski/internal/tools"
)

func writeFile(t *testing.T, path, content string, perm os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), perm); err != nil {
		t.Fatal(err)
	}
}

func listed(t *testing.T, m *Manager) []Summary {
	t.Helper()
	list, err := m.List()
	if err != nil {
		t.Fatal(err)
	}
	return list
}

func TestPluginLifecycleAndExecution(t *testing.T) {
	home := t.TempDir()
	ws := filepath.Join(home, "workspace")
	if err := os.MkdirAll(ws, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(home, ".env"), "DECK_URL=https://nc.example\nDECK_TOKEN=supersecret12345\n", 0o600)

	pDir := filepath.Join(home, "plugins", "deck")
	writeFile(t, filepath.Join(pDir, "plugin.json"), `{
		"name": "Nextcloud Deck",
		"description": "Manage Deck boards",
		"icon": "kanban",
		"nav": "Deck",
		"env": ["DECK_URL", "DECK_TOKEN", "DECK_MISSING"]
	}`, 0o644)
	writeFile(t, filepath.Join(pDir, "ui", "index.html"), `<h1>Deck</h1>`, 0o644)
	writeFile(t, filepath.Join(pDir, "skill.md"), `Use deck_list to inspect boards.`, 0o644)
	writeFile(t, filepath.Join(pDir, "approvals.yaml"), "- action: ask\n  tool: deck_*\n  reason: Changes Deck\n", 0o644)
	writeFile(t, filepath.Join(pDir, "tools", "bin", "echo.sh"),
		"#!/bin/sh\nprintf '{\"url\":\"%s\",\"arg\":\"%s\",\"has_state\":%s}' \"$DECK_URL\" \"$TOOL_ARG_BOARD\" \"$(test -d \"$CHASKI_PLUGIN_STATE_DIR\" && echo true || echo false)\"\n",
		0o755)
	writeFile(t, filepath.Join(pDir, "tools", "deck_list.json"), `{
		"name": "deck_list",
		"description": "List boards",
		"handler": "exec",
		"command": ["./bin/echo.sh"],
		"parameters": {"type":"object","properties":{"board":{"type":"string"}}}
	}`, 0o644)
	writeFile(t, filepath.Join(pDir, "tools", "deck_ui_only.json"), `{
		"name": "deck_ui_only",
		"description": "UI helper",
		"handler": "exec",
		"command": ["./bin/echo.sh"],
		"ui_only": true
	}`, 0o644)

	mgr, err := New(home)
	if err != nil {
		t.Fatal(err)
	}
	list := listed(t, mgr)
	if len(list) != 1 {
		t.Fatalf("expected 1 plugin, got %d", len(list))
	}
	got := list[0]
	if got.ID != "deck" || got.Name != "Nextcloud Deck" || got.Nav != "Deck" || !got.HasUI || !got.HasSkill || !got.Enabled {
		t.Fatalf("unexpected summary: %+v", got)
	}
	if len(got.Tools) != 1 || got.Tools[0] != "deck_list" {
		t.Fatalf("expected only model tool deck_list, got %v", got.Tools)
	}
	if len(got.Actions) != 1 || got.Actions[0] != "deck_ui_only" {
		t.Fatalf("expected ui_only action deck_ui_only, got %v", got.Actions)
	}
	if len(got.MissingEnv) != 1 || got.MissingEnv[0] != "DECK_MISSING" {
		t.Fatalf("expected DECK_MISSING, got %v", got.MissingEnv)
	}

	// Model tools exclude ui_only.
	if mTools := mgr.Tools(); len(mTools) != 1 || mTools[0].Name != "deck_list" {
		t.Fatalf("unexpected model tools: %+v", mTools)
	}
	// Approvals loaded.
	if rules := mgr.Approvals(config.ToolSpec{Name: "deck_list"}); len(rules) != 1 || rules[0].Tool != "deck_*" {
		t.Fatalf("unexpected approvals: %+v", rules)
	}
	// Secrets redact token but not URL.
	secrets := mgr.Secrets()
	if len(secrets) != 1 || secrets[0] != "supersecret12345" {
		t.Fatalf("unexpected secrets: %v", secrets)
	}
	// Context line includes skill path.
	if ctxLine := mgr.ContextLine(); !strings.Contains(ctxLine, "skill.md") || !strings.Contains(ctxLine, "deck") {
		t.Fatalf("unexpected context line: %q", ctxLine)
	}
	// UI HTML loads.
	name, html, _, err := mgr.UIHTML("deck")
	if err != nil || name != "Nextcloud Deck" || html != "<h1>Deck</h1>" {
		t.Fatalf("unexpected UI: name=%q html=%q err=%v", name, html, err)
	}

	// Execute ui_only action with scoped plugin env and relative ./bin/ path.
	spec, env, err := mgr.Action("deck", "deck_ui_only")
	if err != nil {
		t.Fatalf("Action failed: %v", err)
	}
	out, err := tools.RunAction(context.Background(), ws, home, spec, json.RawMessage(`{"board":"inbox"}`), env)
	if err != nil {
		t.Fatalf("RunAction failed: %v", err)
	}
	if out != `{"url":"https://nc.example","arg":"inbox","has_state":true}` {
		t.Fatalf("unexpected exec output: %s", out)
	}

	// Disabling persists and hides tools, UI, and context.
	if err := mgr.SetEnabled("deck", false); err != nil {
		t.Fatalf("SetEnabled(false) failed: %v", err)
	}
	if len(mgr.Tools()) != 0 {
		t.Fatalf("expected no tools when disabled")
	}
	if mgr.ContextLine() != "" {
		t.Fatalf("expected empty context when disabled")
	}
	if _, _, _, err := mgr.UIHTML("deck"); err == nil {
		t.Fatalf("expected UIHTML error when disabled")
	}
	// Reload in a fresh Manager sees persisted disabled state.
	mgr2, err := New(home)
	if err != nil {
		t.Fatal(err)
	}
	if list2 := listed(t, mgr2); len(list2) != 1 || list2[0].Enabled {
		t.Fatalf("expected persisted disabled state, got %+v", list2)
	}
}

func TestPluginUIPathTraversalBlocked(t *testing.T) {
	home := t.TempDir()
	writeFile(t, filepath.Join(home, ".env"), "SECRET=1234567890", 0o600)
	writeFile(t, filepath.Join(home, "plugins", "bad", "plugin.json"), `{"name":"Bad","ui":"../../.env"}`, 0o644)

	mgr, err := New(home)
	if err != nil {
		t.Fatal(err)
	}
	list := listed(t, mgr)
	if len(list) != 1 || list[0].Error == "" || list[0].Enabled {
		t.Fatalf("expected path traversal error, got %+v", list)
	}
	if _, _, _, err := mgr.UIHTML("bad"); err == nil {
		t.Fatalf("expected UIHTML to fail for traversal path")
	}
}

// The stamp is taken before the files are read, so that an edit made during a load is read by the next reload. The
// variables of a plugin become part of the stamp only once it is loaded, so the first reload after the start reads
// once more; the one after that finds nothing changed.
func TestReloadStampIsTakenBeforeTheLoad(t *testing.T) {
	home := t.TempDir()
	writeFile(t, filepath.Join(home, "plugins", "p", "plugin.json"), `{"name":"P","env":["P_TOKEN"]}`, 0o644)
	m, err := New(home)
	if err != nil {
		t.Fatal(err)
	}
	if stamp, _, _ := m.diskStamp(); stamp == m.lastStamp {
		t.Fatal("the stamp was taken after the load, so an edit made during it would be missed")
	}
	if err := m.Reload(); err != nil {
		t.Fatal(err)
	}
	if stamp, _, _ := m.diskStamp(); stamp != m.lastStamp {
		t.Fatal("the reload after the start must leave a stamp that matches the files")
	}
	// A change of state makes the next reload read everything, whatever the files look like.
	if err := m.SetEnabled("p", false); err != nil {
		t.Fatal(err)
	}
	if m.lastStamp != "" {
		t.Fatal("a changed state must make the next reload read the files")
	}
}
