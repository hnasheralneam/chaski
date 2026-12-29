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
			return call("settings", `{"action":"update","set":{"max_steps":77},"approval_reason":"I need this."}`)
		case 3:
			return call("settings", `{"action":"update","set":{"approvals":[]},"approval_reason":"I need this."}`)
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

// "Always allow" saves a rule, so the same command runs in every chat, and other commands still ask.
func TestAlwaysAllowSavesARule(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte("litellm:\n  default_alias: main\n  models:\n    main: {model: m}\npi:\n  model_alias: main\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	h := newHarness(t, cfg, func(_ int, r wireReq) string {
		if r.last().Role == "tool" {
			return text("done: " + r.last().Content)
		}
		return call("execute", `{"command":"rm -f a.txt; echo removed","approval_reason":"I need this."}`)
	})
	h.mgr.Queue(h.sess.ID, "one", "web")
	req := h.approval()
	if !req.CanAlways {
		t.Fatalf("not offered: %+v", req)
	}
	if err := h.mgr.Decide(req.ID, DecisionAlways, "", "web"); err != nil {
		t.Fatal(err)
	}
	h.waitFor(store.KindAssistantMessage, "done: removed")
	h.mgr.revokeGrants(h.sess.ID)
	h.mgr.Queue(h.sess.ID, "two", "web")
	evs := h.wait("second answer", func(evs []store.Event) bool { return count(evs, store.KindAssistantMessage, "done: removed") == 2 })
	if n := count(evs, store.KindApprovalRequest, ""); n != 1 {
		t.Errorf("%d requests, want 1", n)
	}
	if raw, _ := os.ReadFile(path); !strings.Contains(string(raw), "rm -f a") {
		t.Errorf("not saved:\n%s", raw)
	}
}
