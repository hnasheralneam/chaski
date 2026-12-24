package store

import (
	"encoding/json"
	"testing"
)

func TestWireMessageJSON(t *testing.T) {
	for want, m := range map[string]WireMessage{
		`{"role":"tool","content":"(no output)","tool_call_id":"a"}`:                                                {Role: "tool", ToolCallID: "a"},
		`{"role":"user","content":"hi"}`:                                                                            {Role: "user", Content: "hi"},
		`{"role":"user","content":[{"type":"text","text":"hi"},{"type":"image_url","image_url":{"url":"data:x"}}]}`: {Role: "user", Content: "hi", ImageURLs: []string{"data:x"}},
	} {
		if got, err := json.Marshal(m); err != nil || string(got) != want {
			t.Errorf("got %s, want %s (%v)", got, want, err)
		}
	}
}
