package agent

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"chaski/internal/llm"
	"chaski/internal/store"
	"chaski/internal/tools"
)

const maxStepsPerTurn = 30

func (a *SessionActor) executeTurn(ctx context.Context, msg QueuedMessage) {
	sess, err := a.mgr.store.GetSession(ctx, a.sessionID)
	if err != nil {
		return
	}

	surface, err := a.mgr.store.DeriveSurface(ctx, a.sessionID)
	if err != nil {
		return
	}
	if surface.HasUnmatchedCompact {
		_, _ = a.mgr.store.AppendEvent(context.Background(), a.sessionID, store.EventInput{
			Kind:    store.KindCompactionEnd,
			Source:  "system",
			Payload: map[string]any{"recovered": true},
		})
	}

	wireContent, ctxHash := a.attachVolatileContext(sess.WorkspacePath, msg.Text, surface.LastContextHash)
	_, err = a.mgr.store.AppendEvent(context.Background(), a.sessionID, store.EventInput{
		Kind:   store.KindUserMessage,
		Source: msg.Source,
		Payload: map[string]any{
			"content":      msg.Text,
			"wire_content": wireContent,
			"context_hash": ctxHash,
		},
		SearchText: msg.Text,
	})
	if err != nil {
		return
	}

	if a.mgr.cfg.Sessions.AutoTitleMode == "start" {
		a.maybeGenerateTitle(sess, msg.Text, "")
	}

	_, modelCfg, err := a.mgr.cfg.ResolveModel(sess.ModelAlias)
	if err != nil {
		a.appendNotice(fmt.Sprintf("Model error: %v", err))
		return
	}

	overflowRetried := false
	for step := 0; step < maxStepsPerTurn; step++ {
		if ctx.Err() != nil {
			a.persistInterrupted("")
			return
		}

		if a.mgr.compactor != nil {
			if _, err := a.mgr.compactor.MaybeCompact(ctx, sess); err != nil {
				a.appendNotice(fmt.Sprintf("Compaction warning: %v", err))
			}
		}

		surface, err = a.mgr.store.DeriveSurface(ctx, a.sessionID)
		if err != nil {
			a.appendNotice(fmt.Sprintf("Surface error: %v", err))
			return
		}

		var partial strings.Builder
		resp, err := a.mgr.llm.StreamChat(ctx, llm.ChatRequest{
			Model:        modelCfg.Model,
			SystemPrompt: sess.RequestHeader.SystemPrompt,
			ToolsJSON:    sess.RequestHeader.ToolsJSON,
			Messages:     surface.Messages,
		}, func(d llm.StreamDelta) {
			if d.ContentDelta != "" {
				partial.WriteString(d.ContentDelta)
				a.mgr.Broadcast(StreamEvent{
					Type:      "assistant_delta",
					SessionID: a.sessionID.String(),
					Delta:     d.ContentDelta,
				})
			}
		})

		if err != nil {
			if ctx.Err() != nil {
				a.persistInterrupted(partial.String())
				return
			}
			if errors.Is(err, llm.ErrContextOverflow) && a.mgr.compactor != nil && !overflowRetried {
				overflowRetried = true
				if ok, cerr := a.mgr.compactor.RepairOverflow(ctx, sess); cerr == nil && ok {
					continue
				}
			}
			a.appendNotice(fmt.Sprintf("LLM error: %v", err))
			return
		}
		overflowRetried = false

		_, err = a.mgr.store.AppendEvent(context.Background(), a.sessionID, store.EventInput{
			Kind:   store.KindAssistantMessage,
			Source: "system",
			Payload: map[string]any{
				"content":      resp.Content,
				"tool_calls":   resp.ToolCalls,
				"request_json": json.RawMessage(resp.RequestJSON),
			},
			Telemetry:  resp.Telemetry,
			SearchText: resp.Content,
		})
		if err != nil {
			return
		}

		if len(resp.ToolCalls) == 0 {
			if mode := a.mgr.cfg.Sessions.AutoTitleMode; mode == "completion" || mode == "" {
				a.maybeGenerateTitle(sess, msg.Text, resp.Content)
			}
			return
		}

		for _, tc := range resp.ToolCalls {
			if ctx.Err() != nil {
				a.persistInterrupted("")
				return
			}
			_, _ = a.mgr.store.AppendEvent(context.Background(), a.sessionID, store.EventInput{
				Kind:   store.KindToolCall,
				Source: "system",
				Payload: map[string]any{
					"tool_call_id": tc.ID,
					"name":         tc.Function.Name,
					"arguments":    tc.Function.Arguments,
				},
				SearchText: tc.Function.Name + " " + tc.Function.Arguments,
			})

			ec := tools.ExecContext{
				SessionID: a.sessionID,
				Workspace: sess.WorkspacePath,
				Observer:  a.observer,
				OnOutput: func(chunk string) {
					a.mgr.Broadcast(StreamEvent{
						Type:       "tool_output",
						SessionID:  a.sessionID.String(),
						ToolCallID: tc.ID,
						ToolName:   tc.Function.Name,
						Delta:      chunk,
					})
				},
			}
			res, terr := a.mgr.tools.Execute(ctx, ec, sess.RequestHeader.Tools, tc.Function.Name, json.RawMessage(tc.Function.Arguments))
			outText := res.Text
			isErr := false
			if terr != nil {
				if ctx.Err() != nil {
					a.persistInterrupted("")
					return
				}
				outText = "Error: " + terr.Error()
				isErr = true
			}

			_, _ = a.mgr.store.AppendEvent(context.Background(), a.sessionID, store.EventInput{
				Kind:   store.KindToolResult,
				Source: "system",
				Payload: map[string]any{
					"tool_call_id": tc.ID,
					"name":         tc.Function.Name,
					"content":      outText,
					"is_error":     isErr,
					"spilled":      res.Spilled,
					"spill_path":   res.SpillPath,
					"spill_sha256": res.SHA256,
					"orig_bytes":   res.OrigBytes,
				},
				SearchText: outText,
			})
		}
	}
}

func (a *SessionActor) attachVolatileContext(workspace, userText, lastHash string) (string, string) {
	var pages []string
	if a.mgr.wiki != nil {
		pages, _ = a.mgr.wiki.List()
	}
	block := fmt.Sprintf("[Context: date=%s | workspace=%s | wiki_pages=%s]",
		time.Now().Format("2006-01-02"), workspace, strings.Join(pages, ","))
	sum := sha256.Sum256([]byte(block))
	h := hex.EncodeToString(sum[:8])
	if h == lastHash {
		return userText, lastHash
	}
	return block + "\n\n" + userText, h
}

func (a *SessionActor) persistInterrupted(partial string) {
	_, _ = a.mgr.store.AppendEvent(context.Background(), a.sessionID, store.EventInput{
		Kind:       store.KindRunInterrupted,
		Source:     "system",
		Payload:    map[string]any{"partial_content": partial},
		SearchText: partial,
	})
}

func (a *SessionActor) appendNotice(msg string) {
	_, _ = a.mgr.store.AppendEvent(context.Background(), a.sessionID, store.EventInput{
		Kind:       store.KindSystemNotice,
		Source:     "system",
		Payload:    map[string]any{"message": msg},
		SearchText: msg,
	})
}

func (a *SessionActor) maybeGenerateTitle(sess *store.Session, userMsg, assistantMsg string) {
	if sess.Title != "New Session" {
		return
	}
	_, fastModel, err := a.mgr.cfg.ResolveModel("fast")
	if err != nil {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		var prompt string
		if assistantMsg == "" {
			prompt = fmt.Sprintf("Generate a crisp 3-6 word title (plain text, no quotes) for this conversation.\nUser: %s",
				truncate(userMsg, 300))
		} else {
			prompt = fmt.Sprintf("Generate a crisp 3-6 word title (plain text, no quotes) for this conversation.\nUser: %s\nAssistant: %s",
				truncate(userMsg, 300), truncate(assistantMsg, 300))
		}
		resp, err := a.mgr.llm.StreamChat(ctx, llm.ChatRequest{
			Model:    fastModel.Model,
			Messages: []store.WireMessage{{Role: "user", Content: prompt}},
		}, nil)
		if err != nil {
			return
		}
		title := strings.Trim(strings.TrimSpace(resp.Content), `"'`)
		if title != "" && len(title) <= 80 {
			_ = a.mgr.store.UpdateSessionTitle(ctx, sess.ID, title)
		}
	}()
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}
