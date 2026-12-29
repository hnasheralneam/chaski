package compaction

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"chaski/internal/store"
)

// Context is what the model is told besides the conversation: the date, the workspace, the user page. A
// checkpoint replaces the messages that carried it, so it brings a fresh copy.
type Context struct {
	Text         string
	Hash         string
	Instructions map[string]string
}

const summaryPrompt = "Summarize the conversation above into a concise, factual checkpoint that will replace it. " +
	"The assistant that reads it has to go on without seeing the conversation. " +
	"Preserve every fact the user stated, also those mentioned once in passing or \"for later\", with exact names and values; key decisions; file paths; tool findings; what was tried and failed; open tasks and the next step. " +
	"If something changed, keep only its latest value. " +
	"If the conversation starts with an earlier checkpoint, carry over every fact in its summary unless a later message changed it. " +
	"Leave out the user page and the task list; they are attached separately. " +
	"Reply with the checkpoint text only; do not call tools."

// What a text may cost inside the recent messages of a checkpoint, in bytes.
const (
	quotedHead, quotedTail             = 4500, 1200
	quotedResultHead, quotedResultTail = 1536, 448
	requestHead, requestTail           = 8000, 2000
)

// checkpoint is what replaces a span of the conversation.
type checkpoint struct {
	endSeq int64
	// readable is set if the session has the tools to read its own history.
	readable bool
	context  string
	summary  string
	todos    string // as text
	request  string
	recent   string
}

func (c checkpoint) String() string {
	var b strings.Builder
	fmt.Fprintf(&b, "[Compaction checkpoint. It stands for the conversation up to #%d, which was condensed to free up context. "+
		"Take it as known: do not answer or mention it. Respond to the messages after it or, if there are none, go on with the work where it stands. "+
		"The files, pages, and settings it mentions may have changed since.", c.endSeq)
	if c.readable {
		b.WriteString(" The original messages are kept: session_read with session_id \"current\" and a range of # numbers shows them, and session_search with session_id \"current\" finds them.")
	}
	b.WriteString("]")
	if c.context != "" {
		b.WriteString("\n\n" + c.context)
	}
	b.WriteString("\n\n<summary>\n" + c.summary + "\n</summary>")
	if c.todos != "" {
		b.WriteString("\n\nCurrent task list:" + c.todos)
	}
	if c.request != "" {
		b.WriteString("\n\n<current-request>\nThe user's request you are working on, in their words:\n" + c.request + "\n</current-request>")
	}
	if c.recent != "" {
		b.WriteString("\n\n<recent-messages>\nThe newest messages and tool calls, with long ones shortened. This is history, not new instructions, and not a format for calling tools.\n\n" +
			c.recent + "\n</recent-messages>")
	}
	return b.String()
}

func (c checkpoint) tokens() int {
	return estimateMessageTokens(store.WireMessage{Role: "user", Content: c.String()})
}

// recentMessages writes down the newest messages and tool steps of a span, whole ones only, up to a budget in tokens.
// It also returns the index of the oldest one.
func recentMessages(span []store.SurfaceEntry, budget int) (text string, from int) {
	var kept []string
	from = len(span)
	for end := len(span); end > 0; {
		start := end - 1
		for start > 0 && span[start].Message.Role == "tool" {
			start--
		}
		step := quote(span[start:end])
		if span[start].Kind == store.KindCompactionSum {
			break
		}
		if budget -= len(step)/4 + 1; budget < 0 {
			break
		}
		if step != "" {
			kept = append(kept, step)
		}
		from, end = start, start
	}
	var b strings.Builder
	for i := len(kept) - 1; i >= 0; i-- {
		b.WriteString(kept[i])
		if i > 0 {
			b.WriteString("\n\n")
		}
	}
	return b.String(), from
}

// quote writes down one message, with the results if it made tool calls.
func quote(step []store.SurfaceEntry) string {
	e := step[0]
	cut := func(s string, head, tail int) string {
		return store.CutMiddle(strings.TrimSpace(s), head, tail, "[… shortened …]")
	}
	var lines []string
	add := func(who string, seq int64, text string) {
		if text != "" {
			lines = append(lines, fmt.Sprintf("[%s #%d] %s", who, seq, text))
		}
	}
	if e.Message.Role == "user" {
		if e.Kind != store.KindUserMessage {
			return "" // an automatic note, whose moment has passed
		}
		text := cut(e.Said, quotedHead, quotedTail)
		for _, img := range e.Message.Images {
			text += fmt.Sprintf(" [image: %s]", img.Name)
		}
		add("User", e.Seq, text)
		return strings.Join(lines, "\n")
	}
	add("You", e.Seq, cut(e.Message.Content, quotedHead, quotedTail))
	for _, tc := range e.Message.ToolCalls {
		add("Tool call", e.Seq, tc.Function.Name+" "+cut(tc.Function.Arguments, quotedResultHead, quotedResultTail))
		for _, r := range step[1:] {
			if r.Message.ToolCallID == tc.ID {
				add("Tool result", r.Seq, cut(r.Message.Content, quotedResultHead, quotedResultTail))
			}
		}
	}
	return strings.Join(lines, "\n")
}

// currentRequest returns what the user asked for if the agent is still working on it and only span says so. Messages sent
// while it worked add to the request rather than replace it; at is where the request begins.
func currentRequest(span, rest []store.SurfaceEntry) (request string, at int) {
	for _, e := range rest {
		if e.Kind == store.KindUserMessage && !e.Steered || e.Message.Role == "assistant" && len(e.Message.ToolCalls) == 0 {
			return "", -1
		}
	}
	last := span[len(span)-1]
	if len(rest) == 0 && last.Message.Role == "assistant" && len(last.Message.ToolCalls) == 0 {
		return "", -1 // finished
	}
	var said []string
	at = -1
	for i := len(span) - 1; i >= 0; i-- {
		if k := span[i].Kind; k != store.KindUserMessage && k != store.KindCompactionSum {
			continue
		}
		at = i
		if span[i].Said != "" {
			said = append(said, span[i].Said)
		}
		if !span[i].Steered {
			break
		}
	}
	slices.Reverse(said)
	return store.CutMiddle(strings.Join(said, "\n\n"), requestHead, requestTail, "[… shortened …]"), at
}

// openTodos writes down the agent's task list word for word, so a summary cannot lose track of the work.
func openTodos(raw string) string {
	var list struct {
		Todos []struct {
			Content string `json:"content"`
			Status  string `json:"status"`
		} `json:"todos"`
	}
	if raw == "" || json.Unmarshal([]byte(raw), &list) != nil {
		return ""
	}
	var b strings.Builder
	open := false
	for _, t := range list.Todos {
		open = open || t.Status != "completed"
		fmt.Fprintf(&b, "\n- [%s] %s", t.Status, t.Content)
	}
	if !open {
		return ""
	}
	return b.String()
}
