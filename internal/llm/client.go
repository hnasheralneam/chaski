package llm

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"

	"chaski/internal/config"
	"chaski/internal/store"
)

type Client struct {
	baseURL string
	apiKey  string
	http    *http.Client
}

func NewClient(baseURL, apiKey string) *Client {
	return &Client{
		baseURL: strings.TrimRight(baseURL, "/"),
		apiKey:  apiKey,
		http:    &http.Client{},
	}
}

type sseChunk struct {
	Choices []struct {
		Delta struct {
			Content          string `json:"content"`
			ReasoningContent string `json:"reasoning_content"`
			Reasoning        string `json:"reasoning"`
			ToolCalls        []struct {
				Index    int    `json:"index"`
				ID       string `json:"id"`
				Type     string `json:"type"`
				Function struct {
					Name      string `json:"name"`
					Arguments string `json:"arguments"`
				} `json:"function"`
			} `json:"tool_calls"`
		} `json:"delta"`
	} `json:"choices"`
	Usage *struct {
		PromptTokens        int `json:"prompt_tokens"`
		CompletionTokens    int `json:"completion_tokens"`
		PromptTokensDetails *struct {
			CachedTokens int `json:"cached_tokens"`
		} `json:"prompt_tokens_details"`
		CompletionTokensDetails *struct {
			ReasoningTokens int `json:"reasoning_tokens"`
		} `json:"completion_tokens_details"`
	} `json:"usage"`
	Timings json.RawMessage `json:"timings"`
}

type localTimings struct {
	PromptPerSecond    float64 `json:"prompt_per_second"`
	PredictedPerSecond float64 `json:"predicted_per_second"`
}

// StreamChat sends a canonical OpenAI-compatible SSE request and extracts live deltas and telemetry.
func (c *Client) StreamChat(ctx context.Context, req ChatRequest, onDelta func(StreamDelta)) (*ChatResponse, error) {
	body, err := buildCanonicalRequest(req)
	if err != nil {
		return nil, err
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/v1/chat/completions", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	if c.apiKey != "" {
		httpReq.Header.Set("Authorization", "Bearer "+c.apiKey)
	}

	tStart := time.Now()
	resp, err := c.http.Do(httpReq)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 400 {
		errBody, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		msg := strings.TrimSpace(string(errBody))
		if isContextOverflow(resp.StatusCode, msg) {
			return nil, fmt.Errorf("%w: %s", ErrContextOverflow, msg)
		}
		return nil, fmt.Errorf("llm status %d: %s", resp.StatusCode, msg)
	}

	var contentBuf strings.Builder
	toolMap := make(map[int]*store.WireToolCall)
	var firstToken, lastToken time.Time
	var tel Telemetry

	stampToken := func() {
		now := time.Now()
		if firstToken.IsZero() {
			firstToken = now
		}
		lastToken = now
	}

	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 64*1024), 4*1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if data == "" || data == "[DONE]" {
			continue
		}

		var chunk sseChunk
		if err := json.Unmarshal([]byte(data), &chunk); err != nil {
			continue
		}
		if chunk.Usage != nil {
			tel.PromptTokens = chunk.Usage.PromptTokens
			tel.CompletionTokens = chunk.Usage.CompletionTokens
			if chunk.Usage.PromptTokensDetails != nil {
				tel.CachedTokens = chunk.Usage.PromptTokensDetails.CachedTokens
			}
			if chunk.Usage.CompletionTokensDetails != nil {
				tel.ReasoningTokens = chunk.Usage.CompletionTokensDetails.ReasoningTokens
			}
		}
		if len(chunk.Timings) > 0 && string(chunk.Timings) != "null" {
			tel.RawTimings = chunk.Timings
		}
		if len(chunk.Choices) == 0 {
			continue
		}

		delta := chunk.Choices[0].Delta
		if delta.ReasoningContent != "" || delta.Reasoning != "" {
			stampToken()
		}
		if delta.Content != "" {
			stampToken()
			contentBuf.WriteString(delta.Content)
			if onDelta != nil {
				onDelta(StreamDelta{ContentDelta: delta.Content})
			}
		}
		for _, tc := range delta.ToolCalls {
			stampToken()
			cur, ok := toolMap[tc.Index]
			if !ok {
				cur = &store.WireToolCall{Type: "function"}
				toolMap[tc.Index] = cur
			}
			if tc.ID != "" {
				cur.ID = tc.ID
			}
			if tc.Type != "" {
				cur.Type = tc.Type
			}
			if tc.Function.Name != "" {
				cur.Function.Name += tc.Function.Name
			}
			if tc.Function.Arguments != "" {
				cur.Function.Arguments += tc.Function.Arguments
			}
		}
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}

	tEnd := time.Now()
	finalizeTelemetry(&tel, tStart, firstToken, lastToken, tEnd)

	indices := make([]int, 0, len(toolMap))
	for idx := range toolMap {
		indices = append(indices, idx)
	}
	sort.Ints(indices)
	toolCalls := make([]store.WireToolCall, 0, len(indices))
	for _, idx := range indices {
		toolCalls = append(toolCalls, *toolMap[idx])
	}

	return &ChatResponse{
		Content:     contentBuf.String(),
		ToolCalls:   toolCalls,
		Telemetry:   tel,
		RequestJSON: body,
	}, nil
}

func buildCanonicalRequest(req ChatRequest) ([]byte, error) {
	msgs := make([]store.WireMessage, 0, len(req.Messages)+1)
	if req.SystemPrompt != "" {
		msgs = append(msgs, store.WireMessage{Role: "system", Content: req.SystemPrompt})
	}
	msgs = append(msgs, req.Messages...)

	payload := map[string]any{
		"model":          req.Model,
		"messages":       msgs,
		"stream":         true,
		"stream_options": map[string]any{"include_usage": true},
	}
	if len(req.ToolsJSON) > 0 && string(req.ToolsJSON) != "[]" && string(req.ToolsJSON) != "null" {
		var toolsAny any
		if err := json.Unmarshal(req.ToolsJSON, &toolsAny); err != nil {
			return nil, err
		}
		payload["tools"] = toolsAny
	}
	return config.CanonicalJSON(payload)
}

func finalizeTelemetry(tel *Telemetry, tStart, firstToken, lastToken, tEnd time.Time) {
	totalDur := tEnd.Sub(tStart)
	tel.TotalMs = totalDur.Milliseconds()

	var ttftDur, decodeDur time.Duration
	if firstToken.IsZero() {
		ttftDur = totalDur
		tel.TTFTMs = tel.TotalMs
	} else {
		ttftDur = firstToken.Sub(tStart)
		tel.TTFTMs = ttftDur.Milliseconds()
		if !lastToken.IsZero() && lastToken.After(firstToken) {
			decodeDur = lastToken.Sub(firstToken)
			tel.DecodeMs = decodeDur.Milliseconds()
		}
	}

	var lt localTimings
	if len(tel.RawTimings) > 0 {
		_ = json.Unmarshal(tel.RawTimings, &lt)
	}
	if lt.PromptPerSecond > 0 {
		tel.PrefillTPS = lt.PromptPerSecond
	} else if ttftDur > 0 && tel.PromptTokens > 0 {
		uncached := tel.PromptTokens - tel.CachedTokens
		if uncached < 0 {
			uncached = tel.PromptTokens
		}
		if uncached > 0 {
			tel.PrefillTPS = float64(uncached) / ttftDur.Seconds()
		}
	}
	if lt.PredictedPerSecond > 0 {
		tel.DecodeTPS = lt.PredictedPerSecond
	} else if decodeDur > 0 && tel.CompletionTokens > 1 {
		tel.DecodeTPS = float64(tel.CompletionTokens-1) / decodeDur.Seconds()
	}
}

func isContextOverflow(status int, body string) bool {
	if status != http.StatusBadRequest && status != http.StatusRequestEntityTooLarge {
		return false
	}
	lower := strings.ToLower(body)
	return strings.Contains(lower, "context_length_exceeded") ||
		strings.Contains(lower, "maximum context length") ||
		strings.Contains(lower, "context window") ||
		strings.Contains(lower, "too many tokens")
}
