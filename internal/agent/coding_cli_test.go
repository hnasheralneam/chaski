package agent

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"chaski/internal/config"
)

func TestTaskPrompt(t *testing.T) {
	if got := taskPrompt(codingArgs{Harness: "pi", Prompt: "Fix bug"}); got != "Fix bug" {
		t.Errorf("pi prompt changed: %q", got)
	}
	for _, harness := range []string{"claude_code", "codex", "vibe", "opencode"} {
		if got := taskPrompt(codingArgs{Harness: harness, Prompt: "Fix bug"}); !strings.HasPrefix(got, "Fix bug\n\nOnly commit changes") {
			t.Errorf("%s prompt lost its note: %q", harness, got)
		}
	}
}

func TestCodingCLI(t *testing.T) {
	for name, tc := range map[string]struct{ script, modelFlag string }{
		"claude_code": {`cat >prompt
echo '{"type":"assistant","message":{"content":[{"type":"tool_use","name":"edit"},{"type":"text","text":"working"}]}}'
echo '{"type":"result","result":"done"}'`, "--model my-model"},
		"codex": {`cat >prompt
echo '{"type":"item.started","item":{"type":"command_execution","command":"ls"}}'
echo '{"type":"item.completed","item":{"type":"agent_message","text":"working"}}'
echo '{"type":"item.completed","item":{"type":"agent_message","text":"done"}}'
echo '{"type":"turn.completed"}'`, "-m my-model"},
		// Vibe knows only its own models and exits 0 on an unknown one, so it is left to its config.
		"vibe": {`echo "$@" >prompt
echo '{"role":"assistant","tool_calls":[{}],"content":"working"}'
echo '{"role":"assistant","content":"done"}'`, ""},
		"opencode": {`echo "$@" >prompt
echo '{"type":"tool_use","part":{"tool":"edit"}}'
echo '{"type":"text","part":{"text":"done"}}'
echo '{"type":"step_finish","part":{"reason":"stop"}}'`, "--model my-model"},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "cli")
			if err := os.WriteFile(path, []byte("#!/bin/sh\necho \"$@\" >args\n"+tc.script), 0700); err != nil {
				t.Fatal(err)
			}
			var progress []string
			result := runCLI(context.Background(), dir, path, name, "my-model", "ask me", nil, func(status, detail string) { progress = append(progress, status) })
			args, _ := os.ReadFile(filepath.Join(dir, "args"))
			input, _ := os.ReadFile(filepath.Join(dir, "prompt"))
			if result.err != nil || result.answer != "done" || !strings.Contains(string(input), "ask me") || !strings.Contains(strings.Join(progress, " "), "tool assistant") {
				t.Fatalf("%+v %s %s %v", result, args, input, progress)
			}
			// Only the CLIs that take a Chaski model name see one; Vibe is left to its own config.
			if got := strings.Contains(string(args), "my-model"); got != (tc.modelFlag != "") {
				t.Errorf("%s: model name passed: %v, args %q", name, got, args)
			}
		})
	}
}

func TestCodingRetry(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	path := filepath.Join(dir, "cli")
	cfg := &config.Config{Codex: config.CLIConfig{Binary: path}, CodingAgentModelAlias: "main", LiteLLM: config.LiteLLMConfig{BaseURL: "http://localhost:8888", Models: map[string]config.ModelConfig{"main": {Model: "test"}}}}
	mgr := &Manager{cfg: cfg}
	report := func(string, string) {}
	const script = `#!/bin/sh
cat >prompt
echo "$@" >>launches
if [ -n "$CHASKI_MODEL_KEY" ]; then
 echo "$CODEX_HOME" >home
 grep -q 'wire_api = "responses"' "$CODEX_HOME/config.toml" || exit 2
 echo '{"type":"item.completed","item":{"type":"agent_message","text":"done"}}'
 echo '{"type":"turn.completed"}'
 exit
fi
case "$(cat prompt)" in
 local*) echo '{"type":"turn.completed"}';exit;;
 hang*) sleep 30;exit;;
 edit*) touch changed;echo '{"type":"item.started","item":{"type":"file_change"}}';;
esac
echo '{"type":"turn.failed","error":{"message":"unexpected status 401 Unauthorized"}}'
exit 1
`
	if err := os.WriteFile(path, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CHASKI_MODEL_KEY", "")
	t.Setenv("CODEX_HOME", dir)
	run := func(prompt string, count int) (string, error) {
		t.Helper()
		log := filepath.Join(dir, "launches")
		_ = os.Remove(log)
		out := mgr.runLocalCLI(ctx, dir, codingArgs{Harness: "codex"}, "", prompt, cfg.Codex.Gateway, "main", report)
		e := out.err
		data, _ := os.ReadFile(log)
		if strings.Count(string(data), "\n") != count || strings.Contains(strings.Split(string(data), "\n")[0], "-m ") {
			t.Fatalf("%s: %q %v", prompt, data, e)
		}
		return out.answer, e
	}
	if _, err := run("local", 1); err != nil {
		t.Fatal(err)
	}
	if _, err := run("login", 1); err == nil {
		t.Fatal("retry disabled")
	}
	cfg.Codex.Gateway = true
	if _, err := run("login", 1); err == nil || !strings.Contains(err.Error(), "API key") {
		t.Fatalf("missing key: %v", err)
	}
	cfg.LiteLLM.APIKey = "gateway-test-secret"
	if _, err := run("edit", 1); err == nil {
		t.Fatal("retried after edit")
	}
	if answer, err := run("login", 2); err != nil || !strings.Contains(answer, "done") {
		t.Fatalf("%q %v", answer, err)
	}
	home, _ := os.ReadFile(filepath.Join(dir, "home"))
	if len(home) == 0 {
		t.Fatal("missing CODEX_HOME")
	}
	if _, err := os.Stat(strings.TrimSpace(string(home))); !os.IsNotExist(err) {
		t.Fatal("temporary home left behind")
	}
	stop, cancel := context.WithTimeout(ctx, 100*time.Millisecond)
	defer cancel()
	if result := mgr.runLocalCLI(stop, dir, codingArgs{Harness: "codex"}, "", "hang", true, "main", report); result.err != context.DeadlineExceeded {
		t.Fatal(result.err)
	}
}

func TestCLIStopsAndFailures(t *testing.T) {
	for _, tc := range []struct {
		name, stream string
		auth, work   bool
	}{
		{"claude_code", `{"type":"assistant","message":{"content":[{"type":"text","text":"partial"}]}}`, false, true},
		{"claude_code", `{"type":"result","is_error":true,"result":"Invalid API key"}`, true, false},
		{"codex", `{"type":"turn.failed","error":{"message":"permission denied"}}`, false, false},
		{"codex", `{"type":"turn.failed","error":{"message":"authentication failed: deadline exceeded"}}`, false, false},
		{"codex", `{"type":"item.completed","item":{"type":"agent_message","text":"partial"}}`, false, true},
		{"opencode", `{"type":"error","error":{"message":"failed"}}`, false, false},
	} {
		got := readCLI(strings.NewReader(tc.stream), tc.name, func(string, string) {})
		if got.authFailed != tc.auth || got.startedWork != tc.work || got.terminal && got.err == nil {
			t.Errorf("%s: %+v", tc.stream, got)
		}
	}
}

func TestClaudeGateway(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "claude")
	t.Setenv("ANTHROPIC_API_KEY", "local-test-key")
	t.Setenv("ANTHROPIC_AUTH_TOKEN", "")
	script := `#!/bin/sh
cat >prompt
if [ "$ANTHROPIC_AUTH_TOKEN" = "" ]; then
  test "$ANTHROPIC_API_KEY" = local-test-key || exit 2
  echo '{"type":"result","is_error":true,"result":"Not logged in"}'
  exit 1
fi
test -z "$ANTHROPIC_API_KEY" || exit 3
test "$ANTHROPIC_BASE_URL" = "http://localhost:8888" || exit 4
echo "{\"type\":\"assistant\",\"message\":{\"content\":[{\"type\":\"text\",\"text\":\"$ANTHROPIC_AUTH_TOKEN\"}]}}"
echo '{"type":"result","result":"ok"}'
`
	if err := os.WriteFile(path, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	cfg := &config.Config{ClaudeCode: config.CLIConfig{Binary: path}, LiteLLM: config.LiteLLMConfig{BaseURL: "http://localhost:8888/v1", APIKey: "gateway-test-secret", Models: map[string]config.ModelConfig{"main": {Model: "test"}}}}
	mgr := &Manager{cfg: cfg}
	var activity []string
	got := mgr.runLocalCLI(context.Background(), dir, codingArgs{Harness: "claude_code"}, "", "prompt", true, "main", func(status, text string) { activity = append(activity, cfg.Redact(text)) })
	if got.err != nil || got.answer != "ok" || !strings.Contains(strings.Join(activity, " "), "[redacted]") {
		t.Fatalf("%+v %v", got, activity)
	}
}
