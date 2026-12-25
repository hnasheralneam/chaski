package agent

import (
	"context"
	"errors"

	"chaski/internal/llm"
	"chaski/internal/store"

	"github.com/google/uuid"
)

const asidePrompt = `[Side question from the user. Answer it briefly from this conversation and what you know. Do not call tools and do not continue the task. You may be in the middle of a turn: calls without a result can still be running. This exchange is not saved.]

`

var errAsideTools = errors.New("the model tried to use a tool instead of answering; ask this as a normal message")

// Aside answers a question about a session without touching it: a running turn goes on, and nothing is recorded.
// The request repeats the session's prompt and tools unchanged, so the gateway can reuse its cached prefix.
func (m *Manager) Aside(ctx context.Context, sessionID uuid.UUID, question string, onDelta func(string)) (string, error) {
	sess, err := m.store.GetSession(ctx, sessionID)
	if err != nil {
		return "", err
	}
	_, model, err := m.cfg.SessionModel(sess.ModelAlias)
	if err != nil {
		return "", err
	}
	surface, err := m.store.DeriveSurface(ctx, sessionID)
	if err != nil {
		return "", err
	}
	resp, err := m.llm.StreamChat(ctx, llm.ChatRequest{
		Endpoint:     model.Endpoint,
		Model:        model.Model,
		SystemPrompt: sess.RequestHeader.SystemPrompt,
		ToolsJSON:    sess.RequestHeader.ToolsJSON,
		Messages:     append(surface.Messages, store.WireMessage{Role: "user", Content: asidePrompt + question}),
		Effort:       sess.Effort,
		TextOnly:     model.TextOnly,
	}, func(d llm.StreamDelta) {
		if d.ContentDelta != "" && onDelta != nil {
			onDelta(d.ContentDelta)
		}
	})
	if err != nil {
		return "", err
	}
	if resp.Content == "" {
		if len(resp.ToolCalls) > 0 {
			return "", errAsideTools
		}
		return "", errors.New("the model returned an empty answer")
	}
	return resp.Content, nil
}

// EffortLevels returns the reasoning efforts a model is known to accept, or nil when any may work.
func (m *Manager) EffortLevels(endpoint, model string) []string {
	return m.llm.EffortLevels(endpoint, model)
}
