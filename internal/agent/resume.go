package agent

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"strings"

	"chaski/internal/store"

	"github.com/google/uuid"
)

// ErrNothingToResume is returned when the last turn already ended with a complete answer.
var ErrNothingToResume = errors.New("there is nothing to continue: the last answer is complete")

const resumePrompt = "[The user asked you to continue. Your last run ended early. Pick up exactly where it left off: do not repeat finished work or text you already wrote, and check what a call that was cut off had done before you run it again.]"

// loopResumePrompt goes with a turn that was paused for a loop: sent again unchanged, the request would invite the same.
const loopResumePrompt = "[The user asked you to continue. Your last run was paused because you were going in circles. Do not restate the plan or repeat earlier calls: take the next concrete step now, try something really different, or tell the user what is blocking you.]"

// ResumeRestarted continues sessions whose last turn was stopped by a restart when auto_resume is enabled.
func (m *Manager) ResumeRestarted(ctx context.Context) {
	if !m.cfg.Settings().AutoResume {
		return
	}
	ids, err := m.store.RestartedSessionIDs(ctx)
	if err != nil {
		log.Printf("list sessions stopped by restart: %v", err)
		return
	}
	resumed := 0
	for _, id := range ids {
		if err := m.Resume(ctx, id, "system"); err != nil {
			if !errors.Is(err, ErrNothingToResume) && !errors.Is(err, ErrBusy) {
				log.Printf("auto-resume session %s: %v", id, err)
			}
			continue
		}
		resumed++
	}
	if resumed > 0 {
		log.Printf("continuing %d session(s) stopped by restart", resumed)
	}
}

// Resume continues a session's last turn where it ended, keeping every step it finished. It runs ahead of
// messages that are waiting.
func (m *Manager) Resume(ctx context.Context, sessionID uuid.UUID, source string) error {
	sess, err := m.store.GetSession(ctx, sessionID)
	if err != nil {
		return err
	}
	events, err := m.store.ListEvents(ctx, sessionID)
	if err != nil {
		return err
	}
	if m.IsBusy(sessionID) {
		return ErrBusy
	}
	// A subagent is not auto-resumed; Recover notifies its parent when a restart interrupts it.
	if sess.ParentID != nil || !resumable(store.ActiveEvents(events)) {
		return ErrNothingToResume
	}
	if err := m.store.ShowSession(ctx, sessionID); err != nil {
		return err
	}
	var resErr error
	_, dispatched := m.dispatch(sessionID, func(a *SessionActor) bool {
		var ok bool
		ok, resErr = a.enqueueResume(source)
		return ok
	})
	if !dispatched {
		return ErrBusy
	}
	return resErr
}

func (a *SessionActor) enqueueResume(source string) (bool, error) {
	msg := newMessage("", source, nil)
	msg.resume = true
	a.mu.Lock()
	if a.closed {
		a.mu.Unlock()
		return false, nil
	}
	if a.running || len(a.queue) > 0 && a.queue[0].resume {
		a.mu.Unlock()
		return true, ErrBusy
	}
	a.queue = append([]QueuedMessage{msg}, a.queue...)
	a.held = false
	a.mu.Unlock()
	a.signal()
	return true, nil
}

type endPayload struct {
	Content   string               `json:"content"`
	ToolCalls []store.WireToolCall `json:"tool_calls"`
	Truncated bool                 `json:"truncated"`
	Problem   string               `json:"problem"`
	Reason    string               `json:"reason"`
	Looped    bool                 `json:"looped"`
}

// lastStep finds the newest event that says how far the last turn got, skipping notices and bookkeeping.
func lastStep(events []store.Event) (kind string, p endPayload) {
	for i := len(events) - 1; i >= 0; i-- {
		var p endPayload
		_ = json.Unmarshal(events[i].Payload, &p)
		switch kind := events[i].Kind; kind {
		case store.KindSystemNotice:
			if p.Problem != "" {
				return kind, p
			}
		case store.KindUserMessage, store.KindAssistantMessage, store.KindToolCall, store.KindToolResult,
			store.KindRunInterrupted, store.KindRunResumed:
			return kind, p
		}
	}
	return "", endPayload{}
}

// resumable reports whether the last turn ended without a complete answer.
func resumable(events []store.Event) bool {
	kind, p := lastStep(events)
	if kind == store.KindAssistantMessage {
		return len(p.ToolCalls) > 0 || p.Truncated || p.Content == ""
	}
	return kind != ""
}

// resumeNote is what the model reads when a turn continues. After a plain failure the request is simply sent
// again, so there is none; the model needs one when it was cut off or its own words come last.
func resumeNote(events []store.Event, surface *store.Surface) string {
	var notes []string
	if edited := pathsSinceLastMessage(events, store.KindFileEdit); len(edited) > 0 {
		notes = append(notes, "[The user edited: "+strings.Join(edited, ", ")+"]")
	}
	if undone := pathsSinceLastMessage(events, store.KindFileUndo); len(undone) > 0 {
		notes = append(notes, "[The user undid your changes to: "+strings.Join(undone, ", ")+"]")
	}
	kind, p := lastStep(events)
	n := len(surface.Messages)
	cutOff := kind == store.KindRunInterrupted && p.Reason != "error"
	if p.Looped {
		notes = append(notes, loopResumePrompt)
	} else if cutOff || len(notes) > 0 || n > 0 && surface.Messages[n-1].Role == "assistant" {
		notes = append(notes, resumePrompt)
	}
	return strings.Join(notes, "\n\n")
}

// appendUnsent records a queued message the server could not send before it stopped, so the user can send it later.
func (a *SessionActor) appendUnsent(q QueuedMessage) {
	payload := map[string]any{"message": "The server stopped before this queued message was sent: " + q.Text}
	if q.fromPerson() {
		payload["unsent"] = map[string]any{"text": q.Text, "attachments": q.Attachments}
	}
	a.record(store.EventInput{Kind: store.KindSystemNotice, Source: "system", Payload: payload, SearchText: q.Text})
}
