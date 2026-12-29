package agent

import (
	"context"
	"encoding/json"
	"testing"

	"chaski/internal/config"
	"chaski/internal/store"
	"chaski/internal/tools"
)

// A gateway must be approved as the tool it runs: allowing one tool for the session must not allow its neighbors.
func TestGatewayCallsAreApprovedPerTool(t *testing.T) {
	h := newHarness(t, &config.Config{}, func(_ int, r wireReq) string {
		if r.last().Role == "tool" {
			return text("done: " + r.last().Content)
		}
		return call("mcp__demo", `{"tool":"`+r.last().Content[len(r.last().Content)-4:]+`","arguments":{"to":"x"},"approval_reason":"I need this."}`)
	})
	h.mgr.tools.ResolveMCP = func(spec config.ToolSpec, raw json.RawMessage) (config.ToolSpec, json.RawMessage, error) {
		var a struct {
			Tool      string
			Arguments json.RawMessage
		}
		err := json.Unmarshal(raw, &a)
		return config.ToolSpec{Name: "mcp__demo__" + a.Tool, Handler: "mcp"}, a.Arguments, err
	}
	h.mgr.tools.MCP = func(_ context.Context, name string, args json.RawMessage) (tools.Output, error) {
		return tools.Output{Text: name + string(args)}, nil
	}
	header, err := h.sess.RequestHeader.WithTools([]config.ToolSpec{{Name: "mcp__demo", Description: "d", Handler: "mcp", Parameters: json.RawMessage(`{}`)}})
	if err != nil {
		t.Fatal(err)
	}
	if err := h.st.UpdateSessionHeader(context.Background(), h.sess.ID, header); err != nil {
		t.Fatal(err)
	}

	h.mgr.Queue(h.sess.ID, "send", "web")
	req := h.approval()
	if req.Tool != "mcp__demo__send" || req.Subject != "to: x" {
		t.Fatalf("request = %+v", req)
	}
	_ = h.mgr.Decide(req.ID, DecisionSession, "", "web")
	h.waitFor(store.KindAssistantMessage, "done: mcp__demo__send")

	h.mgr.Queue(h.sess.ID, "wipe", "web")
	if req = h.approval(); req.Tool != "mcp__demo__wipe" {
		t.Fatalf("request = %+v", req)
	}
	_ = h.mgr.Decide(req.ID, DecisionDeny, "", "web")
	h.waitFor(store.KindAssistantMessage, "declined")
}
