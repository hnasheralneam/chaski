package agent

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log"
	"strings"

	"chaski/internal/llm"
	"chaski/internal/store"
)

func (a *SessionActor) executeTurn(ctx context.Context, msg QueuedMessage) TurnResult {
	sess, err := a.mgr.store.GetSession(context.Background(), a.sessionID)
	if err != nil {
		log.Printf("session %s: load: %v", a.sessionID, err)
		return failed(err)
	}
	events, err := a.mgr.store.ListEvents(context.Background(), a.sessionID)
	if err != nil {
		log.Printf("session %s: load history: %v", a.sessionID, err)
		return failed(err)
	}
	events = store.ActiveEvents(events)
	surface := store.BuildSurface(events)
	if surface.HasUnmatchedCompact {
		a.record(store.EventInput{Kind: store.KindCompactionEnd, Source: "system", Payload: map[string]any{"recovered": true}})
	}

	a.repeats.reset()
	if msg.resume {
		if !resumable(events) {
			return TurnResult{Status: TurnStopped}
		}
		if !a.record(store.EventInput{
			Kind: store.KindRunResumed, Source: msg.Source,
			Payload: map[string]any{"wire_content": resumeNote(events, surface)},
		}) {
			return TurnResult{Status: TurnFailed, Problem: "The session could not be continued."}
		}
		return a.runSteps(ctx, sess)
	}
	if !a.record(store.EventInput{
		Kind:       store.KindUserMessage,
		Source:     msg.Source,
		Payload:    a.userPayload(sess, msg, events, surface),
		SearchText: msg.Text,
	}) {
		return TurnResult{Status: TurnFailed, Problem: "The message could not be saved."}
	}
	if msg.jobID != "" {
		a.mgr.tools.Jobs.MarkReported(msg.jobID)
	}

	titleMode := a.mgr.cfg.AutoTitleMode()
	if titleMode == "start" {
		a.generateTitle(sess, msg.Text, "")
	}
	result := a.runSteps(ctx, sess)
	if titleMode == "completion" {
		a.generateTitle(sess, msg.Text, result.Answer)
	}
	return result
}

func failed(err error) TurnResult {
	return TurnResult{Status: TurnFailed, Problem: err.Error()}
}

// runSteps alternates model calls and tool calls until the model answers.
func (a *SessionActor) runSteps(ctx context.Context, sess *store.Session) TurnResult {
	answer := ""
	fail := func(code, message string, err error) TurnResult {
		a.appendProblem(code, message, err)
		return TurnResult{Status: TurnFailed, Answer: answer, Problem: message}
	}
	stopped := func(partial string) TurnResult {
		reason := "stopped"
		if a.isClosed() {
			reason = "restart"
		}
		a.appendInterrupted(partial, reason)
		return TurnResult{Status: TurnStopped, Answer: cmp.Or(partial, answer)}
	}

	_, model, err := a.mgr.cfg.ResolveModel(sess.ModelAlias)
	if err != nil {
		return fail("model_missing", "This session's model is not set up. Continue with another one.", err)
	}
	maxSteps := a.mgr.cfg.Settings().MaxSteps
	if maxSteps <= 0 {
		maxSteps = 100
	}

	overflowRetried := false
	for step := 0; step < maxSteps; step++ {
		if ctx.Err() != nil {
			return stopped("")
		}
		if a.mgr.compactor != nil {
			if _, err := a.mgr.compactor.MaybeCompact(ctx, sess); err != nil && ctx.Err() == nil {
				a.appendNotice("Compaction warning: %v", err)
			}
		}
		surface, err := a.mgr.store.DeriveSurface(context.Background(), a.sessionID)
		if err != nil {
			return fail("failed", "The conversation could not be loaded.", err)
		}

		var partial strings.Builder
		resp, err := a.mgr.llm.StreamChat(ctx, llm.ChatRequest{
			Model:        model.Model,
			SystemPrompt: sess.RequestHeader.SystemPrompt,
			ToolsJSON:    sess.RequestHeader.ToolsJSON,
			Messages:     surface.Messages,
			Effort:       sess.Effort,
			TextOnly:     model.TextOnly,
		}, func(d llm.StreamDelta) {
			if d.Retry != nil {
				code, message := llm.Explain(d.Retry)
				a.mgr.Broadcast(StreamEvent{Type: "stream_retry", SessionID: a.sessionID.String(), Status: code, Data: message})
				return
			}
			if d.ReasoningDelta != "" {
				a.mgr.Broadcast(StreamEvent{Type: "reasoning_delta", SessionID: a.sessionID.String(), Delta: d.ReasoningDelta})
				return
			}
			partial.WriteString(d.ContentDelta)
			a.mgr.Broadcast(StreamEvent{Type: "assistant_delta", SessionID: a.sessionID.String(), Delta: d.ContentDelta})
		})
		if err != nil {
			if ctx.Err() != nil {
				return stopped(partial.String())
			}
			if errors.Is(err, llm.ErrContextOverflow) && a.mgr.compactor != nil && !overflowRetried {
				overflowRetried = true
				if ok, cerr := a.mgr.compactor.RepairOverflow(ctx, sess); cerr == nil && ok {
					continue
				}
			}
			if partial.Len() > 0 {
				a.appendInterrupted(partial.String(), "error")
			}
			code, message := llm.Explain(err)
			return fail(code, message, err)
		}
		overflowRetried = false

		repairArguments(resp.ToolCalls)
		if !a.recordAnswer(sess, model.Model, resp) {
			return TurnResult{Status: TurnFailed, Answer: answer, Problem: "The answer could not be saved."}
		}
		answer = cmp.Or(resp.Content, answer)
		if len(resp.ToolCalls) == 0 {
			if resp.Truncated {
				a.appendProblem("truncated", "The answer was cut off at the model's output limit.", nil)
			} else if resp.Content == "" {
				return fail("empty", "The model returned an empty answer.", nil)
			}
			return TurnResult{Status: TurnOK, Answer: answer}
		}
		if !a.runToolCalls(ctx, sess, resp.ToolCalls) {
			return stopped("")
		}
	}
	problem := fmt.Sprintf("Paused after %d steps without a final answer.", maxSteps)
	a.appendProblem("paused", problem, nil)
	return TurnResult{Status: TurnPaused, Answer: answer, Problem: problem}
}

func (a *SessionActor) recordAnswer(sess *store.Session, model string, resp *llm.ChatResponse) bool {
	payload := map[string]any{
		"content":     resp.Content,
		"tool_calls":  resp.ToolCalls,
		"model":       model,
		"effort":      resp.Effort,
		"header_hash": sess.RequestHeader.HeaderHash,
	}
	if resp.Truncated {
		payload["truncated"] = true
	}
	if resp.Reasoning != "" {
		payload["reasoning"] = resp.Reasoning
	}
	return a.record(store.EventInput{
		Kind: store.KindAssistantMessage, Source: "system", Payload: payload,
		Telemetry: resp.Telemetry, SearchText: resp.Content,
	})
}
