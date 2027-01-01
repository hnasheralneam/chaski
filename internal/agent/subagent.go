package agent

import (
	"cmp"
	"context"
	"errors"
	"strings"

	"chaski/internal/store"
	"chaski/internal/tools"

	"github.com/google/uuid"
)

// delegationTools are kept from subagents: they work on one task and do not start others.
var delegationTools = []string{"subagent", "schedule", goalTool}

type subagentArgs struct {
	Description     string `json:"description"`
	Task            string `json:"task"`
	ModelAlias      string `json:"model_alias"`
	RunInBackground bool   `json:"run_in_background"`
}

// RunSubagent gives a task to a child session, which has its own context, transcript, and stop button, and
// returns its final message.
func (m *Manager) RunSubagent(ctx context.Context, ec tools.ExecContext, a subagentArgs) (tools.Output, error) {
	if strings.TrimSpace(a.Task) == "" {
		return tools.Output{}, errors.New("subagent task is required")
	}
	parent, err := m.store.GetSession(ctx, ec.SessionID)
	if err != nil {
		return tools.Output{}, err
	}
	resolve, wanted := m.cfg.SessionModel, parent.ModelAlias
	if a.ModelAlias != "" {
		resolve, wanted = m.cfg.ResolveModel, a.ModelAlias
	}
	alias, _, err := resolve(wanted)
	if err != nil {
		return tools.Output{}, err
	}
	header, err := parent.RequestHeader.StripTools(delegationTools...)
	if err != nil {
		return tools.Output{}, err
	}
	child, err := m.store.CreateSession(ctx, store.NewSession{
		Title: cleanTitle(cmp.Or(a.Description, a.Task)), ModelAlias: alias, WorkspacePath: parent.WorkspacePath, Header: header,
		Effort: parent.Effort, Approval: parent.Approval, LocalFolders: parent.LocalFolders, Hidden: true, ParentID: &parent.ID, ParentCallID: ec.CallID,
	})
	if err != nil {
		return tools.Output{}, err
	}
	run := func(ctx context.Context) TurnResult {
		ctx, done := m.helpers.start(ctx, child.ID)
		defer done()
		free, ok := m.helpers.take(ctx, m.maxHelpers)
		if !ok {
			return TurnResult{Status: TurnStopped}
		}
		defer free()
		return m.Run(ctx, child.ID, a.Task, SourceAgent)
	}
	m.recordActivity(store.KindSubagentEvent, parent.ID, map[string]any{
		"tool_call_id": ec.CallID, "status": "started", "session_id": child.ID,
	})

	if a.RunInBackground {
		done := m.helpers.startBackground(parent.ID)
		m.childChanged(parent.ID)
		go func() {
			defer func() {
				done()
				m.childChanged(parent.ID)
			}()
			res := run(context.Background())
			m.wake(parent.ID, newMessage("[Subagent \""+child.Title+"\" finished]\n"+subagentReport(res), SourceSubagent, nil))
		}()
		return tools.Output{Text: "Subagent started in the background. Its report arrives as a message when it is done; do not wait for it."}, nil
	}
	res := run(ctx)
	m.childChanged(parent.ID)
	if ctx.Err() != nil {
		return tools.Output{Text: subagentReport(res)}, ctx.Err()
	}
	if res.Status == TurnFailed {
		return tools.Output{Text: res.Answer}, errors.New(res.Problem)
	}
	return tools.Output{Text: subagentReport(res)}, nil
}

func subagentReport(r TurnResult) string {
	last := cmp.Or(r.Answer, "(nothing)")
	switch r.Status {
	case TurnStopped:
		return "The user stopped this subagent before it finished. Its last message: " + last
	case TurnPaused:
		if r.Looped {
			return "The subagent was stopped because it kept repeating itself. Its last message: " + last
		}
		return "The subagent reached its step limit without a final report. Its last message: " + last
	case TurnFailed:
		return "The subagent failed: " + r.Problem + "\nIts last message: " + last
	}
	return last
}

// MarkSubagentsWorking sets SubagentsWorking on the sessions that have background subagents at work or waiting for a slot.
func (m *Manager) MarkSubagentsWorking(sessions []store.Session) {
	for i := range sessions {
		sessions[i].SubagentsWorking = m.helpers.inBackground(sessions[i].ID)
	}
}

// childChanged tells clients that one of a session's subagents started or ended.
func (m *Manager) childChanged(parentID uuid.UUID) {
	m.Broadcast(StreamEvent{Type: "children_updated", SessionID: parentID.String()})
}

// recordActivity stores one progress line of a delegated agent under the tool call that started it.
func (m *Manager) recordActivity(kind string, sessionID uuid.UUID, payload map[string]any) {
	_, _ = m.store.AppendEvent(context.Background(), sessionID, store.EventInput{Kind: kind, Source: "subagent", Payload: payload})
}
