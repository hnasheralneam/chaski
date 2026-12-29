package agent

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"

	"chaski/internal/compaction"
	"chaski/internal/config"
	"chaski/internal/llm"
	"chaski/internal/store"
)

type loadedCompactor interface {
	MaybeCompactLoaded(ctx context.Context, sess *store.Session, events []store.Event, surface *store.Surface, about func() compaction.Context) (bool, error)
}

func (a *SessionActor) executeTurn(ctx context.Context, msg QueuedMessage) TurnResult {
	preflightStart := time.Now()
	sess, err := a.mgr.store.GetSession(context.Background(), a.sessionID)
	if err != nil {
		log.Printf("session %s: load: %v", a.sessionID, err)
		return failed(err)
	}
	read := a.mgr.store.LiveEvents
	if msg.resume {
		read = a.mgr.store.ListEvents // the last turn may be behind a checkpoint
	}
	events, err := read(context.Background(), a.sessionID)
	if err != nil {
		log.Printf("session %s: load history: %v", a.sessionID, err)
		return failed(err)
	}
	active := store.ActiveEvents(events)
	surface := store.BuildSurface(active)
	if surface.HasUnmatchedCompact {
		if ev, ok := a.recordEvent(store.EventInput{Kind: store.KindCompactionEnd, Source: "system", Payload: map[string]any{"recovered": true}}); ok {
			events = append(events, *ev)
			active = append(active, *ev)
		}
	}

	a.turnGoal = ""
	if sess.Goal != nil {
		a.turnGoal = sess.Goal.ID
	}
	a.repeats.begin(a.taskOf(msg))
	if msg.resume {
		if !resumable(active) {
			return TurnResult{Status: TurnStopped}
		}
		ev, ok := a.recordEvent(store.EventInput{
			Kind: store.KindRunResumed, Source: msg.Source,
			Payload: map[string]any{"wire_content": resumeNote(active, surface)},
		})
		if !ok {
			return TurnResult{Status: TurnFailed, Problem: "The session could not be continued."}
		}
		events = append(events, *ev)
		return a.runSteps(ctx, sess, events, preflightStart, nil)
	}
	ev, ok := a.recordEvent(store.EventInput{
		Kind:       store.KindUserMessage,
		Source:     msg.Source,
		Payload:    a.userPayload(sess, msg, active, surface),
		SearchText: msg.Text,
	})
	if !ok {
		return TurnResult{Status: TurnFailed, Problem: "The message could not be saved."}
	}
	events = append(events, *ev)
	if msg.jobID != "" {
		a.mgr.tools.Jobs.MarkReported(msg.jobID)
	}

	titleMode := a.mgr.cfg.AutoTitleMode()
	var firstToken chan struct{}
	var markFirstToken func()
	if titleMode == "start" {
		firstToken = make(chan struct{})
		var once sync.Once
		markFirstToken = func() { once.Do(func() { close(firstToken) }) }
		defer markFirstToken()
		a.generateTitle(sess, msg.Text, "", firstToken)
	}
	result := a.runSteps(ctx, sess, events, preflightStart, markFirstToken)
	if titleMode == "completion" {
		a.generateTitle(sess, msg.Text, result.Answer, nil)
	}
	return result
}

// taskOf names what a turn works on. The rounds of a goal share one task until the user steps in; reports of
// background work go on with whatever was being done.
func (a *SessionActor) taskOf(msg QueuedMessage) string {
	_, gen := a.goalState()
	switch msg.Source {
	case SourceGoal:
		return fmt.Sprintf("goal %s %d", a.turnGoal, gen)
	case SourceJob, SourceSubagent:
		return a.repeats.currentTask()
	}
	return msg.ID
}

func failed(err error) TurnResult {
	return TurnResult{Status: TurnFailed, Problem: err.Error()}
}

// runSteps alternates model calls and tool calls until the model answers.
func (a *SessionActor) runSteps(ctx context.Context, sess *store.Session, preloaded []store.Event, preflightStart time.Time, onFirstToken func()) TurnResult {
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

	_, model, err := a.mgr.cfg.SessionModel(sess.ModelAlias)
	if errors.Is(err, config.ErrNoModel) {
		return fail("model_missing", "No model is set up yet. Add one on the Settings page.", err)
	}
	if err != nil {
		return fail("model_missing", "This session's model is not set up. Continue with another one.", err)
	}
	fallbacks := a.mgr.cfg.FallbackModels(model)
	settings := a.mgr.cfg.Settings()
	maxSteps, pauses, reminds := settings.MaxSteps, settings.StepCheck == config.StepsPause, settings.StepCheck == config.StepsRemind

	about := a.aboutSession(sess)
	overflowRetried, correcting := false, false
	limit, stretch := maxSteps, planStretch{plan: a.plan()}
	for step := 0; ; step++ {
		if pauses && step >= limit {
			if !a.continuePlan(&stretch, step) {
				break
			}
			limit += maxSteps
		}
		if ctx.Err() != nil {
			return stopped("")
		}
		events := preloaded
		preloaded = nil
		if events == nil {
			preflightStart = time.Now()
			var err error
			events, err = a.mgr.store.LiveEvents(context.Background(), a.sessionID)
			if err != nil {
				return fail("failed", "The conversation could not be loaded.", err)
			}
		}
		surface := store.BuildSurface(events)
		if a.mgr.compactor != nil {
			var compacted bool
			var err error
			if lc, ok := a.mgr.compactor.(loadedCompactor); ok {
				compacted, err = lc.MaybeCompactLoaded(ctx, sess, events, surface, about)
			} else {
				compacted, err = a.mgr.compactor.MaybeCompact(ctx, sess, about)
			}
			if err != nil && ctx.Err() == nil {
				a.appendNotice("Compaction warning: %v", err)
			}
			if compacted {
				a.repeats.forget()
				surface, err = a.mgr.store.DeriveSurface(context.Background(), a.sessionID)
				if err != nil {
					return fail("failed", "The conversation could not be loaded.", err)
				}
			}
		}

		preflightMs := time.Since(preflightStart).Milliseconds()
		var partial strings.Builder
		resp, err := a.mgr.llm.StreamChat(ctx, llm.ChatRequest{
			Endpoint:     model.Endpoint,
			Model:        model.Model,
			SystemPrompt: sess.RequestHeader.SystemPrompt,
			ToolsJSON:    sess.RequestHeader.ToolsJSON,
			Messages:     surface.Messages,
			Effort:       sess.Effort,
			TextOnly:     model.TextOnly,
			HasFallback:  len(fallbacks) > 0,
		}, func(d llm.StreamDelta) {
			if d.Retry != nil {
				code, message := llm.Explain(d.Retry)
				a.mgr.Broadcast(StreamEvent{Type: "stream_retry", SessionID: a.sessionID.String(), Status: code, Data: message})
				return
			}
			if onFirstToken != nil {
				onFirstToken()
			}
			if d.ToolName != "" {
				a.mgr.Broadcast(StreamEvent{Type: "tool_delta", SessionID: a.sessionID.String(), ToolName: d.ToolName, Data: d.ToolBytes})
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
				if ok, cerr := a.mgr.compactor.RepairOverflow(ctx, sess, about); cerr == nil && ok {
					a.repeats.forget()
					continue
				}
			}
			if errors.Is(err, llm.ErrRunaway) && !correcting {
				kept := llm.TrimRunaway(partial.String())
				if kept != "" {
					a.appendInterrupted(kept, "error")
				}
				return a.pauseLoop(runawayProblem, cmp.Or(kept, answer))
			}
			if partial.Len() == 0 {
				if next, rest, ok := a.fallBack(model, fallbacks, err); ok {
					model, fallbacks = next, rest
					step-- // the failed call was not a step
					continue
				}
			}
			if partial.Len() > 0 {
				a.appendInterrupted(partial.String(), "error")
			}
			if correcting { // the answer itself is complete
				a.appendNotice("The images could not be corrected.")
				return TurnResult{Status: TurnOK, Answer: answer}
			}
			code, message := llm.Explain(err)
			return fail(code, message, err)
		}
		overflowRetried = false
		resp.Telemetry.PreflightMs = preflightMs

		repairArguments(resp.ToolCalls)
		a.mgr.Broadcast(StreamEvent{Type: "assistant_end", SessionID: a.sessionID.String()})
		if !a.recordAnswer(sess, model.Model, resp) {
			return TurnResult{Status: TurnFailed, Answer: answer, Problem: "The answer could not be saved."}
		}
		answer = cmp.Or(resp.Content, answer)
		if len(resp.ToolCalls) == 0 {
			if resp.Truncated {
				a.appendProblem("truncated", "The answer was cut off at the model's output limit.", nil)
			} else if resp.Content == "" && !correcting {
				return fail("empty", "The model returned an empty answer.", nil)
			}
			if sess.ParentID == nil && !correcting && !(pauses && step+1 >= limit) {
				if broken := a.brokenImages(sess.WorkspacePath, resp.Content); broken != "" && a.askForImages(broken) {
					correcting = true
					continue
				}
			}
			return TurnResult{Status: TurnOK, Answer: answer}
		}
		a.repeats.announce(resp.Content, resp.Reasoning)
		note := ""
		if reminds && step+1 >= limit {
			note = fmt.Sprintf(stepReminder, step+1)
			limit += maxSteps
		}
		if !a.runToolCalls(ctx, sess, resp.ToolCalls, note) {
			return stopped("")
		}
		if steered, err := a.steer(sess); err != nil {
			return fail("failed", "The message could not be saved.", err)
		} else if steered {
			// The user stepped in, so what came before no longer counts.
			correcting = false
			limit, stretch = step+1+maxSteps, planStretch{plan: a.plan()}
			continue
		}
		if problem := a.repeats.endStep(); problem != "" {
			return a.pauseLoop(problem, answer)
		}
	}
	problem := fmt.Sprintf("Paused after %d steps without a final answer.", limit)
	a.appendPaused(problem)
	return TurnResult{Status: TurnPaused, Answer: answer, Problem: problem}
}

// pauseLoop ends a turn whose model goes around in circles.
func (a *SessionActor) pauseLoop(problem, answer string) TurnResult {
	a.record(store.EventInput{
		Kind: store.KindSystemNotice, Source: "system", SearchText: problem,
		Payload: map[string]any{"message": problem, "problem": "paused", "looped": true},
	})
	return TurnResult{Status: TurnPaused, Answer: answer, Problem: problem, Looped: true}
}

// stepReminder goes with a tool result, so the turn is not interrupted.
const stepReminder = "\n[This turn has taken %d steps. Check your progress against what the user asked for. If you are getting closer, carry on. If not, change your approach, or tell the user what is blocking you.]"

const steerNote = "[The user sent this while you were working. Take it into account and carry on with the task, unless this message replaces it.]"

// steer adds the messages sent for the running turn to the conversation, and reports whether there were any. They are
// messages of their own rather than part of a tool result, so the model knows they come from the user.
func (a *SessionActor) steer(sess *store.Session) (bool, error) {
	taken := a.takeSteering()
	for i, msg := range taken {
		msg.note = steerNote
		events, err := a.mgr.store.LiveEvents(context.Background(), a.sessionID)
		if err == nil {
			events = store.ActiveEvents(events)
			payload := a.userPayload(sess, msg, events, store.BuildSurface(events))
			payload["steered"] = true
			_, err = a.mgr.store.AppendEvent(context.Background(), a.sessionID, store.EventInput{
				Kind: store.KindUserMessage, Source: msg.Source, Payload: payload, SearchText: msg.Text,
			})
		}
		if err != nil {
			for _, lost := range taken[i:] {
				a.appendUnsent(lost)
			}
			return false, err
		}
		a.repeats.begin(msg.ID)
	}
	return len(taken) > 0, nil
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
