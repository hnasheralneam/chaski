package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"chaski/internal/blobs"
	"chaski/internal/config"
	"chaski/internal/llm"
	"chaski/internal/store"
	"chaski/internal/store/storetest"
	"chaski/internal/tools"
	"chaski/internal/wiki"
)

func TestSubagentAndPiRPCBridge(t *testing.T) {
	ctx := context.Background()
	st := storetest.New(t)

	ws := t.TempDir()
	w, err := wiki.New(ws)
	if err != nil {
		t.Fatal(err)
	}

	// Verify subagent strips "subagent" from tools sent to LiteLLM.
	var sawSubagentTool bool
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		var body struct {
			Tools []struct {
				Function struct {
					Name string `json:"name"`
				} `json:"function"`
			} `json:"tools"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		for _, tool := range body.Tools {
			if tool.Function.Name == "subagent" {
				sawSubagentTool = true
			}
		}
		rw.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprintln(rw, `data: {"choices":[{"delta":{"content":"Subagent report ready."}}]}`)
		fmt.Fprintln(rw, `data: {"choices":[],"usage":{"prompt_tokens":50,"completion_tokens":8}}`)
		fmt.Fprintln(rw, `data: [DONE]`)
	}))
	defer srv.Close()

	// Create deterministic mock Pi RPC executable. It keeps the prompt it was given, so the test can check what Pi saw.
	mockPi := filepath.Join(ws, "mock-pi.sh")
	script := `#!/usr/bin/env bash
read -r line
echo "$line" >prompt.jsonl
if [[ "$line" == *"HANG"* ]]; then
  echo '{"type":"tool_execution_start","toolName":"bash","args":{"command":"sleep"}}'
  sleep 30
  exit 0
fi
echo '{"type":"response","command":"prompt","success":true}'
echo '{"type":"tool_execution_start","toolName":"edit","args":{"path":"a.go"}}'
echo '{"type":"message_end","message":{"role":"assistant","content":[{"type":"text","text":"Implemented fix."}],"stopReason":"stop"}}'
echo '{"type":"agent_settled"}'
`
	if err := os.WriteFile(mockPi, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}

	cfg := &config.Config{
		Workspace: config.WorkspaceConfig{Path: ws, ConfigDir: "../defaults/files"},
		LiteLLM: config.LiteLLMConfig{
			BaseURL:      srv.URL,
			DefaultAlias: "main",
			Models: map[string]config.ModelConfig{
				"main": {Model: "mock-main", ContextWindow: 32000},
				"fast": {Model: "mock-fast", ContextWindow: 32000},
				"code": {Model: "mock-code", ContextWindow: 32000},
			},
		},
		Pi: config.PiConfig{Binary: mockPi, Provider: "litellm"},
	}
	header, err := config.LoadSnapshot("../defaults/files")
	if err != nil {
		t.Fatal(err)
	}
	sess, err := st.CreateSession(ctx, store.NewSession{Title: "Subagent Pi Test", WorkspacePath: ws, Header: header})
	if err != nil {
		t.Fatal(err)
	}

	reg := tools.NewRegistry(cfg, st, w, blobs.New(t.TempDir(), st))
	mgr := NewManager(cfg, st, llm.NewClient(srv.URL, ""), reg, w)
	t.Cleanup(mgr.Shutdown)
	ec := tools.ExecContext{SessionID: sess.ID, CallID: "call_1", Workspace: ws}

	// Test subagent
	report, err := mgr.RunSubagent(ctx, ec, subagentArgs{Task: "Summarize", ModelAlias: "fast"})
	if err != nil || !strings.Contains(report.Text, "Subagent report ready.") {
		t.Fatalf("unexpected subagent result: %+v (%v)", report, err)
	}
	if sawSubagentTool {
		t.Fatalf("subagent tool must be stripped from child tool catalog")
	}

	for _, name := range []string{"unknown", "codex"} {
		if _, err := mgr.RunCodingAgent(ctx, ec, codingArgs{Harness: name, Prompt: "test"}); err == nil {
			t.Fatal(name)
		}
	}
	if _, err := mgr.RunCodingAgent(ctx, ec, codingArgs{Harness: "pi", Prompt: "test"}); err != nil {
		t.Fatal(err)
	}
	// Test coding_agent normal completion
	piOut, err := mgr.RunCodingAgent(ctx, ec, codingArgs{Prompt: "Fix bug"})
	if err != nil || !strings.Contains(piOut.Text, "Implemented fix.") {
		t.Fatalf("unexpected coding_agent result: %+v (%v)", piOut, err)
	}
	// Pi keeps the prompt it was given; only the other CLIs get the note about committing.
	if given, _ := os.ReadFile(filepath.Join(ws, "prompt.jsonl")); strings.Contains(string(given), "Only commit changes") {
		t.Fatalf("pi prompt was changed: %s", given)
	}

	// Test coding_agent interrupt kill
	ic, cancel := context.WithTimeout(ctx, 250*time.Millisecond)
	defer cancel()
	if _, err := mgr.RunCodingAgent(ic, ec, codingArgs{Prompt: "HANG"}); err == nil {
		t.Fatalf("expected coding_agent interrupt error")
	}
}
