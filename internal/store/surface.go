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

	// Images belong to this message; ImageURLs holds their encoded form, set just before sending.
	Images    []Attachment `json:"-"`
	ImageURLs []string     `json:"-"`
}

type SurfaceEntry struct {
	Seq     int64
	EndSeq  int64
	Kind    string
	Message WireMessage
}

type Surface struct {
	Entries             []SurfaceEntry
	Messages            []WireMessage
	HasUnmatchedCompact bool
	LastContextHash     string
	// LastInstructionsHash identifies the project instructions the model has already been given.
	LastInstructionsHash string
}

type textPayload struct {
	Content     string         `json:"content"`
	WireContent string         `json:"wire_content,omitempty"`
	ContextHash string         `json:"context_hash,omitempty"`
	ToolCalls   []WireToolCall `json:"tool_calls,omitempty"`
	Attachments []Attachment   `json:"attachments,omitempty"`

	InstructionsHash string `json:"instructions_hash,omitempty"`
}

type interruptedPayload struct {
	PartialContent string `json:"partial_content"`
}

type toolResultPayload struct {
	ToolCallID string `json:"tool_call_id"`
	Name       string `json:"name"`
	Content    string `json:"content"`

	Images []Attachment `json:"images,omitempty"`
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
	var lastContextHash, lastInstructionsHash string
	openCompacts := 0

	for _, ev := range ActiveEvents(events) {
		switch ev.Kind {
		case KindUserMessage:
			var p textPayload
			_ = json.Unmarshal(ev.Payload, &p)
			if p.ContextHash != "" {
				lastContextHash = p.ContextHash
			}
			if p.InstructionsHash != "" {
				lastInstructionsHash = p.InstructionsHash
			}
			content := p.WireContent
			if content == "" {
				content = p.Content
			}
			entries = append(entries, SurfaceEntry{
				Seq: ev.Seq, EndSeq: ev.Seq, Kind: ev.Kind,
				Message: WireMessage{Role: "user", Content: content, Images: imagesOf(p.Attachments)},
			})

		case KindAssistantMessage:
			var p textPayload
			_ = json.Unmarshal(ev.Payload, &p)
			if p.Content == "" && len(p.ToolCalls) == 0 {
				continue
			}
			entries = append(entries, SurfaceEntry{
				Seq: ev.Seq, EndSeq: ev.Seq, Kind: ev.Kind,
				Message: WireMessage{Role: "assistant", Content: p.Content, ToolCalls: p.ToolCalls},
			})

		case KindRunInterrupted:
			var p interruptedPayload
			_ = json.Unmarshal(ev.Payload, &p)
			if p.PartialContent != "" {
				entries = append(entries, SurfaceEntry{
					Seq: ev.Seq, EndSeq: ev.Seq, Kind: ev.Kind,
					Message: WireMessage{Role: "assistant", Content: p.PartialContent},
				})
			}

		case KindRunResumed:
			var p textPayload
			_ = json.Unmarshal(ev.Payload, &p)
			if p.WireContent != "" {
				entries = append(entries, SurfaceEntry{
					Seq: ev.Seq, EndSeq: ev.Seq, Kind: ev.Kind,
					Message: WireMessage{Role: "user", Content: p.WireContent},
				})
			}

		case KindToolResult:
			var p toolResultPayload
			_ = json.Unmarshal(ev.Payload, &p)
			entries = append(entries, SurfaceEntry{
				Seq: ev.Seq, EndSeq: ev.Seq, Kind: ev.Kind,
				Message: WireMessage{Role: "tool", ToolCallID: p.ToolCallID, Name: p.Name, Content: p.Content, Images: p.Images},
			})

		case KindCompactionPrune:
			var p prunePayload
			_ = json.Unmarshal(ev.Payload, &p)
			for i := range entries {
				if entries[i].Seq == p.TargetSeq && entries[i].Kind == KindToolResult {
					entries[i].Message.Content = p.Replacement
					entries[i].Message.Images = nil
					break
				}
			}

		case KindCompactionSum:
			var p summaryPayload
			_ = json.Unmarshal(ev.Payload, &p)
			if p.SurfaceOp.Op == "replace" {
				entries = applyReplaceFold(entries, ev.Seq, p)
				// The context block may have been folded away, so the next user message carries a fresh one.
				lastContextHash, lastInstructionsHash = "", ""
			}

		case KindCompactionStart:
			openCompacts++

		case KindCompactionEnd:
			if openCompacts > 0 {
				openCompacts--
			}
		}
	}

	entries = pairToolCalls(entries)
	msgs := make([]WireMessage, len(entries))
	for i, e := range entries {
		msgs[i] = e.Message
	}
	return &Surface{
		Entries:             entries,
		Messages:            msgs,
		HasUnmatchedCompact: openCompacts > 0,
		LastContextHash:     lastContextHash,

		LastInstructionsHash: lastInstructionsHash,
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
		if max(e.Seq, e.EndSeq) >= p.SurfaceOp.StartSeq && e.EndSeq <= p.SurfaceOp.EndSeq {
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

const missingResult = "[No result: this call was interrupted before it finished.]"

// pairToolCalls guarantees the invariant model APIs enforce: every assistant tool call is followed directly
// by exactly one result. Calls cut off by an interrupt or crash get a placeholder; stray results are dropped.
func pairToolCalls(entries []SurfaceEntry) []SurfaceEntry {
	out := make([]SurfaceEntry, 0, len(entries))
	for i := 0; i < len(entries); i++ {
		e := entries[i]
		if e.Message.Role == "tool" {
			continue
		}
		out = append(out, e)
		if len(e.Message.ToolCalls) == 0 {
			continue
		}
		open := make(map[string]bool, len(e.Message.ToolCalls))
		for _, tc := range e.Message.ToolCalls {
			open[tc.ID] = true
		}
		last := e.Seq
		for i+1 < len(entries) && entries[i+1].Message.Role == "tool" {
			i++
			if r := entries[i]; open[r.Message.ToolCallID] {
				delete(open, r.Message.ToolCallID)
				out = append(out, r)
				last = r.Seq
			}
		}
		for _, tc := range e.Message.ToolCalls {
			if open[tc.ID] {
				delete(open, tc.ID)
				out = append(out, SurfaceEntry{
					Seq: last, EndSeq: last, Kind: KindToolResult,
					Message: WireMessage{Role: "tool", ToolCallID: tc.ID, Name: tc.Function.Name, Content: missingResult},
				})
			}
		}
	}
	return out
}
