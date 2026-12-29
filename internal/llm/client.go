package llm

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"chaski/internal/config"
	"chaski/internal/store"

	"github.com/google/uuid"
)

type Client struct {
	main config.Endpoint
	http *http.Client

	// Endpoints finds the endpoint a request names. Requests without one go to the main gateway.
	Endpoints func(id string) (config.Endpoint, error)

	// Images resolves images in messages. Without it, requests carry a note in their place.
	Images ImageLoader

	retryDelays []time.Duration
	// busyDelays apply to rate limits, which clear once the gateway's other requests finish, and to an unreachable
	// gateway, since networks and restarts take longer than a moment to come back.
	busyDelays   []time.Duration
	stallTimeout time.Duration

	effortMu sync.Mutex
	efforts  map[modelKey][]string // efforts each picky model accepts, learned from its refusals
	// OnEffortsChanged, if set, is called with the full learned effort map whenever a model teaches us its allowed levels.
	OnEffortsChanged func(map[string][]string)

	warmMu   sync.Mutex
	warmedAt map[warmKey]time.Time // last warmup completion per (endpoint, model, header, effort)
	warming  map[warmKey]bool      // in-flight warmups to coalesce concurrent opens
}

// NewClient returns a client for a gateway, whose address does not include the version.
func NewClient(gatewayURL, apiKey string) *Client {
	return NewEndpointClient(config.Endpoint{BaseURL: strings.TrimRight(gatewayURL, "/") + "/v1", APIKey: apiKey})
}

// NewEndpointClient returns a client whose requests go to e unless they name another endpoint.
func NewEndpointClient(e config.Endpoint) *Client {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.MaxIdleConns = 64
	tr.MaxIdleConnsPerHost = 16
	tr.IdleConnTimeout = 5 * time.Minute
	return &Client{
		main: e,
		http: &http.Client{Transport: tr},

		retryDelays: []time.Duration{time.Second, 3 * time.Second},
		busyDelays:  []time.Duration{2 * time.Second, 5 * time.Second, 10 * time.Second, 20 * time.Second, 30 * time.Second, 30 * time.Second},
		// Long prompts on local hardware can take minutes to prefill before the first byte.
		stallTimeout: 10 * time.Minute,
	}
}

// toolNewsEvery is the pace at which a growing tool call is reported.
const toolNewsEvery = 300 * time.Millisecond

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
				ExtraContent json.RawMessage `json:"extra_content"`
			} `json:"tool_calls"`
		} `json:"delta"`
		FinishReason string `json:"finish_reason"`
	} `json:"choices"`
	Usage *struct {
		PromptTokens         int `json:"prompt_tokens"`
		CompletionTokens     int `json:"completion_tokens"`
		CacheReadInputTokens int `json:"cache_read_input_tokens"`
		PromptCacheHitTokens int `json:"prompt_cache_hit_tokens"`
		PromptTokensDetails  *struct {
			CachedTokens int `json:"cached_tokens"`
		} `json:"prompt_tokens_details"`
		CompletionTokensDetails *struct {
			ReasoningTokens int `json:"reasoning_tokens"`
		} `json:"completion_tokens_details"`
	} `json:"usage"`
	Timings json.RawMessage `json:"timings"`
	Error   json.RawMessage `json:"error"`
}

// StreamChat sends a canonical OpenAI-compatible SSE request and extracts live deltas and telemetry.
// Transient failures are retried, but only while no answer text has been streamed to onDelta. An effort the model does not
// accept is replaced by the nearest one it does.
func (c *Client) StreamChat(ctx context.Context, req ChatRequest, onDelta func(StreamDelta)) (*ChatResponse, error) {
	to := c.main
	if req.Endpoint != "" {
		if c.Endpoints == nil {
			return nil, fmt.Errorf("unknown model endpoint %q", req.Endpoint)
		}
		var err error
		if to, err = c.Endpoints(req.Endpoint); err != nil {
			return nil, err
		}
	}
	req.keepExtra = isGoogle(to.BaseURL)
	key, wanted := modelKey{req.Endpoint, req.Model}, req.Effort
	req.Effort = c.fitEffort(key, wanted)
	body, err := BuildRequest(req, c.Images)
	if err != nil {
		return nil, err
	}
	streamed := false
	emit := func(d StreamDelta) {
		streamed = streamed || d.ContentDelta != ""
		if onDelta != nil {
			onDelta(d)
		}
	}
	refits := 0 // bounded, since deployments of one model could disagree
	for attempt := 0; ; attempt++ {
		resp, err := c.streamOnce(ctx, to, body, emit)
		if resp != nil {
			resp.Effort = req.Effort
		}
		if levels, rejected := rejectedEffort(err); rejected && req.Effort != "" && !streamed && refits < 2 {
			refits++
			c.learnEfforts(key, levels)
			if next := c.fitEffort(key, wanted); next != req.Effort {
				req.Effort = next
				if body, err = BuildRequest(req, c.Images); err != nil {
					return nil, err
				}
				attempt--
				continue
			}
		}
		delays := c.retryDelays
		switch {
		case isUnreachable(err), isBusy(err) && !req.HasFallback:
			delays = c.busyDelays
		case errors.Is(err, errStalled) && req.HasFallback:
			delays = nil
		}
		if err == nil || streamed || attempt >= len(delays) || !isTransient(ctx, err) {
			return resp, err
		}
		emit(StreamDelta{Retry: err})
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(delays[attempt]):
		}
	}
}

func (c *Client) streamOnce(ctx context.Context, to config.Endpoint, body []byte, onDelta func(StreamDelta)) (*ChatResponse, error) {
	reqCtx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	stall := time.AfterFunc(c.stallTimeout, func() {
		cancel(fmt.Errorf("%w: nothing arrived for %s", errStalled, c.stallTimeout))
	})
	defer stall.Stop()
	fail := func(err error) error {
		if ctx.Err() == nil && reqCtx.Err() != nil {
			return context.Cause(reqCtx)
		}
		return err
	}

	httpReq, err := http.NewRequestWithContext(reqCtx, http.MethodPost, to.BaseURL+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	if to.APIKey != "" {
		httpReq.Header.Set("Authorization", "Bearer "+to.APIKey)
	}

	tStart := time.Now()
	resp, err := c.http.Do(httpReq)
	if err != nil {
		return nil, fail(connError{err})
	}
	tHeaders := time.Now()
	defer resp.Body.Close()

	if resp.StatusCode >= 400 {
		errBody, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return nil, newAPIError(resp.StatusCode, string(errBody))
	}

	var contentBuf, reasoningBuf strings.Builder
	var contentCheck, reasoningCheck runawayCheck
	type toolAccum struct {
		tc   store.WireToolCall
		name strings.Builder
		args strings.Builder
	}
	toolMap := make(map[int]*toolAccum)
	var firstToken, firstReasoning, firstContent, lastToken, toolNews time.Time
	toolBytes := 0
	var tel Telemetry

	stampToken := func() time.Time {
		now := time.Now()
		if firstToken.IsZero() {
			firstToken = now
		}
		lastToken = now
		return now
	}

	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 64*1024), 4*1024*1024)
	finished := false
	finishReason := ""
	for sc.Scan() {
		stall.Reset(c.stallTimeout)
		line := strings.TrimSpace(sc.Text())
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if data == "[DONE]" {
			finished = true
			continue
		}
		if data == "" {
			continue
		}

		var chunk sseChunk
		if err := json.Unmarshal([]byte(data), &chunk); err != nil {
			continue
		}
		if len(chunk.Error) > 0 && string(chunk.Error) != "null" {
			return nil, newAPIError(errorCode(chunk.Error), string(chunk.Error))
		}
		if chunk.Usage != nil {
			tel.PromptTokens = chunk.Usage.PromptTokens
			tel.CompletionTokens = chunk.Usage.CompletionTokens
			if chunk.Usage.PromptTokensDetails != nil {
				tel.CachedTokens = chunk.Usage.PromptTokensDetails.CachedTokens
			}
			if tel.CachedTokens == 0 {
				if chunk.Usage.PromptCacheHitTokens > 0 {
					tel.CachedTokens = chunk.Usage.PromptCacheHitTokens
				} else if chunk.Usage.CacheReadInputTokens > 0 {
					tel.CachedTokens = chunk.Usage.CacheReadInputTokens
				}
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

		if r := chunk.Choices[0].FinishReason; r != "" {
			finished = true
			finishReason = r
		}
		delta := chunk.Choices[0].Delta
		if r := cmp.Or(delta.ReasoningContent, delta.Reasoning); r != "" {
			now := stampToken()
			if firstReasoning.IsZero() {
				firstReasoning = now
			}
			reasoningBuf.WriteString(r)
			onDelta(StreamDelta{ReasoningDelta: r})
			if reasoningCheck.hit(reasoningBuf.String()) {
				return nil, ErrRunaway
			}
		}
		if delta.Content != "" {
			now := stampToken()
			if firstContent.IsZero() {
				firstContent = now
			}
			contentBuf.WriteString(delta.Content)
			onDelta(StreamDelta{ContentDelta: delta.Content})
			if contentCheck.hit(contentBuf.String()) {
				return nil, ErrRunaway
			}
		}
		for _, tc := range delta.ToolCalls {
			stampToken()
			cur, ok := toolMap[tc.Index]
			if !ok {
				cur = &toolAccum{tc: store.WireToolCall{Type: "function"}}
				toolMap[tc.Index] = cur
			}
			if tc.ID != "" {
				cur.tc.ID = tc.ID
			}
			if tc.Type != "" {
				cur.tc.Type = tc.Type
			}
			if len(tc.ExtraContent) > 0 {
				cur.tc.ExtraContent = tc.ExtraContent
			}
			if tc.Function.Name != "" {
				cur.name.WriteString(tc.Function.Name)
			}
			if tc.Function.Arguments != "" {
				cur.args.WriteString(tc.Function.Arguments)
				toolBytes += len(tc.Function.Arguments)
			}
			if cur.name.Len() > 0 && lastToken.Sub(toolNews) >= toolNewsEvery {
				toolNews = lastToken
				onDelta(StreamDelta{ToolName: cur.name.String(), ToolBytes: toolBytes})
			}
		}
	}
	if err := sc.Err(); err != nil {
		if errors.Is(err, bufio.ErrTooLong) {
			return nil, err
		}
		return nil, fail(connError{err})
	}
	if !finished {
		return nil, errStreamCut
	}

	tEnd := time.Now()
	finalizeTelemetry(&tel, tStart, tHeaders, firstToken, firstReasoning, firstContent, lastToken, tEnd)

	indices := make([]int, 0, len(toolMap))
	for idx := range toolMap {
		indices = append(indices, idx)
	}
	sort.Ints(indices)
	toolCalls := make([]store.WireToolCall, 0, len(indices))
	for _, idx := range indices {
		acc := toolMap[idx]
		tc := acc.tc
		tc.Function.Name = acc.name.String()
		tc.Function.Arguments = acc.args.String()
		if tc.ID == "" {
			tc.ID = "call_" + uuid.NewString()[:12]
		}
		if strings.TrimSpace(tc.Function.Arguments) == "" {
			tc.Function.Arguments = "{}"
		}
		toolCalls = append(toolCalls, tc)
	}

	return &ChatResponse{
		Content:   contentBuf.String(),
		Reasoning: strings.TrimSpace(reasoningBuf.String()),
		ToolCalls: toolCalls,
		Telemetry: tel,
		Truncated: finishReason == "length",
	}, nil
}
