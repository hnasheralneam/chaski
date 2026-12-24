package llm

import (
	"encoding/json"
	"errors"

	"chaski/internal/store"
)

var ErrContextOverflow = errors.New("context length exceeded")

type ChatRequest struct {
	Model        string
	SystemPrompt string
	ToolsJSON    json.RawMessage
	Messages     []store.WireMessage
}

type Telemetry struct {
	PromptTokens     int             `json:"prompt_tokens"`
	CachedTokens     int             `json:"cached_tokens"`
	CompletionTokens int             `json:"completion_tokens"`
	ReasoningTokens  int             `json:"reasoning_tokens,omitempty"`
	TTFTMs           int64           `json:"ttft_ms"`
	DecodeMs         int64           `json:"decode_ms"`
	TotalMs          int64           `json:"total_ms"`
	PrefillTPS       float64         `json:"prefill_tps"`
	DecodeTPS        float64         `json:"decode_tps"`
	RawTimings       json.RawMessage `json:"raw_timings,omitempty"`
}

type StreamDelta struct {
	ContentDelta string
	ToolCall     *store.WireToolCall
}

type ChatResponse struct {
	Content     string
	ToolCalls   []store.WireToolCall
	Telemetry   Telemetry
	RequestJSON json.RawMessage
}
