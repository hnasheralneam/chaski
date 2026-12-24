package agent

import (
	"context"
	"fmt"
	"log"

	"chaski/internal/compaction"
	"chaski/internal/config"
	"chaski/internal/llm"
	"chaski/internal/store"
)

// fallbackReasons are the failures another model may not share, by the codes of llm.Explain. An unreachable gateway or
// a refused key would stop every model alike.
var fallbackReasons = map[string]string{
	"busy":          "is busy",
	"model_missing": "is not available",
	"gateway":       "had a problem at the gateway",
	"rejected":      "did not accept the request",
	"stalled":       "stopped responding",
	"dropped":       "lost its connection",
}

// fallBack picks the first remaining model that can hold the conversation, and records the switch. It lasts for the
// rest of the turn; the next one starts with the session's own model again.
func (a *SessionActor) fallBack(failed config.ModelConfig, remaining []config.ModelConfig, cause error) (next config.ModelConfig, rest []config.ModelConfig, ok bool) {
	code, _ := llm.Explain(cause)
	reason, known := fallbackReasons[code]
	if !known || len(remaining) == 0 {
		return next, nil, false
	}
	events, err := a.mgr.store.ListEvents(context.Background(), a.sessionID)
	if err != nil {
		return next, nil, false
	}
	events = store.ActiveEvents(events)
	tokens := compaction.Measure(events, store.BuildSurface(events)).TotalTokens
	for i, m := range remaining {
		if tokens > m.ContextWindow/10*9 { // leaves room for the answer
			continue
		}
		msg := fmt.Sprintf("%s %s. Continuing with %s.", failed.Model, reason, m.Model)
		log.Printf("session %s: %s %v", a.sessionID, msg, cause)
		a.mgr.Broadcast(StreamEvent{Type: "stream_retry", SessionID: a.sessionID.String(), Status: code, Data: "Switching to " + m.Model + "."})
		a.record(store.EventInput{
			Kind: store.KindSystemNotice, Source: "system", SearchText: msg,
			Payload: map[string]any{"message": msg, "fallback": m.Model, "cause": store.Truncate(a.mgr.cfg.Redact(cause.Error()), 4000)},
		})
		return m, remaining[i+1:], true
	}
	return next, nil, false
}
