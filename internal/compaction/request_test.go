package compaction

import (
	"testing"

	"chaski/internal/store"
)

func TestCurrentRequestKeepsWhatWasAddedToIt(t *testing.T) {
	user := func(said string, steered bool) store.SurfaceEntry {
		return store.SurfaceEntry{Kind: store.KindUserMessage, Said: said, Steered: steered, Message: store.WireMessage{Role: "user"}}
	}
	call := store.SurfaceEntry{Message: store.WireMessage{Role: "assistant", ToolCalls: []store.WireToolCall{{ID: "a"}}}}
	result := store.SurfaceEntry{Message: store.WireMessage{Role: "tool"}}
	old := []store.SurfaceEntry{user("old", false), {Message: store.WireMessage{Role: "assistant", Content: "done"}}}

	span := append(old, user("draw", false), call, result, user("blue", true), call, result)
	if got, at := currentRequest(span, nil); got != "draw\n\nblue" || at != 2 {
		t.Fatalf("got %q at %d", got, at)
	}
	// What was added stays as it is, and the request itself still has to be kept.
	if got, _ := currentRequest(span[:5], span[5:]); got != "draw" {
		t.Fatalf("got %q", got)
	}
	if got, at := currentRequest(span, []store.SurfaceEntry{user("next", false)}); got != "" || at != -1 {
		t.Fatalf("a new request replaces the old: %q", got)
	}
}
