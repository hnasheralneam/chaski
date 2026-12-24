package agent

import (
	"context"
	"encoding/json"

	"chaski/internal/store"
)

// maxStretches bounds how often one turn goes on past the step limit by itself.
const maxStretches = 5

type planState struct{ done, total int }

// planStretch is the plan as it was when the current run of steps began, and how many such runs were added.
type planStretch struct {
	plan  planState
	count int
}

// plan reads the task list from the session's newest todo_write call.
func (a *SessionActor) plan() planState {
	events, err := a.mgr.store.ListEvents(context.Background(), a.sessionID)
	if err != nil {
		return planState{}
	}
	return planOf(store.ActiveEvents(events))
}

func planOf(events []store.Event) (p planState) {
	for i := len(events) - 1; i >= 0; i-- {
		if events[i].Kind != store.KindToolCall {
			continue
		}
		var call struct {
			Name      string `json:"name"`
			Arguments string `json:"arguments"`
		}
		if json.Unmarshal(events[i].Payload, &call) != nil || call.Name != "todo_write" {
			continue
		}
		var args struct {
			Todos []struct {
				Status string `json:"status"`
			} `json:"todos"`
		}
		_ = json.Unmarshal([]byte(call.Arguments), &args)
		for _, t := range args.Todos {
			p.total++
			if t.Status == "completed" {
				p.done++
			}
		}
		return p
	}
	return p
}

// continuePlan decides whether a turn at its step limit goes on: the setting is on, the plan has unfinished items, and
// it changed since the last stretch, so a model that is stuck still stops.
func (a *SessionActor) continuePlan(s *planStretch, steps int) bool {
	p := a.plan()
	if !a.mgr.cfg.Settings().AutoContinue || p.done >= p.total || p == s.plan || s.count >= maxStretches {
		return false
	}
	s.plan = p
	s.count++
	a.appendNotice("Continued after %d steps: %d of %d plan items are done.", steps, p.done, p.total)
	return true
}

// appendPaused records that the step limit ended a turn, with the number of plan items left.
func (a *SessionActor) appendPaused(message string) {
	p := a.plan()
	payload := map[string]any{"message": message, "problem": "paused"}
	if left := p.total - p.done; left > 0 {
		payload["plan_left"] = left
	}
	a.record(store.EventInput{Kind: store.KindSystemNotice, Source: "system", Payload: payload, SearchText: message})
}
