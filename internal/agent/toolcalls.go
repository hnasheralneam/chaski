package agent

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"log"
	"strings"
	"sync"

	"chaski/internal/config"
	"chaski/internal/store"
	"chaski/internal/tools"
)

// maxParallelReads bounds how many lookups of one response run at the same time.
const maxParallelReads = 8

// parallelReads are the built-in tools that only look things up, so their order among themselves does not matter.
var parallelReads = map[string]bool{
	"read": true, "glob": true, "grep": true, "wiki_list": true, "wiki_search": true, "wiki_read": true,
	"session_search": true, "session_read": true, "web_search": true, "web_read": true,
}

// batchKind says which neighboring calls a call may run together with.
type batchKind int

const (
	runsAlone batchKind = iota
	readsOnly
	delegated // works in its own context
)

// runToolCalls executes one response's tool calls and records each result. It returns false if the turn was canceled.
// Neighboring calls of the same kind run in parallel. Any other call runs alone, after everything before it, so a read
// that follows an edit sees the edit. The model reads note after the last result.
func (a *SessionActor) runToolCalls(ctx context.Context, sess *store.Session, calls []store.WireToolCall, note string) bool {
	for len(calls) > 0 {
		if ctx.Err() != nil {
			return false
		}
		kind, n := a.batchKind(sess, calls[0]), 1
		for kind != runsAlone && n < len(calls) && a.batchKind(sess, calls[n]) == kind {
			n++
		}
		batchNote := ""
		if n == len(calls) {
			batchNote = note
		}
		a.runBatch(ctx, sess, calls[:n], kind, batchNote)
		calls = calls[n:]
	}
	return ctx.Err() == nil
}

func (a *SessionActor) runBatch(ctx context.Context, sess *store.Session, calls []store.WireToolCall, kind batchKind, note string) {
	for _, tc := range calls {
		a.recordCall(tc)
	}
	var wg sync.WaitGroup
	defer wg.Wait()
	// Results are recorded in the order of the calls: some chat templates match them by position.
	results := make([]chan store.EventInput, len(calls))
	recordAll := func() {
		for i, res := range results {
			ev := <-res
			if payload, ok := ev.Payload.(map[string]any); ok && note != "" && i == len(results)-1 {
				payload["content"] = fmt.Sprint(payload["content"], note)
			}
			a.record(ev)
		}
	}
	if kind != readsOnly {
		for i, tc := range calls {
			results[i] = make(chan store.EventInput, 1)
			wg.Go(func() { results[i] <- a.runToolCall(ctx, sess, tc) })
		}
		recordAll()
		return
	}
	slots := make(chan struct{}, maxParallelReads)
	for i, tc := range calls {
		results[i] = make(chan store.EventInput, 1)
		wg.Go(func() {
			slots <- struct{}{}
			defer func() { <-slots }()
			results[i] <- a.runToolCall(ctx, sess, tc)
		})
	}
	recordAll()
}

func (a *SessionActor) batchKind(sess *store.Session, tc store.WireToolCall) batchKind {
	spec, args, _, err := a.resolveCall(sess, tc)
	if err != nil {
		return runsAlone
	}
	// Questions to the user come one at a time, so that "allow for this session" covers the calls after it.
	if action, _ := a.mgr.cfg.CheckApproval(spec, args); action != config.ActionAllow {
		return runsAlone
	}
	if tc.Function.Name == "subagent" || tc.Function.Name == "coding_agent" {
		return delegated
	}
	if !onlyReads(spec) {
		return runsAlone
	}
	return readsOnly
}

func onlyReads(spec config.ToolSpec) bool {
	return spec.Handler == "builtin" && parallelReads[spec.Name] || spec.Handler == "mcp" && spec.ReadOnly
}

// kindOf tells the loop guard what to expect of a call. One that failed did nothing.
func kindOf(spec config.ToolSpec, err error) callKind {
	switch {
	case err != nil || onlyReads(spec):
		return looksUp
	case spec.Handler == "builtin" && spec.Name == "execute":
		return runsCommand
	}
	return acts
}

// resolveCall returns the tool a call really runs, its arguments, and the model's sentence for the user, which may be
// next to a gateway's own arguments or among those of the tool it runs.
func (a *SessionActor) resolveCall(sess *store.Session, tc store.WireToolCall) (spec config.ToolSpec, args json.RawMessage, why string, err error) {
	outer, why := config.TakeApprovalReason(json.RawMessage(tc.Function.Arguments))
	spec, args, err = a.mgr.tools.Resolve(sess.RequestHeader.Tools, tc.Function.Name, outer)
	if err != nil {
		return spec, args, why, err
	}
	args, inner := config.TakeApprovalReason(args)
	return spec, args, cmp.Or(why, inner), nil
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

// runToolCall executes one call and returns its result for the log.
func (a *SessionActor) runToolCall(ctx context.Context, sess *store.Session, tc store.WireToolCall) store.EventInput {
	shown := a.mgr.cfg.StreamRedactor()
	show := func(text string) {
		if text == "" {
			return
		}
		a.mgr.Broadcast(StreamEvent{
			Type:       "tool_output",
			SessionID:  a.sessionID.String(),
			ToolCallID: tc.ID,
			ToolName:   tc.Function.Name,
			Delta:      text,
		})
	}
	ec := tools.ExecContext{
		SessionID:    a.sessionID,
		RootID:       rootOf(sess),
		CallID:       tc.ID,
		Workspace:    sess.WorkspacePath,
		LocalFolders: sess.LocalFolders,
		Observer:     a.observer,
		OnOutput:     func(chunk string) { show(shown.Next(chunk)) },
	}
	var res tools.Result
	spec, args, why, err := a.resolveCall(sess, tc)
	if err == nil {
		err = a.authorize(ctx, sess, tc.ID, spec, args, why)
	}
	if err == nil {
		res, err = a.mgr.tools.Execute(ctx, ec, spec, args)
		show(shown.Rest())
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
	// Rewording the reason does not make it another call.
	same := tc
	bare, _ := config.TakeApprovalReason(json.RawMessage(tc.Function.Arguments))
	same.Function.Arguments = string(bare)
	text += a.repeats.note(same, kindOf(spec, err), text, res, err != nil && !interrupted)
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
	if res.Shown != "" {
		payload["shown"] = res.Shown
	}
	if res.Panel != nil {
		payload["panel"] = res.Panel
	}
	return store.EventInput{Kind: store.KindToolResult, Source: "system", Payload: payload, SearchText: text}
}

// record appends an event outside the turn's context, so cancellation never loses history.
func (a *SessionActor) record(in store.EventInput) bool {
	_, ok := a.recordEvent(in)
	return ok
}

// recordEvent appends an event outside the turn's context and returns it so callers can reuse it without re-querying.
func (a *SessionActor) recordEvent(in store.EventInput) (*store.Event, bool) {
	ev, err := a.mgr.store.AppendEvent(context.Background(), a.sessionID, in)
	if err != nil {
		log.Printf("session %s: record %s: %v", a.sessionID, in.Kind, err)
		return nil, false
	}
	return ev, true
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
