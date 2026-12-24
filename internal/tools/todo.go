package tools

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

type Todo struct {
	Content string `json:"content"`
	Status  string `json:"status"`
}

type todoArgs struct {
	Todos []Todo `json:"todos"`
}

// runTodoWrite validates the list. The recorded call itself is the stored state; the newest one is current.
func runTodoWrite(_ context.Context, _ ExecContext, a todoArgs) (Output, error) {
	done, active := 0, 0
	for _, t := range a.Todos {
		if strings.TrimSpace(t.Content) == "" {
			return Output{}, errors.New("every todo needs content")
		}
		switch t.Status {
		case "completed":
			done++
		case "in_progress":
			active++
		case "pending":
		default:
			return Output{}, fmt.Errorf("unknown status %q; use pending, in_progress, or completed", t.Status)
		}
	}
	return Output{Text: fmt.Sprintf("%d of %d done, %d in progress", done, len(a.Todos), active)}, nil
}
