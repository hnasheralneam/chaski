package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestCredentials(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	host := CredentialField{Name: "PVE_HOST", Value: "pve.example.lan"}
	token := CredentialField{Name: "PVE_TOKEN", Value: "first-token-value", Secret: true}
	if err := c.SaveCredential("proxmox", []CredentialField{host, token}); err != nil {
		t.Fatal(err)
	}
	token.Value = "second-token-value"
	if err := c.SaveCredential("proxmox", []CredentialField{token}); err != nil {
		t.Fatal(err)
	}
	for _, bad := range [][]CredentialField{nil, {{Name: "lower", Value: "x"}}, {{Name: "A"}}, {{Name: "A", Value: "x\ny"}}, {{Name: "A", Value: "x"}, {Name: "A", Value: "y"}}} {
		if c.SaveCredential("bad", bad) == nil {
			t.Errorf("saved %+v", bad)
		}
	}
	if mode, open := CheckFilePermissions(filepath.Join(dir, "credentials.json")); open || mode == 0 {
		t.Fatalf("credentials.json has mode %o", mode)
	}

	if c, err = Load(path); err != nil { // as after a restart
		t.Fatal(err)
	}
	env, err := c.CredentialEnv([]string{"proxmox"})
	if err != nil || !slices.Equal(env, []string{"PVE_HOST=pve.example.lan", "PVE_TOKEN=second-token-value"}) {
		t.Fatalf("env = %q, %v", env, err)
	}
	if got := c.Redact("pve.example.lan second-token-value"); got != "pve.example.lan [redacted]" {
		t.Fatalf("Redact = %q", got)
	}
	listed, _ := json.Marshal(c.Credentials())
	if s := string(listed) + c.CredentialContext(); strings.Contains(s, "token-value") || strings.Contains(s, "example") || !strings.Contains(s, "proxmox (PVE_HOST, PVE_TOKEN)") {
		t.Fatalf("listing = %s", s)
	}
	if err := c.RemoveCredential("proxmox"); err != nil {
		t.Fatal(err)
	}
	if _, err := c.CredentialEnv([]string{"proxmox"}); err == nil {
		t.Fatal("a removed credential is still handed out")
	}
}

func TestCredentialUseAsks(t *testing.T) {
	c := &Config{Approvals: &[]ApprovalRule{{Action: ActionDeny, Tool: "execute", Pattern: "forbidden"}, {Action: ActionAllow, Tool: "*"}}}
	spec := ToolSpec{Name: "execute", Handler: "builtin"}
	for args, want := range map[string]string{
		`{"command":"ls"}`: ActionAllow,
		`{"command":"ls","credentials":["b","a","b"]}`:      ActionAsk,
		`{"command":"forbidden","credentials":["proxmox"]}`: ActionDeny,
	} {
		got, reason := c.CheckApproval(spec, json.RawMessage(args))
		if got != want || got == ActionAsk && reason != "Uses the saved credential a, b" {
			t.Errorf("%s: %s (%s), want %s", args, got, reason, want)
		}
	}
	c.Approvals = nil
	if _, reason := c.CheckApproval(spec, json.RawMessage(`{"command":"sudo ls","credentials":["a"]}`)); !strings.Contains(reason, "administrator") {
		t.Errorf("the other reason to ask is lost: %q", reason)
	}
}
