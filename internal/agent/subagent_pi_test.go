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

	"chaski/internal/config"
	"chaski/internal/llm"
	"chaski/internal/store"
	"chaski/internal/tools"
	"chaski/internal/wiki"
)

func TestSubagentAndPiRPCBridge(t *testing.T) {
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		dsn = "postgres://chaski:chaski@localhost:5432/chaski?sslmode=disable"
	}
	ctx := context.Background()
	st, err := store.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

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
				Function struct{ Name string `json:"name"` } `json:"function"`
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

	// Create deterministic mock Pi RPC executable.
	mockPi := filepath.Join(ws, "mock-pi.sh")
	script := `#!/usr/bin/env bash
read -r line
if [[ "$line" == *"HANG"* ]]; then
  echo '{"type":"tool_start","tool":"execute"}'
  sleep 30
  exit 0
fi
echo '{"type":"tool_start","tool":"edit"}'
echo '{"type":"message_delta","delta":"Implemented fix."}'
echo '{"type":"agent_settled"}'
`
	if err := os.WriteFile(mockPi, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}

	cfg := &config.Config{
		Workspace: config.WorkspaceConfig{Path: ws, ConfigDir: "../../data"},
		LiteLLM: config.LiteLLMConfig{
			BaseURL:      srv.URL,
			DefaultAlias: "main",
			Models: map[string]config.ModelConfig{
				"main": {Model: "mock-main", ContextWindow: 32000},
				"fast": {Model: "mock-fast", ContextWindow: 32000},
				"code": {Model: "mock-code", ContextWindow: 32000},
			},
		},
		Pi: config.PiConfig{Binary: mockPi, Provider: "litellm", ModelAlias: "code"},
	}
	header, err := config.LoadSnapshot("../../data")
	if err != nil {
		t.Fatal(err)
	}
	sess, err := st.CreateSession(ctx, "Subagent Pi Test", "main", ws, header)
	if err != nil {
		t.Fatal(err)
	}

	reg := tools.NewRegistry(cfg, st, w)
	mgr := NewManager(cfg, st, llm.NewClient(srv.URL, ""), reg, w)
	reg.Subagent = mgr.RunSubagent
	reg.PiAgent = mgr.RunPiAgent

	// Test subagent
	report, err := mgr.RunSubagent(ctx, sess.ID, json.RawMessage(`{"task":"Summarize","model_alias":"fast"}`))
	if err != nil || !strings.Contains(report, "Subagent report ready.") {
		t.Fatalf("unexpected subagent result: %q (%v)", report, err)
	}
	if sawSubagentTool {
		t.Fatalf("subagent tool must be stripped from child tool catalog")
	}

	// Test pi_agent normal completion
	piOut, err := mgr.RunPiAgent(ctx, sess.ID, json.RawMessage(`{"prompt":"Fix bug"}`))
	if err != nil || !strings.Contains(piOut, "Implemented fix.") {
		t.Fatalf("unexpected pi_agent result: %q (%v)", piOut, err)
	}

	// Test pi_agent interrupt kill
	ic, cancel := context.WithTimeout(ctx, 250*time.Millisecond)
	defer cancel()
	if _, err := mgr.RunPiAgent(ic, sess.ID, json.RawMessage(`{"prompt":"HANG"}`)); err == nil {
		t.Fatalf("expected pi_agent interrupt error")
	}
}
