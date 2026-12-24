package agent

import (
	"context"
	"errors"
	"strings"
	"testing"

	"chaski/internal/config"
	"chaski/internal/store"
)

func TestAsideLeavesRunningTurnAlone(t *testing.T) {
	h := newHarness(t, &config.Config{}, func(_ int, r wireReq) string {
		switch last := r.last().Content; {
		case strings.HasSuffix(last, "use a tool"):
			return call("read", `{"path":"x"}`)
		case strings.HasPrefix(last, "[Side question"):
			return text("It is blue.")
		}
		return "HANG"
	})
	h.mgr.Queue(h.sess.ID, "paint the shed", SourceWeb)
	before := len(h.waitFor(store.KindUserMessage, "paint the shed"))

	streamed := ""
	answer, err := h.mgr.Aside(context.Background(), h.sess.ID, "which color?", func(d string) { streamed += d })
	if err != nil || answer != "It is blue." || streamed != answer {
		t.Fatalf("answer %q, streamed %q, err %v", answer, streamed, err)
	}
	h.mu.Lock()
	asked := h.reqs[len(h.reqs)-1]
	h.mu.Unlock()
	if !strings.Contains(asked.Messages[len(asked.Messages)-2].Content, "paint the shed") {
		t.Fatalf("the question lacks the conversation: %+v", asked.Messages)
	}
	if _, err := h.mgr.Aside(context.Background(), h.sess.ID, "use a tool", nil); !errors.Is(err, errAsideTools) {
		t.Fatalf("tool call: %v", err)
	}
	evs, _ := h.st.ListEvents(context.Background(), h.sess.ID)
	if len(evs) != before || !h.mgr.Actor(h.sess.ID).IsBusy() {
		t.Fatalf("the side question touched the session: %d events, was %d", len(evs), before)
	}
}
