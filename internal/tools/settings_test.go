package tools

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"chaski/internal/config"
)

func TestSettingsTool(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	yaml := "litellm:\n  default_alias: main\n  models:\n    main: {model: big}\ncoding_agent_model_alias: main\n"
	if err := os.WriteFile(path, []byte(yaml), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	r := &Registry{cfg: cfg}
	call := func(args string) (string, error) {
		out, err := r.runSettings(context.Background(), ExecContext{}, json.RawMessage(args))
		return out.Text, err
	}
	if got, err := call(`{"action":"get"}`); err != nil || !strings.Contains(got, `default_alias: "main"`) {
		t.Fatalf("get: %q, %v", got, err)
	}
	if got, err := call(`{"action":"update","set":{"show_thinking":true}}`); err != nil || got != "Saved.\nshow_thinking: true (was false)" {
		t.Fatalf("update: %q, %v", got, err)
	}
	if got, err := call(`{"action":"update","set":{"show_thinking":true}}`); err != nil || !strings.HasPrefix(got, "Nothing changed") {
		t.Fatalf("repeated update: %q, %v", got, err)
	}
	for _, bad := range []string{`{"action":"update"}`, `{"action":"reset"}`, `{"action":"update","command":"ls","set":{"max_steps":5}}`, `{"action":"update","set":{"max_steps":0}}`} {
		if _, err := call(bad); err == nil {
			t.Errorf("%s was accepted", bad)
		}
	}
}
