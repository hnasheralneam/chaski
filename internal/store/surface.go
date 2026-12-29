package store

import (
	"cmp"
	"context"
	"encoding/json"

	"github.com/google/uuid"
)

type WireToolCall struct {
	ID       string           `json:"id"`
	Type     string           `json:"type"`
	Function WireToolFunction `json:"function"`
	// ExtraContent holds Gemini's thought signature, which Google wants back with the call.
	ExtraContent json.RawMessage `json:"extra_content,omitempty"`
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
	// Said is what a user message says without the context sent along with it. For a checkpoint it is the request the
	// agent was still working on.
	Said string
	// Steered marks a user message that was sent for a running turn, so it adds to an earlier request.
	Steered bool
}

type Surface struct {
	Entries             []SurfaceEntry
	Messages            []WireMessage
	HasUnmatchedCompact bool
	LastContextHash     string
	// Instructions maps each project instruction file in force to its version, as the model was last told.
	Instructions map[string]string
	// Given holds the InstructionKey of every version whose text is still in the conversation.
	Given map[string]bool
}

// InstructionKey names one version of a project instruction file.
func InstructionKey(path, version string) string { return path + "@" + version }

type textPayload struct {
	Content     string         `json:"content"`
	WireContent string         `json:"wire_content,omitempty"`
	ContextHash string         `json:"context_hash,omitempty"`
	ToolCalls   []WireToolCall `json:"tool_calls,omitempty"`
	Attachments []Attachment   `json:"attachments,omitempty"`

	Note         string            `json:"note,omitempty"`
	Steered      bool              `json:"steered,omitempty"`
	Instructions map[string]string `json:"instructions,omitempty"`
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

// Checkpoint is the payload of a compaction/summary event. It stands for the messages SurfaceOp names.
type Checkpoint struct {
	// Content is the summary people see and search; WireContent is all of what the model reads.
	Content     string    `json:"content"`
	WireContent string    `json:"wire_content,omitempty"`
	SurfaceOp   SurfaceOp `json:"surfaceOp"`
	// Request is what the user asked for, if the agent was still working on it.
	Request string `json:"request,omitempty"`
	// Todos holds the arguments of the newest todo_write call.
	Todos        string            `json:"todos,omitempty"`
	ContextHash  string            `json:"context_hash,omitempty"`
	Instructions map[string]string `json:"instructions,omitempty"`
}

type callPayload struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

// LatestTodos returns the arguments of the newest todo_write call, also when only a checkpoint still holds them.
func LatestTodos(events []Event) string {
	for i := len(events) - 1; i >= 0; i-- {
		switch ev := &events[i]; ev.Kind {
		case KindToolCall:
			if p := payloadOf[callPayload](ev); p.Name == "todo_write" {
				return p.Arguments
			}
		case KindCompactionSum:
			if p := payloadOf[Checkpoint](ev); p.Todos != "" {
				return p.Todos
			}
		}
	}
	return ""
}

type SurfaceOp struct {
	Op       string `json:"op"`
	StartSeq int64  `json:"startSeq"`
	EndSeq   int64  `json:"endSeq"`
}

// DeriveSurface replays session_events in seq order, applying prunes and compaction folds in memory.
func (s *Store) DeriveSurface(ctx context.Context, sessionID uuid.UUID) (*Surface, error) {
	events, err := s.LiveEvents(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	return BuildSurface(events), nil
}

// BuildSurface projects a slice of ordered events into the active wire message surface.
func BuildSurface(events []Event) *Surface {
	var entries []SurfaceEntry
	var lastContextHash string
	var instructions map[string]string
	given := map[string]bool{}
	give := func(files map[string]string) {
		if files == nil {
			return
		}
		instructions = files
		for path, version := range files {
			given[InstructionKey(path, version)] = true
		}
	}
	openCompacts := 0

	for _, ev := range ActiveEvents(events) {
		switch ev.Kind {
		case KindUserMessage:
			p := payloadOf[textPayload](&ev)
			if p.ContextHash != "" {
				lastContextHash = p.ContextHash
			}
			give(p.Instructions)
			content := p.WireContent
			if content == "" {
				content = p.Content
			}
			said := p.Content
			if p.Note != "" {
				said += "\n\n" + p.Note
			}
			entries = append(entries, SurfaceEntry{
				Seq: ev.Seq, EndSeq: ev.Seq, Kind: ev.Kind, Said: said, Steered: p.Steered,
				Message: WireMessage{Role: "user", Content: content, Images: imagesOf(p.Attachments)},
			})

		case KindAssistantMessage:
			p := payloadOf[textPayload](&ev)
			if p.Content == "" && len(p.ToolCalls) == 0 {
				continue
			}
			entries = append(entries, SurfaceEntry{
				Seq: ev.Seq, EndSeq: ev.Seq, Kind: ev.Kind,
				Message: WireMessage{Role: "assistant", Content: p.Content, ToolCalls: p.ToolCalls},
			})

		case KindRunInterrupted:
			p := payloadOf[interruptedPayload](&ev)
			if p.PartialContent != "" {
				entries = append(entries, SurfaceEntry{
					Seq: ev.Seq, EndSeq: ev.Seq, Kind: ev.Kind,
					Message: WireMessage{Role: "assistant", Content: p.PartialContent},
				})
			}

		case KindRunResumed:
			p := payloadOf[textPayload](&ev)
			if p.WireContent != "" {
				entries = append(entries, SurfaceEntry{
					Seq: ev.Seq, EndSeq: ev.Seq, Kind: ev.Kind,
					Message: WireMessage{Role: "user", Content: p.WireContent},
				})
			}

		case KindToolResult:
			p := payloadOf[toolResultPayload](&ev)
			entries = append(entries, SurfaceEntry{
				Seq: ev.Seq, EndSeq: ev.Seq, Kind: ev.Kind,
				Message: WireMessage{Role: "tool", ToolCallID: p.ToolCallID, Name: p.Name, Content: p.Content, Images: p.Images},
			})

		case KindCompactionPrune:
			p := payloadOf[prunePayload](&ev)
			for i := range entries {
				if entries[i].Seq == p.TargetSeq && entries[i].Kind == KindToolResult {
					entries[i].Message.Content = p.Replacement
					entries[i].Message.Images = nil
					break
				}
			}

		case KindCompactionSum:
			p := payloadOf[Checkpoint](&ev)
			if p.SurfaceOp.Op == "replace" {
				entries = applyReplaceFold(entries, ev.Seq, p)
				// Whatever was given before is folded away; the checkpoint brings its own copy.
				lastContextHash, instructions, given = p.ContextHash, nil, map[string]bool{}
				give(p.Instructions)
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
		Instructions:        instructions,
		Given:               given,
	}
}

// applyReplaceFold puts a checkpoint in the place of the entries it stands for, which LiveEvents leaves out.
func applyReplaceFold(entries []SurfaceEntry, seq int64, p Checkpoint) []SurfaceEntry {
	out := make([]SurfaceEntry, 0, len(entries)+1)
	inserted := false
	summaryEntry := SurfaceEntry{
		Seq: seq, EndSeq: p.SurfaceOp.EndSeq, Kind: KindCompactionSum, Said: p.Request,
		Message: WireMessage{Role: "user", Content: cmp.Or(p.WireContent, p.Content)},
	}
	for _, e := range entries {
		covered := max(e.Seq, e.EndSeq) >= p.SurfaceOp.StartSeq && e.EndSeq <= p.SurfaceOp.EndSeq
		if !inserted && (covered || e.EndSeq > p.SurfaceOp.EndSeq) {
			out = append(out, summaryEntry)
			inserted = true
		}
		if !covered {
			out = append(out, e)
		}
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
