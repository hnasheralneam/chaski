package agent

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"chaski/internal/config"
	"chaski/internal/store"
)

func TestCredentialTool(t *testing.T) {
	const secret = "s3cret-token-value"
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	ask := `{"name":"proxmox","reason":"To list your VMs","fields":[{"name":"PVE_HOST","secret":false},{"name":"PVE_TOKEN","secret":false}]}`
	h := newHarness(t, cfg, func(n int, r wireReq) string {
		switch n {
		case 1, 5:
			return call("request_credential", ask)
		case 2:
			return call("execute", `{"command":"echo $PVE_HOST $PVE_TOKEN ${#PVE_TOKEN}","credentials":["proxmox"],"approval_reason":"I need this."}`)
		case 3:
			return call("execute", `{"command":"echo none=$PVE_TOKEN."}`)
		case 4:
			return text("done")
		case 7:
			return call("request_credential", strings.Replace(ask, `{"name"`, `{"replace":true,"name"`, 1))
		}
		return text("last: " + r.last().Content)
	})
	events, stop := h.mgr.Subscribe()
	defer stop()

	h.mgr.Queue(h.sess.ID, "list my VMs", SourceWeb)
	req := h.approval()
	if req.Credential == nil || !req.Credential.Fields[1].Secret || req.Credential.Fields[0].Secret {
		t.Fatalf("request = %+v", req.Credential)
	}
	if h.mgr.Decide(req.ID, DecisionAllow, "", SourceWeb) == nil {
		t.Fatal("a credential request was answered with plain permission")
	}
	if h.mgr.SaveCredential(req.ID, map[string]string{"PVE_HOST": "pve.lan"}, SourceWeb) == nil {
		t.Fatal("an incomplete credential was saved")
	}
	if err := h.mgr.SaveCredential(req.ID, map[string]string{"PVE_HOST": "pve.lan", "PVE_TOKEN": secret}, SourceWeb); err != nil {
		t.Fatal(err)
	}
	if err := h.mgr.SaveCredential(req.ID, nil, SourceWeb); !errors.Is(err, ErrApprovalGone) {
		t.Fatalf("second answer: %v", err)
	}
	use := h.approval()
	if use.Reason != "Uses the saved credential proxmox" {
		t.Fatalf("reason = %q", use.Reason)
	}
	if err := h.mgr.Decide(use.ID, DecisionAllow, "", SourceWeb); err != nil {
		t.Fatal(err)
	}
	h.waitFor(store.KindToolResult, "pve.lan [redacted] 18")
	h.waitFor(store.KindToolResult, "none=.")
	h.waitFor(store.KindAssistantMessage, "done")

	h.mgr.Queue(h.sess.ID, "again", SourceWeb)
	h.waitFor(store.KindAssistantMessage, "Already saved")
	h.mgr.Queue(h.sess.ID, "it expired", SourceWeb)
	if again := h.approval(); !again.Credential.Exists {
		t.Fatal("the user is not told that it changes a saved credential")
	} else if err := h.mgr.Decide(again.ID, DecisionDeny, "", SourceWeb); err != nil {
		t.Fatal(err)
	}
	h.waitFor(store.KindAssistantMessage, "did not give this credential")

	// Nothing the model, the log, or a client gets holds the value.
	evs, err := h.st.ListEvents(context.Background(), h.sess.ID)
	if err != nil {
		t.Fatal(err)
	}
	h.mu.Lock()
	seen, _ := json.Marshal([]any{evs, h.reqs})
	h.mu.Unlock()
	kinds := map[string]bool{}
	for len(events) > 0 {
		ev := <-events
		raw, _ := json.Marshal(ev)
		seen = append(seen, raw...)
		if ev.Status == "waiting" {
			kinds[ev.Type] = true
		}
	}
	if strings.Contains(string(seen), secret) {
		t.Fatal("the secret got out")
	}
	if !kinds["credential"] {
		t.Fatalf("event types = %v", kinds)
	}
}

func TestCredentialKeepsWhitespace(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	h := newHarness(t, cfg, func(n int, r wireReq) string {
		if n == 1 {
			return call("request_credential", `{"name":"mail","reason":"To send mail","fields":[{"name":"MAIL_PASS","secret":true}]}`)
		}
		return text("done")
	})
	h.mgr.Queue(h.sess.ID, "send mail", SourceWeb)
	req := h.approval()
	const secret = "  pass word \t"
	if err := h.mgr.SaveCredential(req.ID, map[string]string{"MAIL_PASS": secret}, SourceWeb); err != nil {
		t.Fatal(err)
	}
	env, err := cfg.CredentialEnv([]string{"mail"})
	if err != nil {
		t.Fatal(err)
	}
	if len(env) != 1 || env[0] != "MAIL_PASS="+secret {
		t.Fatalf("saved credential = %q, want the value exactly as entered", env)
	}
	h.waitFor(store.KindAssistantMessage, "done")
}
