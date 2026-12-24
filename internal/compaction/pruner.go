package compaction

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"chaski/internal/store"

	"github.com/google/uuid"
)

// PruneToolResults appends durable compaction/prune events for oversized older tool outputs.
func PruneToolResults(ctx context.Context, st *store.Store, sessionID uuid.UUID, surface *store.Surface, keepRecentTurns, minBytes int) (int, error) {
	if keepRecentTurns <= 0 {
		keepRecentTurns = 4
	}
	if minBytes <= 0 {
		minBytes = 2048
	}

	cutoffIdx := recentTurnCutoff(surface.Entries, keepRecentTurns)
	if cutoffIdx <= 0 {
		return 0, nil
	}

	pruned := 0
	for i := 0; i < cutoffIdx; i++ {
		e := surface.Entries[i]
		if e.Kind != store.KindToolResult {
			continue
		}
		if len(e.Message.Content) < minBytes || strings.HasPrefix(e.Message.Content, "[Pruned ") {
			continue
		}
		kb := float64(len(e.Message.Content)) / 1024.0
		replacement := fmt.Sprintf("[Pruned %.1fKB output of %s — original at seq %d]", kb, e.Message.Name, e.Seq)
		saved := len(e.Message.Content) - len(replacement)
		_, err := st.AppendEvent(ctx, sessionID, store.EventInput{
			Kind:   store.KindCompactionPrune,
			Source: "system",
			Payload: map[string]any{
				"target_seq":  e.Seq,
				"tool_name":   e.Message.Name,
				"replacement": replacement,
				"saved_bytes": saved,
			},
		})
		if err != nil {
			return pruned, err
		}
		pruned++
	}
	return pruned, nil
}

// recentTurnCutoff returns the index of the Nth most recent user message (leaving recent turns intact).
func recentTurnCutoff(entries []store.SurfaceEntry, keepRecent int) int {
	userSeen := 0
	for i := len(entries) - 1; i >= 0; i-- {
		if entries[i].Kind == store.KindUserMessage {
			userSeen++
			if userSeen >= keepRecent {
				return i
			}
		}
	}
	return 0
}

// ToolPairingBalanced verifies every tool_call in entries has its matching tool_result in the same slice.
func ToolPairingBalanced(entries []store.SurfaceEntry) bool {
	pending := make(map[string]int)
	for _, e := range entries {
		switch e.Message.Role {
		case "assistant":
			for _, tc := range e.Message.ToolCalls {
				pending[tc.ID]++
			}
		case "tool":
			if pending[e.Message.ToolCallID] <= 0 {
				return false
			}
			pending[e.Message.ToolCallID]--
			if pending[e.Message.ToolCallID] == 0 {
				delete(pending, e.Message.ToolCallID)
			}
		}
	}
	return len(pending) == 0
}

func formatSpanForSummary(entries []store.SurfaceEntry) string {
	var b strings.Builder
	for _, e := range entries {
		fmt.Fprintf(&b, "[seq %d %s]: %s\n", e.Seq, e.Message.Role, e.Message.Content)
		if len(e.Message.ToolCalls) > 0 {
			raw, _ := json.Marshal(e.Message.ToolCalls)
			fmt.Fprintf(&b, "[seq %d tool_calls]: %s\n", e.Seq, string(raw))
		}
	}
	return b.String()
}
