package store

import (
	"encoding/json"
	"testing"
	"unicode/utf8"
)

func event(seq int64, kind string, payload any) Event {
	raw, _ := json.Marshal(payload)
	return Event{Seq: seq, Kind: kind, Payload: raw}
}

func calls(ids ...string) []WireToolCall {
	var out []WireToolCall
	for _, id := range ids {
		out = append(out, WireToolCall{ID: id, Type: "function", Function: WireToolFunction{Name: "read", Arguments: "{}"}})
	}
	return out
}

func TestSurfaceAnswersEveryToolCall(t *testing.T) {
	s := BuildSurface([]Event{
		event(1, KindUserMessage, map[string]any{"content": "go"}),
		event(2, KindAssistantMessage, map[string]any{"tool_calls": calls("a", "b")}),
		event(3, KindToolResult, map[string]any{"tool_call_id": "a", "name": "read", "content": "A"}),
		event(4, KindRunInterrupted, map[string]any{"partial_content": "half an ans"}),
		event(5, KindUserMessage, map[string]any{"content": "again"}),
	})
	var roles string
	for _, m := range s.Messages {
		roles += m.Role[:1]
	}
	if roles != "uattau" {
		t.Fatalf("roles = %s, want user, assistant, 2 results, partial answer, user", roles)
	}
	if m := s.Messages[3]; m.ToolCallID != "b" || m.Content != missingResult {
		t.Fatalf("missing call was not answered: %+v", m)
	}
}

func TestSurfaceSecondFoldReplacesFirst(t *testing.T) {
	fold := func(seq, start, end int64, text string) Event {
		return event(seq, KindCompactionSum, map[string]any{"content": text, "surfaceOp": SurfaceOp{Op: "replace", StartSeq: start, EndSeq: end}})
	}
	s := BuildSurface([]Event{
		event(1, KindUserMessage, map[string]any{"content": "one"}),
		event(2, KindUserMessage, map[string]any{"content": "two"}),
		event(3, KindUserMessage, map[string]any{"content": "three"}),
		fold(4, 1, 2, "first"),
		event(5, KindUserMessage, map[string]any{"content": "five"}),
		fold(6, 2, 3, "second"),
	})
	if len(s.Messages) != 2 || s.Messages[0].Content != "second" || s.Messages[1].Content != "five" {
		t.Fatalf("unexpected surface: %+v", s.Messages)
	}
}

func TestCleanText(t *testing.T) {
	if got := cleanText("a\x00b\xff"); got != "a\uFFFDb\uFFFD" {
		t.Fatalf("cleanText = %q", got)
	}
	in, _ := json.Marshal("nul \x00, literal \\u0000")
	var out string
	if err := json.Unmarshal(cleanJSON(in), &out); err != nil || out != "nul \uFFFD, literal \\u0000" {
		t.Fatalf("cleanJSON = %q (%v)", out, err)
	}
	if got := Truncate("aé⏳", 5); !utf8.ValidString(got) || got != "aé" {
		t.Fatalf("Truncate = %q", got)
	}
}
