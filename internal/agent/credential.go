package agent

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"chaski/internal/config"
	"chaski/internal/store"
	"chaski/internal/tools"

	"github.com/google/uuid"
)

const credentialTool = "request_credential"

// CredentialRequest asks the user for a credential. Its values go straight to storage: they are never part of an
// event, an answer, or anything else the model or the session log gets.
type CredentialRequest struct {
	Name   string            `json:"name"`
	Fields []CredentialField `json:"fields"`
	// Exists means that a credential of this name is saved, and the given fields change it.
	Exists bool `json:"exists,omitempty"`
}

// CredentialField is one value to enter.
type CredentialField struct {
	Name   string `json:"name"`
	Label  string `json:"label,omitempty"`
	Secret bool   `json:"secret"`
}

type credentialArgs struct {
	Name   string `json:"name"`
	Reason string `json:"reason"`
	Fields []struct {
		Name   string `json:"name"`
		Label  string `json:"label"`
		Secret *bool  `json:"secret"`
	} `json:"fields"`
	Replace bool `json:"replace"`
}

func (m *Manager) runCredentialTool(ctx context.Context, ec tools.ExecContext, args credentialArgs) (tools.Output, error) {
	want := &CredentialRequest{Name: strings.TrimSpace(args.Name)}
	var names []string
	for _, f := range args.Fields {
		names = append(names, f.Name)
		want.Fields = append(want.Fields, CredentialField{
			Name: f.Name, Label: store.Truncate(strings.TrimSpace(f.Label), 80),
			Secret: f.Secret == nil || *f.Secret || config.IsSecretName(f.Name), // the model may only be careful, not careless
		})
	}
	if err := config.CheckCredentialNames(want.Name, names); err != nil {
		return tools.Output{}, err
	}
	reason := strings.TrimSpace(args.Reason)
	if reason == "" {
		return tools.Output{}, errors.New("reason is required: tell the user what the credential is for")
	}
	usage := fmt.Sprintf("Pass credentials: [%q] to execute to get %s as environment variables. Do not print them.", want.Name, strings.Join(names, ", "))
	for _, saved := range m.cfg.Credentials() {
		if saved.Name != want.Name {
			continue
		}
		want.Exists = true
		missing := slices.ContainsFunc(names, func(n string) bool { return !slices.Contains(saved.Fields, n) })
		if !missing && !args.Replace {
			return tools.Output{Text: "Already saved. " + usage + " If it no longer works, ask again with replace."}, nil
		}
	}

	answer, err := m.askUser(ctx, ec, &Approval{
		Tool: credentialTool, Reason: m.cfg.Redact(store.Truncate(reason, 500)), Subject: want.Name, Credential: want,
	}, "credential", "Needs a credential: "+want.Name)
	if err != nil {
		return tools.Output{}, err
	}
	switch answer.decision {
	case DecisionAnswer:
		return tools.Output{Text: "Saved by the user. " + usage}, nil
	case DecisionDeny:
		return tools.Output{}, errors.New("the user did not give this credential" + cmp.Or(prefixed(" and said: ", answer.note), ". Do not ask for it another way"))
	}
	return tools.Output{}, ctx.Err()
}

func prefixed(prefix, text string) string {
	if text = strings.TrimSpace(text); text == "" {
		return ""
	}
	return prefix + text
}

// SaveCredential stores what the user entered for a waiting request and lets the agent go on, without the values.
func (m *Manager) SaveCredential(id uuid.UUID, values map[string]string, source string) error {
	m.approvalMu.Lock()
	req := m.approvals[id]
	if req == nil || req.saving {
		m.approvalMu.Unlock()
		return ErrApprovalGone
	}
	if req.Credential == nil {
		m.approvalMu.Unlock()
		return errors.New("this request does not ask for a credential")
	}
	req.saving = true
	fields := make([]config.CredentialField, 0, len(req.Credential.Fields))
	for _, f := range req.Credential.Fields {
		fields = append(fields, config.CredentialField{Name: f.Name, Value: values[f.Name], Secret: f.Secret})
	}
	credName := req.Credential.Name
	m.approvalMu.Unlock()

	err := m.cfg.SaveCredential(credName, fields)

	m.approvalMu.Lock()
	if err != nil {
		if m.approvals[id] == req {
			req.saving = false
		}
		m.approvalMu.Unlock()
		return err
	}
	if m.approvals[id] == req {
		delete(m.approvals, id)
		m.approvalMu.Unlock()
		req.answer <- approvalAnswer{decision: DecisionAnswer, source: source}
		return nil
	}
	m.approvalMu.Unlock()
	// Already canceled/taken while saving; askUser did not wait on req.answer.
	return ErrApprovalGone
}

// askUser shows a tool's own request to the user and waits for the answer. The caller sets what is asked.
func (m *Manager) askUser(ctx context.Context, ec tools.ExecContext, req *Approval, kind, notice string) (approvalAnswer, error) {
	sess, err := m.store.GetSession(ctx, ec.SessionID)
	if err != nil {
		return approvalAnswer{}, err
	}
	root, err := m.store.GetSession(ctx, rootOf(sess))
	if err != nil {
		return approvalAnswer{}, err
	}
	req.ID, req.SessionID, req.RootID, req.CallID = uuid.New(), ec.SessionID, root.ID, ec.CallID
	req.CreatedAt, req.answer = time.Now(), make(chan approvalAnswer, 1)

	actor := m.Actor(ec.SessionID)
	actor.record(store.EventInput{Kind: store.KindApprovalRequest, Source: "system", Payload: map[string]any{
		"approval_id": req.ID, "tool_call_id": ec.CallID, "name": req.Tool, "reason": req.Reason, "kind": kind,
	}})
	m.addApproval(req)
	actor.setStatus("waiting")
	m.broadcastApproval(req, "waiting")
	m.notify(Notice{SessionID: root.ID, Title: root.Title, Body: notice, Urgent: true})

	answer := approvalAnswer{decision: "canceled", source: "system"}
	select {
	case answer = <-req.answer:
	case <-ctx.Done():
		if m.takeApproval(req.ID) == nil {
			answer = <-req.answer
		}
	}
	payload := map[string]any{
		"approval_id": req.ID, "tool_call_id": ec.CallID, "decision": answer.decision, "note": answer.note,
	}
	if len(answer.answers) > 0 {
		payload["answers"] = answer.answers
	}
	actor.record(store.EventInput{Kind: store.KindApprovalDecision, Source: answer.source, Payload: payload})
	if len(m.Approvals(ec.SessionID)) == 0 {
		actor.setStatus("running")
	}
	m.broadcastApproval(req, answer.decision)
	return answer, nil
}
