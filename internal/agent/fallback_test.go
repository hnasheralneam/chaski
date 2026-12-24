package agent

import (
	"context"
	"testing"

	"chaski/internal/config"
	"chaski/internal/store"
)

const missing = "data: {\"error\":{\"message\":\"no such model\",\"code\":\"404\"}}\n\n"

func TestFallbackChain(t *testing.T) {
	h := newHarness(t, &config.Config{}, func(n int, r wireReq) string {
		switch {
		case r.Model != "last":
			return missing
		case n == 3:
			return call("wiki_list", `{}`)
		}
		return text("rescued")
	})
	llmCfg := &h.mgr.cfg.LiteLLM
	llmCfg.Models["small"] = config.ModelConfig{Model: "small", ContextWindow: 1}
	llmCfg.Models["last"] = config.ModelConfig{Model: "last"}
	llmCfg.Fallbacks = []string{"main", "fast", "small", "last"}

	h.mgr.Queue(h.sess.ID, "go", "web")
	evs := h.waitFor(store.KindAssistantMessage, "rescued")
	var used []string
	for _, r := range h.reqs {
		used = append(used, r.Model)
	}
	// The own model is not tried twice, one too small is skipped, and the switch lasts for the whole turn.
	if want := []string{"m", "f", "last", "last"}; len(used) != len(want) || used[0] != want[0] || used[1] != want[1] || used[2] != want[2] || used[3] != want[3] {
		t.Fatalf("models used: %v, want %v", used, want)
	}
	if count(evs, store.KindSystemNotice, `"fallback"`) != 2 || count(evs, store.KindSystemNotice, `"problem"`) != 0 {
		t.Fatal("each switch needs one notice, and none is a problem")
	}
}

func TestFallbackChainRunsOut(t *testing.T) {
	h := newHarness(t, &config.Config{}, func(int, wireReq) string { return missing })
	h.mgr.cfg.LiteLLM.Fallbacks = []string{"fast"}
	h.mgr.Queue(h.sess.ID, "go", "web")
	h.waitFor(store.KindSystemNotice, `"model_missing"`)
	if len(h.reqs) != 2 {
		t.Fatalf("%d requests", len(h.reqs))
	}
}

func TestRemovedModelUsesTheDefault(t *testing.T) {
	h := newHarness(t, &config.Config{}, func(int, wireReq) string { return text("hello") })
	if err := h.st.UpdateSessionOptions(context.Background(), h.sess.ID, "gone", "", nil); err != nil {
		t.Fatal(err)
	}
	h.mgr.Queue(h.sess.ID, "go", "web")
	h.waitFor(store.KindAssistantMessage, "hello")
	if h.reqs[0].Model != "m" {
		t.Fatalf("model = %s", h.reqs[0].Model)
	}
}
