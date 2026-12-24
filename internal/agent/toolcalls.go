package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"strings"
	"sync"

	"chaski/internal/store"
	"chaski/internal/tools"
)

// runToolCalls executes one response's tool calls and records each result. It returns false if the turn was canceled.
// Delegated agents work in their own context, so a batch made only of them runs in parallel.
func (a *SessionActor) runToolCalls(ctx context.Context, sess *store.Session, calls []store.WireToolCall) bool {
	if len(calls) > 1 && allDelegated(calls) {
		var wg sync.WaitGroup
		for _, tc := range calls {
			a.recordCall(tc)
		}
		for _, tc := range calls {
			wg.Go(func() { a.runToolCall(ctx, sess, tc) })
		}
		wg.Wait()
		return ctx.Err() == nil
	}
	for _, tc := range calls {
		if ctx.Err() != nil {
			return false
		}
		a.recordCall(tc)
		a.runToolCall(ctx, sess, tc)
	}
	return ctx.Err() == nil
}

func allDelegated(calls []store.WireToolCall) bool {
	for _, tc := range calls {
		if tc.Function.Name != "subagent" && tc.Function.Name != "pi_agent" {
			return false
		}
	}
	return true
}

func (a *SessionActor) recordCall(tc store.WireToolCall) {
	a.record(store.EventInput{
		Kind:   store.KindToolCall,
		Source: "system",
		Payload: map[string]any{
			"tool_call_id": tc.ID,
			"name":         tc.Function.Name,
			"arguments":    tc.Function.Arguments,
		},
		SearchText: tc.Function.Name + " " + tc.Function.Arguments,
	})
}

func (a *SessionActor) runToolCall(ctx context.Context, sess *store.Session, tc store.WireToolCall) {
	ec := tools.ExecContext{
		SessionID: a.sessionID,
		CallID:    tc.ID,
		Workspace: sess.WorkspacePath,
		Observer:  a.observer,
		OnOutput: func(chunk string) {
			a.mgr.Broadcast(StreamEvent{
				Type:       "tool_output",
				SessionID:  a.sessionID.String(),
				ToolCallID: tc.ID,
				ToolName:   tc.Function.Name,
				Delta:      a.mgr.cfg.Redact(chunk),
			})
		},
	}
	var res tools.Result
	err := a.authorize(ctx, sess, tc)
	if err == nil {
		res, err = a.mgr.tools.Execute(ctx, ec, sess.RequestHeader.Tools, tc.Function.Name, json.RawMessage(tc.Function.Arguments))
	}
	text := res.Text
	interrupted := err != nil && ctx.Err() != nil
	switch {
	case interrupted:
		who := "the user"
		if a.isClosed() {
			who = "a server restart"
		}
		text = strings.TrimSpace(text + "\n[Stopped by " + who + " before it finished.]")
	case err != nil:
		text = strings.TrimSpace(text + "\nError: " + a.mgr.cfg.Redact(err.Error()))
	}
	text += a.repeats.note(tc)
	payload := map[string]any{
		"tool_call_id": tc.ID,
		"name":         tc.Function.Name,
		"content":      text,
		"is_error":     err != nil,
		"interrupted":  interrupted,
	}
	if res.Spilled {
		payload["spilled"] = true
		payload["spill_path"] = res.SpillPath
		payload["orig_bytes"] = res.OrigBytes
	}
	if len(res.Images) > 0 {
		payload["images"] = res.Images
	}
	if res.Change != nil {
		payload["change"] = res.Change
	}
	a.record(store.EventInput{Kind: store.KindToolResult, Source: "system", Payload: payload, SearchText: text})
}

// record appends an event outside the turn's context, so cancellation never loses history.
func (a *SessionActor) record(in store.EventInput) bool {
	if _, err := a.mgr.store.AppendEvent(context.Background(), a.sessionID, in); err != nil {
		log.Printf("session %s: record %s: %v", a.sessionID, in.Kind, err)
		return false
	}
	return true
}

// repairArguments replaces arguments that are not a JSON object. Several chat templates parse them on every
// later request, so one malformed call would otherwise break the session for good.
func repairArguments(calls []store.WireToolCall) {
	for i := range calls {
		var obj map[string]any
		if err := json.Unmarshal([]byte(calls[i].Function.Arguments), &obj); err != nil {
			fixed, _ := json.Marshal(map[string]string{"invalid_arguments": calls[i].Function.Arguments})
			calls[i].Function.Arguments = string(fixed)
		}
	}
}

func (a *SessionActor) appendNotice(format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	a.record(store.EventInput{
		Kind:       store.KindSystemNotice,
		Source:     "system",
		Payload:    map[string]any{"message": msg},
		SearchText: msg,
	})
}

// appendProblem records why a turn ended without a complete answer. People read message; detail is the raw error.
func (a *SessionActor) appendProblem(code, message string, err error) {
	payload := map[string]any{"message": message, "problem": code}
	if err != nil {
		payload["detail"] = store.Truncate(a.mgr.cfg.Redact(err.Error()), 4000)
		log.Printf("session %s: %s %v", a.sessionID, message, err)
	}
	a.record(store.EventInput{Kind: store.KindSystemNotice, Source: "system", Payload: payload, SearchText: message})
}

func (a *SessionActor) appendInterrupted(partial, reason string) {
	a.record(store.EventInput{
		Kind:       store.KindRunInterrupted,
		Source:     "system",
		Payload:    map[string]any{"partial_content": partial, "reason": reason},
		SearchText: partial,
	})
}

// repeatGuard spots a model that keeps making the same call. It only advises; the call still runs.
type repeatGuard struct {
	mu    sync.Mutex
	last  string
	count int
}

func (g *repeatGuard) reset() {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.last, g.count = "", 0
}

func (g *repeatGuard) note(tc store.WireToolCall) string {
	key := tc.Function.Name + "\x00" + tc.Function.Arguments
	g.mu.Lock()
	defer g.mu.Unlock()
	if key != g.last {
		g.last, g.count = key, 0
	}
	g.count++
	switch g.count {
	case 3, 5, 8:
		return fmt.Sprintf("\n[This is the same call %d times in a row. Repeating it will not help: use the result above, change your approach, or tell the user what is blocking you.]", g.count)
	}
	return ""
}
