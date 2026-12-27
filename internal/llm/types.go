package llm

import (
	"encoding/json"

	"chaski/internal/store"
)

type ChatRequest struct {
	// Endpoint is the ID of the endpoint to ask; empty is the main gateway.
	Endpoint     string
	Model        string
	SystemPrompt string
	ToolsJSON    json.RawMessage
	Messages     []store.WireMessage
	// Effort is the reasoning effort to ask for; empty leaves it to the model.
	Effort string
	// TextOnly replaces images with a note, for models that cannot see them.
	TextOnly bool
	// HasFallback gives up on a busy or silent model sooner, because the caller has another one to turn to.
	HasFallback bool

	keepExtra bool // send tool calls with their ExtraContent, which other services than Google may refuse
}

// ImageLoader returns the URL a request carries for an image.
type ImageLoader func(store.Attachment) (string, error)

type Telemetry struct {
	PromptTokens     int             `json:"prompt_tokens"`
	CachedTokens     int             `json:"cached_tokens"`
	CompletionTokens int             `json:"completion_tokens"`
	ReasoningTokens  int             `json:"reasoning_tokens,omitempty"`
	PreflightMs      int64           `json:"preflight_ms,omitempty"`
	HeadersMs        int64           `json:"headers_ms,omitempty"`
	TTFTMs           int64           `json:"ttft_ms"`
	TTFTReasoningMs  int64           `json:"ttft_reasoning_ms,omitempty"`
	TTFTContentMs    int64           `json:"ttft_content_ms,omitempty"`
	DecodeMs         int64           `json:"decode_ms"`
	TotalMs          int64           `json:"total_ms"`
	PrefillTPS       float64         `json:"prefill_tps"`
	DecodeTPS        float64         `json:"decode_tps"`
	RawTimings       json.RawMessage `json:"raw_timings,omitempty"`
}

type StreamDelta struct {
	ContentDelta   string
	ReasoningDelta string
	// ToolName is the tool whose call is being written; ToolBytes is how much of all calls has arrived.
	ToolName  string
	ToolBytes int
	// Retry is set when an attempt failed and another follows. Everything streamed for this request so far is void.
	Retry error
}

type ChatResponse struct {
	Content string
	// Reasoning is kept for display and never sent back to a model.
	Reasoning string
	ToolCalls []store.WireToolCall
	Telemetry Telemetry
	// Effort is the reasoning effort the request ended up with.
	Effort string
	// Truncated is set when the model hit its output limit mid-answer.
	Truncated bool
}
