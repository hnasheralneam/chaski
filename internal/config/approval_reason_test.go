package config

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestTakeApprovalReason(t *testing.T) {
	for _, tc := range []struct{ args, rest, reason string }{
		{`{"command":"rm a","approval_reason":" Clears the\nold build. "}`, `{"command":"rm a"}`, "Clears the old build."},
		{`{"b":1, "a":2}`, `{"b":1, "a":2}`, ""},
		{`{"approval_reason":7}`, `{}`, ""},
		{`not json`, `not json`, ""},
		{``, ``, ""},
	} {
		rest, reason := TakeApprovalReason(json.RawMessage(tc.args))
		if string(rest) != tc.rest || reason != tc.reason {
			t.Errorf("%s: %s, %q", tc.args, rest, reason)
		}
	}
}

func TestToolsThatAskOfferAnApprovalReason(t *testing.T) {
	object := json.RawMessage(`{"type":"object"}`)
	h, err := newHeader("p", []ToolSpec{
		{Name: "execute", Handler: "builtin", Parameters: object},
		{Name: "read", Handler: "builtin", Parameters: object},
		{Name: "mcp__demo", Handler: "mcp", Parameters: object},
	})
	if err != nil {
		t.Fatal(err)
	}
	var wire []struct {
		Function struct {
			Name       string
			Parameters json.RawMessage
		}
	}
	if err := json.Unmarshal(h.ToolsJSON, &wire); err != nil {
		t.Fatal(err)
	}
	for _, w := range wire {
		if got := strings.Contains(string(w.Function.Parameters), ApprovalReasonArg); got != (w.Function.Name != "read") {
			t.Errorf("%s: offered = %v", w.Function.Name, got)
		}
	}
}
