package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"chaski/internal/llm"
	"chaski/internal/store"
	"chaski/internal/tools"

	"github.com/google/uuid"
)

// RunSubagent executes an isolated child agent loop with subagent stripped from its tool catalog.
func (m *Manager) RunSubagent(ctx context.Context, parentSessionID uuid.UUID, argsJSON json.RawMessage) (string, error) {
	var a struct {
		Task       string `json:"task"`
		ModelAlias string `json:"model_alias"`
		MaxSteps   int    `json:"max_steps"`
	}
	if err := json.Unmarshal(argsJSON, &a); err != nil {
		return "", err
	}
	if strings.TrimSpace(a.Task) == "" {
		return "", fmt.Errorf("subagent task is required")
	}
	if a.ModelAlias == "" {
		a.ModelAlias = "fast"
	}
	if a.MaxSteps <= 0 || a.MaxSteps > 30 {
		a.MaxSteps = 20
	}

	sess, err := m.store.GetSession(ctx, parentSessionID)
	if err != nil {
		return "", err
	}
	_, modelCfg, err := m.cfg.ResolveModel(a.ModelAlias)
	if err != nil {
		return "", err
	}
	childHeader, err := sess.RequestHeader.StripTools("subagent")
	if err != nil {
		return "", err
	}

	m.emitSubagent(parentSessionID, "started", a.Task)
	msgs := []store.WireMessage{{Role: "user", Content: a.Task}}
	obs := tools.NewFileObserver()

	for step := 0; step < a.MaxSteps; step++ {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		resp, err := m.llm.StreamChat(ctx, llm.ChatRequest{
			Model:        modelCfg.Model,
			SystemPrompt: childHeader.SystemPrompt,
			ToolsJSON:    childHeader.ToolsJSON,
			Messages:     msgs,
		}, nil)
		if err != nil {
			return "", err
		}
		msgs = append(msgs, store.WireMessage{
			Role:      "assistant",
			Content:   resp.Content,
			ToolCalls: resp.ToolCalls,
		})
		if len(resp.ToolCalls) == 0 {
			m.emitSubagent(parentSessionID, "completed", truncate(resp.Content, 200))
			return resp.Content, nil
		}
		for _, tc := range resp.ToolCalls {
			m.emitSubagent(parentSessionID, "tool", tc.Function.Name)
			ec := tools.ExecContext{
				SessionID: parentSessionID,
				Workspace: sess.WorkspacePath,
				Observer:  obs,
			}
			res, terr := m.tools.Execute(ctx, ec, childHeader.Tools, tc.Function.Name, json.RawMessage(tc.Function.Arguments))
			outText := res.Text
			if terr != nil {
				outText = "Error: " + terr.Error()
			}
			msgs = append(msgs, store.WireMessage{
				Role:       "tool",
				ToolCallID: tc.ID,
				Name:       tc.Function.Name,
				Content:    outText,
			})
		}
	}
	m.emitSubagent(parentSessionID, "max_steps", fmt.Sprintf("reached %d steps", a.MaxSteps))
	return "Subagent reached max_steps without a final response.", nil
}

func (m *Manager) emitSubagent(sessionID uuid.UUID, status, detail string) {
	_, _ = m.store.AppendEvent(context.Background(), sessionID, store.EventInput{
		Kind:   store.KindSubagentEvent,
		Source: "subagent",
		Payload: map[string]any{
			"status": status,
			"detail": detail,
		},
		SearchText: status + " " + detail,
	})
	m.Broadcast(StreamEvent{
		Type:      "subagent_event",
		SessionID: sessionID.String(),
		Status:    status,
		Delta:     detail,
	})
}
