package agent

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"chaski/internal/config"
	"chaski/internal/store"
)

func TestSessionChangesSettingsAfterApproval(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	yaml := "litellm:\n  default_alias: main\n  models:\n    main: {model: m}\n    fast: {model: f}\npi:\n  model_alias: main\n"
	if err := os.WriteFile(path, []byte(yaml), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	h := newHarness(t, cfg, func(n int, _ wireReq) string {
		switch n {
		case 1:
			return call("settings", `{"action":"get"}`)
		case 2:
			return call("settings", `{"action":"update","set":{"max_steps":77}}`)
		case 3:
			return call("settings", `{"action":"update","set":{"approvals":[]}}`)
		}
		return text("done")
	})
	events, unsubscribe := h.mgr.Subscribe()
	defer unsubscribe()
	h.mgr.Queue(h.sess.ID, "allow more steps", "web")

	req := h.approval()
	if !strings.Contains(req.Subject, `"max_steps":77`) || cfg.Settings().MaxSteps == 77 {
		t.Fatalf("the change must be shown and wait: %+v", req)
	}
	if err := h.mgr.Decide(req.ID, DecisionSession, "", "web"); err != nil {
		t.Fatal(err)
	}
	h.waitFor(store.KindToolResult, "max_steps: 77")
	if raw, _ := os.ReadFile(path); !strings.Contains(string(raw), "max_steps: 77") {
		t.Errorf("not saved:\n%s", raw)
	}

	// Allowing settings changes for the session does not cover the approval rules.
	if err := h.mgr.Decide(h.approval().ID, DecisionDeny, "", "web"); err != nil {
		t.Fatal(err)
	}
	h.waitFor(store.KindAssistantMessage, "done")
	if len(cfg.Settings().Approvals) == 0 {
		t.Error("declined change was applied")
	}
	updates := 0
	for len(events) > 0 {
		if ev := <-events; ev.Type == "settings_updated" {
			updates++
		}
	}
	if updates != 1 {
		t.Errorf("clients were told of %d changes, want 1", updates)
	}
}
