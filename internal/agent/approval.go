package agent

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"chaski/internal/config"
	"chaski/internal/store"

	"github.com/google/uuid"
)

// Approval decisions.
const (
	DecisionAllow   = "allow"
	DecisionSession = "session" // allow, and stop asking for this reason in this session
	DecisionAlways  = "always"  // allow, and save a rule for it
	DecisionDeny    = "deny"
	DecisionAnswer  = "answer" // answered a question, or gave a credential
)

// planAllowedBuiltins are the built-in tools permitted while a session is in plan mode.
var planAllowedBuiltins = map[string]bool{
	"read": true, "glob": true, "grep": true,
	"wiki_list": true, "wiki_search": true, "wiki_read": true,
	"session_search": true, "session_read": true,
	"web_search": true, "web_read": true,
	"browser":    true,
	"todo_write": true,
	"question":   true,
	"subagent":   true,
	"tool_help":  true,
	"use_tool":   true,
}

func isPlanAllowed(spec config.ToolSpec) bool {
	if spec.Handler == "builtin" {
		return planAllowedBuiltins[spec.Name]
	}
	return spec.ReadOnly && spec.Writes == "" && (spec.Handler == "mcp" || spec.PluginID != "")
}

// Approval is a tool call waiting for a person.
type Approval struct {
	ID uuid.UUID `json:"id"`
	// SessionID made the call. RootID is the session people see it in: the parent, when a subagent asks.
	SessionID uuid.UUID `json:"session_id"`
	RootID    uuid.UUID `json:"root_id"`
	CallID    string    `json:"tool_call_id"`
	Tool      string    `json:"tool"`
	// Description is what an MCP server says about the tool.
	Description string `json:"description,omitempty"`
	Subject     string `json:"subject"`
	Reason      string `json:"reason"`
	// Explanation is the model's own sentence on why it needs the call. Reason is the rule's.
	Explanation string           `json:"explanation,omitempty"`
	Questions   []QuestionPrompt `json:"questions,omitempty"`
	// Credential asks for values to save instead of a decision.
	Credential *CredentialRequest `json:"credential,omitempty"`
	// CanAlways says that DecisionAlways is possible: there is a rule for the call, and all of it is shown.
	CanAlways bool      `json:"can_always,omitempty"`
	CreatedAt time.Time `json:"created_at"`

	spec config.ToolSpec
	args json.RawMessage

	answer chan approvalAnswer
	saving bool
}

type approvalAnswer struct {
	decision, note, source string
	answers                []QuestionAnswer
}

// ErrApprovalGone is returned for an approval that was already answered or whose turn has ended.
var ErrApprovalGone = errors.New("this request is no longer waiting for an answer")

func rootOf(sess *store.Session) uuid.UUID {
	if sess.ParentID != nil {
		return *sess.ParentID
	}
	return sess.ID
}

// authorize applies the approval rules to a resolved call and waits for a person when they say so. A nil error means go ahead.
// why is the model's sentence for that person. A call without one goes back to the model once.
func (a *SessionActor) authorize(ctx context.Context, sess *store.Session, callID string, spec config.ToolSpec, args json.RawMessage, why string) error {
	action, reason := a.mgr.cfg.CheckApproval(spec, args)
	rootID := rootOf(sess)
	target := ""
	if spec.Name == "execute" {
		var call struct{ Machine string }
		if err := json.Unmarshal(args, &call); err != nil {
			return err
		}
		if call.Machine != "" {
			computer, err := a.mgr.Computers().Lookup(rootID.String(), call.Machine)
			if err != nil {
				return err
			}
			target = fmt.Sprintf("Computer %q [%s]", computer.Name, call.Machine)
			reason = target + " · " + reason
		}
	}
	if action == config.ActionDeny {
		return fmt.Errorf("blocked by an approval rule (%s). Do not try to work around it", cmp.Or(reason, "not allowed"))
	}

	root, err := a.mgr.store.GetSessionMeta(ctx, rootID)
	if err != nil {
		return err
	}
	if root.Approval == store.ApprovalPlan && !isPlanAllowed(spec) {
		return fmt.Errorf("denied in plan mode: %s is not allowed while planning (read-only). Explore with read, search, browser, or question tools, and end your turn with a plan for the user to review", spec.Name)
	}
	if action == config.ActionAllow {
		return nil
	}
	if root.Approval == store.ApprovalFull || a.mgr.isGranted(rootID, spec.Name, reason) {
		return nil
	}

	if why != "" {
		a.askedReason.Store(false)
	} else if !a.askedReason.Swap(true) {
		return fmt.Errorf("not run yet: this call needs the user's approval. Make the same call again and add %q: one plain sentence telling the user what you need it for", config.ApprovalReasonArg)
	}

	description, subject := reviewText(spec, args)
	if target != "" {
		subject = target + "\n" + subject
	}
	if spec.Name == "coding_agent" {
		var task codingArgs
		_ = json.Unmarshal(args, &task)
		name := cmp.Or(task.Harness, "pi")
		fallback := "disabled"
		if a.mgr.cfg.Settings().GatewayEnabled(name) {
			fallback = "enabled"
		}
		description = fmt.Sprintf("Harness %s · gateway fallback %s", name, fallback)
	}
	req := &Approval{
		ID: uuid.New(), SessionID: a.sessionID, RootID: rootID, CallID: callID, Tool: spec.Name,
		Description: a.mgr.cfg.Redact(description), Subject: a.mgr.cfg.Redact(store.Truncate(subject, 4000)), Reason: reason,
		Explanation: a.mgr.cfg.Redact(store.Truncate(why, 300)), CreatedAt: time.Now(),
		spec: spec, args: args, answer: make(chan approvalAnswer, 1),
	}
	req.CanAlways = a.mgr.cfg.CanAlwaysAllow(spec, args) && (spec.Handler == "mcp" || req.Subject == subject)
	a.record(store.EventInput{Kind: store.KindApprovalRequest, Source: "system", Payload: map[string]any{
		"approval_id": req.ID, "tool_call_id": callID, "name": req.Tool, "reason": reason, "explanation": req.Explanation,
	}})
	a.mgr.addApproval(req)
	a.setStatus("waiting")
	a.mgr.broadcastApproval(req, "waiting")
	a.mgr.notify(Notice{SessionID: rootID, Title: root.Title, Body: "Needs your approval: " + store.Truncate(cmp.Or(req.Subject, req.Tool), 160), Urgent: true})

	answer := approvalAnswer{decision: "canceled", source: "system"}
	select {
	case answer = <-req.answer:
	case <-ctx.Done():
		if a.mgr.takeApproval(req.ID) == nil {
			answer = <-req.answer
		}
	}
	a.record(store.EventInput{Kind: store.KindApprovalDecision, Source: answer.source, Payload: map[string]any{
		"approval_id": req.ID, "tool_call_id": callID, "decision": answer.decision, "note": answer.note,
	}})
	if len(a.mgr.Approvals(a.sessionID)) == 0 {
		a.setStatus("running")
	}
	a.mgr.broadcastApproval(req, answer.decision)

	switch answer.decision {
	case DecisionAllow, DecisionAlways:
		return nil
	case DecisionSession:
		a.mgr.grant(rootID, req.Tool, reason)
		return nil
	case DecisionDeny:
		if answer.note != "" {
			return fmt.Errorf("the user declined this call and said: %s", answer.note)
		}
		return errors.New("the user declined this call. Do not retry it or work around it; continue without it or ask what to do instead")
	}
	return ctx.Err()
}

func grantKey(root uuid.UUID, tool, reason string) string {
	return root.String() + "|" + tool + "|" + reason
}

func (m *Manager) isGranted(root uuid.UUID, tool, reason string) bool {
	m.approvalMu.Lock()
	defer m.approvalMu.Unlock()
	return m.grants[grantKey(root, tool, reason)]
}

func (m *Manager) grant(root uuid.UUID, tool, reason string) {
	m.approvalMu.Lock()
	defer m.approvalMu.Unlock()
	m.grants[grantKey(root, tool, reason)] = true
}

func (m *Manager) revokeGrants(root uuid.UUID) {
	m.approvalMu.Lock()
	defer m.approvalMu.Unlock()
	maps.DeleteFunc(m.grants, func(key string, _ bool) bool { return strings.HasPrefix(key, root.String()) })
}

func (m *Manager) addApproval(req *Approval) {
	m.approvalMu.Lock()
	defer m.approvalMu.Unlock()
	m.approvals[req.ID] = req
}

func (m *Manager) takeApproval(id uuid.UUID) *Approval {
	m.approvalMu.Lock()
	defer m.approvalMu.Unlock()
	req := m.approvals[id]
	delete(m.approvals, id)
	return req
}

// Approvals lists what a session and its subagents are waiting for, oldest first.
func (m *Manager) Approvals(sessionID uuid.UUID) []*Approval {
	return m.approvalsWhere(func(req *Approval) bool { return req.SessionID == sessionID || req.RootID == sessionID })
}

// PendingApprovals lists what all sessions are waiting for, oldest first.
func (m *Manager) PendingApprovals() []*Approval {
	return m.approvalsWhere(func(*Approval) bool { return true })
}

func (m *Manager) approvalsWhere(match func(*Approval) bool) []*Approval {
	m.approvalMu.Lock()
	defer m.approvalMu.Unlock()
	out := []*Approval{}
	for _, req := range m.approvals {
		if match(req) {
			out = append(out, req)
		}
	}
	slices.SortFunc(out, func(a, b *Approval) int { return a.CreatedAt.Compare(b.CreatedAt) })
	return out
}

// Decide answers a waiting approval. The first answer wins.
func (m *Manager) Decide(id uuid.UUID, decision, note, source string) error {
	switch decision {
	case DecisionAllow, DecisionSession, DecisionAlways, DecisionDeny:
	default:
		return fmt.Errorf("unknown decision %q", decision)
	}
	m.approvalMu.Lock()
	req := m.approvals[id]
	if req != nil && decision != DecisionDeny && (req.IsQuestion() || req.Credential != nil) {
		m.approvalMu.Unlock()
		return errors.New("this request needs an answer, not permission")
	}
	if req != nil && decision == DecisionAlways {
		// Saved first, so that the request stays open if that fails. Without the lock, since saving tells all clients.
		m.approvalMu.Unlock()
		if !req.CanAlways {
			return errors.New("this call cannot be allowed for good; allow it once instead")
		}
		if err := m.cfg.AlwaysAllow(req.spec, req.args); err != nil {
			return err
		}
		m.approvalMu.Lock()
		req = m.approvals[id]
	}
	delete(m.approvals, id)
	m.approvalMu.Unlock()
	if req == nil {
		return ErrApprovalGone
	}
	req.answer <- approvalAnswer{decision: decision, note: note, source: source}
	return nil
}

func (m *Manager) broadcastApproval(req *Approval, status string) {
	// Clients that can take a credential safely listen for its own event.
	event := "approval"
	if req.Credential != nil {
		event = "credential"
	}
	m.Broadcast(StreamEvent{Type: event, SessionID: req.RootID.String(), Status: status, Data: req})
	if req.SessionID != req.RootID {
		m.Broadcast(StreamEvent{Type: event, SessionID: req.SessionID.String(), Status: status})
	}
}
