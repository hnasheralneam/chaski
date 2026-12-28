package agent

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"

	"chaski/internal/compaction"
	"chaski/internal/config"
	"chaski/internal/llm"
	"chaski/internal/store"
)

// fallbackReasons are the failures another model may not share, by the codes of llm.Explain.
var fallbackReasons = map[string]string{
	"busy":          "is busy",
	"model_missing": "is not available",
	"gateway":       "had a problem at the gateway",
	"rejected":      "did not accept the request",
	"stalled":       "stopped responding",
	"dropped":       "lost its connection",
	"auth":          "refused access",
	"offline":       "cannot be reached",
}

// fallBack picks the first remaining model that can hold the conversation, and records the switch. It lasts for the
// rest of the turn; the next one starts with the session's own model again.
func (a *SessionActor) fallBack(failed config.ModelConfig, remaining []config.ModelConfig, cause error) (next config.ModelConfig, rest []config.ModelConfig, ok bool) {
	code, _ := llm.Explain(cause)
	reason, known := fallbackReasons[code]
	if !known || len(remaining) == 0 {
		return next, nil, false
	}
	// These stop every model of an endpoint alike, except for 403: a key may just not cover this one model.
	var api *llm.APIError
	sharedByEndpoint := code == "offline" || code == "auth" && !(errors.As(cause, &api) && api.Status == http.StatusForbidden)
	events, err := a.mgr.store.LiveEvents(context.Background(), a.sessionID)
	if err != nil {
		return next, nil, false
	}
	header := 0
	if sess, err := a.mgr.store.GetSession(context.Background(), a.sessionID); err == nil {
		header = compaction.HeaderTokens(sess.RequestHeader)
	}
	tokens := compaction.Measure(events, store.BuildSurface(events), header).TotalTokens
	for i, m := range remaining {
		if sharedByEndpoint && m.Endpoint == failed.Endpoint {
			continue
		}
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
