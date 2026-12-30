package agent

import (
	"context"
	"fmt"
	"strings"

	"chaski/internal/store"

	"github.com/google/uuid"
)

// Message sources. The model sees them all as user messages; people see where each came from.
const (
	SourceWeb      = "web"
	SourceDiscord  = "discord"
	SourceExternal = "external"
	SourceSchedule = "schedule"
	SourceJob      = "job"
	SourceSubagent = "subagent"
	SourceGoal     = "goal"  // a round of the session's goal
	SourceAgent    = "agent" // a task given to a subagent by its parent
)

type QueuedMessage struct {
	ID          string             `json:"id"`
	Text        string             `json:"text"`
	Source      string             `json:"source"`
	Attachments []store.Attachment `json:"attachments,omitempty"`
	// Steer hands the message to the running turn after its next tool call instead of waiting for the turn to end.
	Steer bool `json:"steer,omitempty"`

	// note follows Text for the model only.
	note string
	// resume continues the last turn instead of starting one; Text is empty.
	resume bool
	// jobID names the background job this message reports.
	jobID string
	// done receives the result of the turn this message starts.
	done chan TurnResult
}

func newMessage(text, source string, attachments []store.Attachment) QueuedMessage {
	if source == "" {
		source = SourceWeb
	}
	return QueuedMessage{ID: uuid.NewString()[:8], Text: text, Source: source, Attachments: attachments}
}

func (m QueuedMessage) finish(r TurnResult) {
	if m.done != nil {
		m.done <- r
	}
}

// fromPerson reports whether someone typed this message.
func (m QueuedMessage) fromPerson() bool {
	return m.Source == SourceWeb || m.Source == SourceDiscord
}

// Turn statuses.
const (
	TurnOK      = "ok"
	TurnStopped = "stopped"
	TurnFailed  = "failed"
	TurnPaused  = "paused" // the step limit was reached, or the model was looping
)

// TurnResult is how a turn ended. Answer is the model's last text; Problem says what went wrong, if anything.
type TurnResult struct {
	Status  string
	Answer  string
	Problem string
	Looped  bool // paused because the model kept repeating itself
}

// Run sends a message and waits for the turn it starts. Canceling ctx stops that turn.
func (m *Manager) Run(ctx context.Context, sessionID uuid.UUID, text, source string) TurnResult {
	msg := newMessage(text, source, nil)
	msg.done = make(chan TurnResult, 1)
	a, ok := m.dispatch(sessionID, func(a *SessionActor) bool { return a.enqueue(msg) })
	if !ok {
		msg.finish(TurnResult{Status: TurnStopped})
		return <-msg.done
	}
	select {
	case r := <-msg.done:
		return r
	case <-ctx.Done():
		if !a.CancelQueued(msg.ID) {
			a.stop(msg.ID)
		}
		return <-msg.done
	}
}

// jobReport is what the agent reads when one of its background jobs ends.
func jobReport(id, command, status, output string) string {
	return fmt.Sprintf("[Background job %s %s]\nCommand: %s\nLast output:\n%s",
		id, status, store.Truncate(command, 500), strings.TrimSpace(output))
}
