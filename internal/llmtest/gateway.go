// Package llmtest serves a scripted, recording OpenAI-compatible gateway for tests. It is not a model: tests
// describe the bytes the gateway returns and assert on the exact request the program sent. The agent, API, and
// browser suites all use this package so the same request and response shapes are checked everywhere.
package llmtest

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"

	"chaski/internal/store"
)

// Request is one captured HTTP request. Chat requests carry the decoded model request; every request carries its
// path, headers, and raw body so tests can assert on what was sent, not just on a rendered answer.
type Request struct {
	Method        string
	Path          string
	Header        http.Header
	Model         string
	Messages      []store.WireMessage
	ToolsJSON     json.RawMessage
	Stream        bool
	StreamOptions json.RawMessage
	Raw           []byte
	Index         int
	Chat          bool
}

// Last returns the final message of a chat request.
func (r Request) Last() store.WireMessage {
	if len(r.Messages) == 0 {
		return store.WireMessage{}
	}
	return r.Messages[len(r.Messages)-1]
}

// Text joins every message after the system prompt, as the soak gateway does.
func (r Request) Text() string {
	var b strings.Builder
	for _, m := range r.Messages[min(1, len(r.Messages)):] {
		b.WriteString(m.Content)
		b.WriteByte('\n')
	}
	return b.String()
}

// Call is one tool call the scripted model asks for.
type Call struct {
	Name string
	Args string
	ID   string
}

// Usage is the accounting the gateway reports with a response.
type Usage struct {
	Prompt     int
	Completion int
	Cached     int
}

// Reply is the response the scripted model sends. Set SSE to return exact bytes, or use the structured fields.
// Status sends an error status with Body instead of a model response. Hang blocks before writing the body; Stall
// writes a first chunk and then blocks until the client cancels; Cut ends a normal response without [DONE].
type Reply struct {
	Text         string
	Reasoning    string
	Calls        []Call
	Usage        *Usage
	FinishReason string
	SSE          string
	Status       int
	Body         string
	Headers      map[string]string
	Hang         bool
	Stall        bool
	Cut          bool
	Delay        bool
}

// Say scripts a plain answer.
func Say(text string) Reply { return Reply{Text: text} }

// Do scripts one tool call with JSON arguments.
func Do(name string, args map[string]any) Reply {
	raw, _ := json.Marshal(args)
	return Reply{Calls: []Call{{Name: name, Args: string(raw)}}}
}

// DoArgs scripts one tool call with already-encoded arguments.
func DoArgs(name, args string) Reply {
	return Reply{Calls: []Call{{Name: name, Args: args}}}
}

// DoCalls scripts several tool calls in one assistant message.
func DoCalls(calls ...Call) Reply { return Reply{Calls: calls} }

// Script decides the reply for a request. It runs without any gateway lock held, so it may inspect the gateway.
type Script func(Request) Reply

// Gateway records requests and serves the scripted response. Its fields are safe for concurrent use.
type Gateway struct {
	// Window, when positive, rejects requests whose approximate token count exceeds it with a context error.
	Window int
	// Slots, when positive, answers 429 when more requests are active at once.
	Slots int64
	// Model is the model name returned by /v1/models. Default is "test-model".
	Model string
	// MaxInputTokens is advertised by /v1/models. Default is 128000.
	MaxInputTokens int

	mu       sync.Mutex
	script   Script
	requests []Request
	invalid  []string
	active   atomic.Int64
	callID   atomic.Int64

	Overflowed atomic.Int64
	Rejected   atomic.Int64
}

// New returns a gateway that runs script for every chat request.
func New(script Script) *Gateway {
	return &Gateway{script: script, Model: "test-model"}
}

// SetScript replaces the script under the gateway lock.
func (g *Gateway) SetScript(script Script) {
	g.mu.Lock()
	g.script = script
	g.mu.Unlock()
}

// Requests returns a copy of every recorded request in order.
func (g *Gateway) Requests() []Request {
	g.mu.Lock()
	defer g.mu.Unlock()
	out := make([]Request, len(g.requests))
	copy(out, g.requests)
	return out
}

// RequestsMatching returns recorded requests for which keep is true.
func (g *Gateway) RequestsMatching(keep func(Request) bool) []Request {
	var out []Request
	for _, r := range g.Requests() {
		if keep(r) {
			out = append(out, r)
		}
	}
	return out
}

// Invalid returns protocol violations seen in chat requests. A healthy suite ends with none.
func (g *Gateway) Invalid() []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return append([]string(nil), g.invalid...)
}

// validate enforces the wire rules every OpenAI-compatible model relies on: a declared model, valid roles, and a
// tool-call message followed by exactly one result per call before anything else is said.
func validate(req Request) string {
	if req.Model == "" {
		return "request does not declare a model"
	}
	if len(req.Messages) == 0 {
		return "request has no messages"
	}
	open := map[string]bool{}
	for i, m := range req.Messages {
		switch m.Role {
		case "system", "user", "assistant":
			if len(open) > 0 {
				return fmt.Sprintf("message %d (%s) follows %d unanswered tool calls", i, m.Role, len(open))
			}
			for _, tc := range m.ToolCalls {
				if tc.ID == "" {
					return fmt.Sprintf("message %d has a tool call without an id", i)
				}
				if tc.Function.Name == "" {
					return fmt.Sprintf("message %d has a tool call without a name", i)
				}
				open[tc.ID] = true
			}
		case "tool":
			if !open[m.ToolCallID] {
				return fmt.Sprintf("message %d: result for unknown call %q", i, m.ToolCallID)
			}
			delete(open, m.ToolCallID)
		default:
			return fmt.Sprintf("message %d has invalid role %q", i, m.Role)
		}
	}
	if len(open) > 0 {
		return "request ends with unanswered tool calls"
	}
	return ""
}

func tokens(messages []store.WireMessage) int {
	total := 0
	for _, m := range messages {
		raw, _ := json.Marshal(m)
		total += len(raw) / 4
	}
	return total
}

// ServeHTTP implements the OpenAI chat completions and model list endpoints.
func (g *Gateway) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	raw, err := io.ReadAll(io.LimitReader(r.Body, 16<<20))
	if err != nil {
		return // the client gave up while sending, which is no malformed request
	}
	if r.Method == http.MethodGet && (strings.HasSuffix(r.URL.Path, "/models") || strings.HasSuffix(r.URL.Path, "/model/info")) {
		g.record(Request{Method: r.Method, Path: r.URL.Path, Header: r.Header.Clone(), Raw: raw})
		model := g.Model
		if model == "" {
			model = "test-model"
		}
		limit := g.MaxInputTokens
		if limit == 0 {
			limit = 128000
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"data": []any{
			map[string]any{
				"id": model, "object": "model", "model_name": model,
				"model_info": map[string]any{"max_input_tokens": limit, "supports_vision": true, "supports_function_calling": true},
			},
		}})
		return
	}
	if r.Method != http.MethodPost || !strings.HasSuffix(r.URL.Path, "/chat/completions") {
		g.record(Request{Method: r.Method, Path: r.URL.Path, Header: r.Header.Clone(), Raw: raw})
		http.Error(w, "not found", http.StatusNotFound)
		return
	}

	var body struct {
		Model         string              `json:"model"`
		Messages      []store.WireMessage `json:"messages"`
		Tools         json.RawMessage     `json:"tools"`
		Stream        bool                `json:"stream"`
		StreamOptions json.RawMessage     `json:"stream_options"`
	}
	_ = json.Unmarshal(raw, &body)
	req := Request{
		Method: r.Method, Path: r.URL.Path, Header: r.Header.Clone(),
		Model: body.Model, Messages: body.Messages, ToolsJSON: body.Tools, Stream: body.Stream,
		StreamOptions: body.StreamOptions, Raw: raw, Chat: true,
	}

	if g.Slots > 0 {
		if g.active.Add(1) > g.Slots {
			g.active.Add(-1)
			g.Rejected.Add(1)
			g.record(req)
			writeError(w, http.StatusTooManyRequests, `{"error":{"message":"rate limited"}}`)
			return
		}
		defer g.active.Add(-1)
	}

	bad := validate(req)
	g.mu.Lock()
	req.Index = len(g.requests)
	g.requests = append(g.requests, req)
	if bad != "" {
		g.invalid = append(g.invalid, fmt.Sprintf("request %d: %s", req.Index, bad))
	}
	script := g.script
	g.mu.Unlock()
	if bad != "" {
		writeError(w, http.StatusBadRequest, fmt.Sprintf(`{"error":{"message":%q}}`, bad))
		return
	}

	if g.Window > 0 && tokens(body.Messages) > g.Window {
		g.Overflowed.Add(1)
		writeError(w, http.StatusBadRequest, `{"error":{"code":"context_length_exceeded","message":"maximum context length exceeded"}}`)
		return
	}

	reply := Say("ok")
	if script != nil {
		reply = script(req)
	}
	writeReply(w, r, reply, func() string {
		return fmt.Sprintf("call_%d", g.callID.Add(1))
	})
}

func (g *Gateway) record(req Request) {
	g.mu.Lock()
	req.Index = len(g.requests)
	g.requests = append(g.requests, req)
	g.mu.Unlock()
}

func writeError(w http.ResponseWriter, status int, body string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = io.WriteString(w, body)
}

func writeReply(w http.ResponseWriter, r *http.Request, reply Reply, nextID func() string) {
	for k, v := range reply.Headers {
		w.Header().Set(k, v)
	}
	if reply.Status != 0 && reply.Status != http.StatusOK {
		body := reply.Body
		if body == "" {
			body = fmt.Sprintf(`{"error":{"message":%q}}`, http.StatusText(reply.Status))
		}
		writeError(w, reply.Status, body)
		return
	}
	if reply.Hang {
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
		<-r.Context().Done()
		return
	}
	if reply.SSE != "" {
		w.Header().Set("Content-Type", "text/event-stream")
		// The scripts in the agent suite write SSE chunks and may put HANG on its own chunk to keep the
		// response open. Preserve that shape while also accepting a whole SSE body.
		for _, chunk := range strings.SplitAfter(reply.SSE, "\n\n") {
			if strings.TrimSpace(chunk) == "HANG" {
				if f, ok := w.(http.Flusher); ok {
					f.Flush()
				}
				<-r.Context().Done()
				return
			}
			_, _ = io.WriteString(w, chunk)
			if f, ok := w.(http.Flusher); ok {
				f.Flush()
			}
		}
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	flusher, _ := w.(http.Flusher)
	finish := reply.FinishReason
	if finish == "" {
		if len(reply.Calls) > 0 {
			finish = "tool_calls"
		} else {
			finish = "stop"
		}
	}
	delta := map[string]any{}
	if reply.Text != "" {
		delta["content"] = reply.Text
	}
	if reply.Reasoning != "" {
		delta["reasoning_content"] = reply.Reasoning
	}
	if len(reply.Calls) > 0 {
		calls := make([]map[string]any, 0, len(reply.Calls))
		for i, c := range reply.Calls {
			id := c.ID
			if id == "" {
				id = nextID()
			}
			calls = append(calls, map[string]any{
				"index": i, "id": id, "type": "function",
				"function": map[string]string{"name": c.Name, "arguments": c.Args},
			})
		}
		delta["tool_calls"] = calls
	}
	chunk := map[string]any{
		"choices": []any{map[string]any{"delta": delta, "finish_reason": finish}},
	}
	usage := reply.Usage
	if usage == nil {
		usage = &Usage{Prompt: 1, Completion: max(1, len(reply.Text)/4+20*len(reply.Calls))}
	}
	chunk["usage"] = map[string]any{
		"prompt_tokens": usage.Prompt, "completion_tokens": usage.Completion,
		"prompt_tokens_details": map[string]int{"cached_tokens": usage.Cached},
	}
	writeChunk := func() {
		raw, _ := json.Marshal(chunk)
		fmt.Fprintf(w, "data: %s\n\n", raw)
		if flusher != nil {
			flusher.Flush()
		}
	}
	if reply.Stall {
		writeChunk()
		<-r.Context().Done()
		return
	}
	writeChunk()
	if !reply.Cut {
		_, _ = io.WriteString(w, "data: [DONE]\n\n")
		if flusher != nil {
			flusher.Flush()
		}
	}
}
