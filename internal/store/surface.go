package store

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"
)

type WireToolCall struct {
	ID       string           `json:"id"`
	Type     string           `json:"type"`
	Function WireToolFunction `json:"function"`
}

type WireToolFunction struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

type WireMessage struct {
	Role       string         `json:"role"`
	Content    string         `json:"content,omitempty"`
	ToolCalls  []WireToolCall `json:"tool_calls,omitempty"`
	ToolCallID string         `json:"tool_call_id,omitempty"`
	Name       string         `json:"name,omitempty"`
}

type SurfaceEntry struct {
	Seq     int64
	EndSeq  int64
	Kind    string
	Message WireMessage
}

type Surface struct {
	Entries              []SurfaceEntry
	Messages             []WireMessage
	HasUnmatchedCompact  bool
	LastContextHash      string
}

type textPayload struct {
	Content     string         `json:"content"`
	WireContent string         `json:"wire_content,omitempty"`
	ContextHash string         `json:"context_hash,omitempty"`
	ToolCalls   []WireToolCall `json:"tool_calls,omitempty"`
}

type toolResultPayload struct {
	ToolCallID string `json:"tool_call_id"`
	Name       string `json:"name"`
	Content    string `json:"content"`
}

type prunePayload struct {
	TargetSeq   int64  `json:"target_seq"`
	Replacement string `json:"replacement"`
}

type summaryPayload struct {
	Content   string    `json:"content"`
	SurfaceOp SurfaceOp `json:"surfaceOp"`
}

type SurfaceOp struct {
	Op       string `json:"op"`
	StartSeq int64  `json:"startSeq"`
	EndSeq   int64  `json:"endSeq"`
}

// DeriveSurface replays session_events in seq order, applying prunes and compaction folds in memory.
func (s *Store) DeriveSurface(ctx context.Context, sessionID uuid.UUID) (*Surface, error) {
	events, err := s.ListEvents(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	return BuildSurface(events), nil
}

// BuildSurface projects a slice of ordered events into the active wire message surface.
func BuildSurface(events []Event) *Surface {
	var entries []SurfaceEntry
	var lastContextHash string
	openCompacts := 0

	for _, ev := range events {
		switch ev.Kind {
		case KindUserMessage:
			var p textPayload
			_ = json.Unmarshal(ev.Payload, &p)
			if p.ContextHash != "" {
				lastContextHash = p.ContextHash
			}
			content := p.WireContent
			if content == "" {
				content = p.Content
			}
			entries = append(entries, SurfaceEntry{
				Seq: ev.Seq, EndSeq: ev.Seq, Kind: ev.Kind,
				Message: WireMessage{Role: "user", Content: content},
			})

		case KindAssistantMessage:
			var p textPayload
			_ = json.Unmarshal(ev.Payload, &p)
			entries = append(entries, SurfaceEntry{
				Seq: ev.Seq, EndSeq: ev.Seq, Kind: ev.Kind,
				Message: WireMessage{Role: "assistant", Content: p.Content, ToolCalls: p.ToolCalls},
			})

		case KindToolResult:
			var p toolResultPayload
			_ = json.Unmarshal(ev.Payload, &p)
			entries = append(entries, SurfaceEntry{
				Seq: ev.Seq, EndSeq: ev.Seq, Kind: ev.Kind,
				Message: WireMessage{Role: "tool", ToolCallID: p.ToolCallID, Name: p.Name, Content: p.Content},
			})

		case KindCompactionPrune:
			var p prunePayload
			_ = json.Unmarshal(ev.Payload, &p)
			for i := range entries {
				if entries[i].Seq == p.TargetSeq && entries[i].Kind == KindToolResult {
					entries[i].Message.Content = p.Replacement
					break
				}
			}

		case KindCompactionSum:
			var p summaryPayload
			_ = json.Unmarshal(ev.Payload, &p)
			if p.SurfaceOp.Op == "replace" {
				entries = applyReplaceFold(entries, ev.Seq, p)
			}

		case KindCompactionStart:
			openCompacts++

		case KindCompactionEnd:
			if openCompacts > 0 {
				openCompacts--
			}
		}
	}

	msgs := make([]WireMessage, len(entries))
	for i, e := range entries {
		msgs[i] = e.Message
	}
	return &Surface{
		Entries:             entries,
		Messages:            msgs,
		HasUnmatchedCompact: openCompacts > 0,
		LastContextHash:     lastContextHash,
	}
}

func applyReplaceFold(entries []SurfaceEntry, seq int64, p summaryPayload) []SurfaceEntry {
	out := make([]SurfaceEntry, 0, len(entries))
	inserted := false
	summaryEntry := SurfaceEntry{
		Seq: seq, EndSeq: p.SurfaceOp.EndSeq, Kind: KindCompactionSum,
		Message: WireMessage{Role: "user", Content: p.Content},
	}
	for _, e := range entries {
		if e.Seq >= p.SurfaceOp.StartSeq && e.EndSeq <= p.SurfaceOp.EndSeq {
			if !inserted {
				out = append(out, summaryEntry)
				inserted = true
			}
			continue
		}
		out = append(out, e)
	}
	if !inserted {
		out = append(out, summaryEntry)
	}
	return out
}
