package agent

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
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

func TestSessionActorMultiToolAndInterrupt(t *testing.T) {
	ctx := context.Background()
	st := storetest.New(t)

	ws := t.TempDir()
	w, err := wiki.New(ws)
	if err != nil {
		t.Fatal(err)
	}

	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := calls.Add(1)
		w.Header().Set("Content-Type", "text/event-stream")
		if n == 1 {
			fmt.Fprintln(w, `data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":"c1","type":"function","function":{"name":"write","arguments":"{\"path\":\"note.txt\",\"content\":\"hello\"}"}}]}}]}`)
			fmt.Fprintln(w, `data: {"choices":[],"usage":{"prompt_tokens":100,"completion_tokens":20}}`)
			fmt.Fprintln(w, `data: [DONE]`)
			return
		}
		fmt.Fprintln(w, `data: {"choices":[{"delta":{"content":"Done writing note."}}]}`)
		fmt.Fprintln(w, `data: {"choices":[],"usage":{"prompt_tokens":140,"completion_tokens":10,"prompt_tokens_details":{"cached_tokens":100}}}`)
		fmt.Fprintln(w, `data: [DONE]`)
	}))
	defer srv.Close()

	cfg := &config.Config{
		Workspace: config.WorkspaceConfig{Path: ws, ConfigDir: "../defaults/files"},
		LiteLLM: config.LiteLLMConfig{
			BaseURL:      srv.URL,
			DefaultAlias: "main",
			Models: map[string]config.ModelConfig{
				"main": {Model: "mock-main", ContextWindow: 32000},
				"fast": {Model: "mock-fast", ContextWindow: 32000},
			},
		},
	}
	header, err := config.LoadSnapshot("../defaults/files")
	if err != nil {
		t.Fatal(err)
	}
	sess, err := st.CreateSession(ctx, store.NewSession{Title: "Actor Test", WorkspacePath: ws, Header: header})
	if err != nil {
		t.Fatal(err)
	}

	mgr := NewManager(cfg, st, llm.NewClient(srv.URL, ""), tools.NewRegistry(cfg, st, w, blobs.New(t.TempDir(), st)), w)
	mgr.Queue(sess.ID, "Write hello to note.txt", "web")

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if !mgr.Actor(sess.ID).IsBusy() && calls.Load() >= 2 {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}

	raw, err := os.ReadFile(filepath.Join(ws, "note.txt"))
	if err != nil || string(raw) != "hello" {
		t.Fatalf("expected note.txt=hello, got %q (%v)", string(raw), err)
	}
}
