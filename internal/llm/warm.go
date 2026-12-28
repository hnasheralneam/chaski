package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"

	"chaski/internal/config"
	"chaski/internal/store"
)

const warmTTL = 2 * time.Minute

type warmKey struct {
	endpoint   string
	model      string
	headerHash string
	effort     string
}

var publicCloudHosts = map[string]bool{
	"api.openai.com":                    true,
	"api.anthropic.com":                 true,
	"generativelanguage.googleapis.com": true,
	"openrouter.ai":                     true,
	"api.groq.com":                      true,
	"api.mistral.ai":                    true,
	"api.together.xyz":                  true,
	"api.deepseek.com":                  true,
	"api.x.ai":                          true,
	"api.perplexity.ai":                 true,
	"api.fireworks.ai":                  true,
	"api.cohere.com":                    true,
}

// isWarmableEndpoint reports whether e points at an endpoint this machine can reach locally or privately. Warming
// sends an extra model request, so it is never done for a public, potentially metered service.
func isWarmableEndpoint(e config.Endpoint) bool {
	if e.Provider != "" || e.BaseURL == "" {
		return false
	}
	u, err := url.Parse(e.BaseURL)
	if err != nil {
		return false
	}
	host := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(u.Hostname())), ".")
	if host == "" || publicCloudHosts[host] {
		return false
	}
	addr, err := netip.ParseAddr(host)
	if err == nil {
		addr = addr.Unmap()
		if addr.IsLoopback() || addr.IsPrivate() || addr.IsLinkLocalUnicast() || addr.IsLinkLocalMulticast() || addr.IsUnspecified() {
			return true
		}
		if addr.Is4() {
			b := addr.As4()
			if b[0] == 100 && b[1] >= 64 && b[1] <= 127 { // Tailscale and other carrier-grade NAT networks
				return true
			}
		}
		return false
	}
	if host == "localhost" || strings.HasSuffix(host, ".localhost") || !strings.Contains(host, ".") ||
		strings.HasSuffix(host, ".local") ||
		strings.HasSuffix(host, ".internal") ||
		strings.HasSuffix(host, ".lan") ||
		strings.HasSuffix(host, ".home") {
		return true
	}
	return false
}

// WarmPrefix primes the endpoint's KV cache with the frozen system prompt and tool schemas so the
// user's first message only prefills their prompt. It only runs for local/private endpoints and
// coalesces/deduplicates calls within warmTTL. Returns true if a warmup request was sent.
func (c *Client) WarmPrefix(ctx context.Context, req ChatRequest, headerHash string) bool {
	if req.Model == "" || (req.SystemPrompt == "" && len(req.ToolsJSON) == 0) {
		return false
	}
	to := c.main
	if req.Endpoint != "" {
		if c.Endpoints == nil {
			return false
		}
		var err error
		if to, err = c.Endpoints(req.Endpoint); err != nil {
			return false
		}
	}
	if !isWarmableEndpoint(to) {
		return false
	}

	effort := c.fitEffort(modelKey{req.Endpoint, req.Model}, req.Effort)
	key := warmKey{endpoint: req.Endpoint, model: req.Model, headerHash: headerHash, effort: effort}

	now := time.Now()
	c.warmMu.Lock()
	if c.warming[key] || now.Sub(c.warmedAt[key]) < warmTTL {
		c.warmMu.Unlock()
		return false
	}
	if c.warming == nil {
		c.warming = map[warmKey]bool{}
	}
	if c.warmedAt == nil {
		c.warmedAt = map[warmKey]time.Time{}
	}
	c.warming[key] = true
	if len(c.warmedAt) > 64 {
		for k, t := range c.warmedAt {
			if now.Sub(t) >= warmTTL {
				delete(c.warmedAt, k)
			}
		}
	}
	c.warmMu.Unlock()

	ok := false
	defer func() {
		c.warmMu.Lock()
		delete(c.warming, key)
		if ok {
			c.warmedAt[key] = time.Now()
		}
		c.warmMu.Unlock()
	}()

	msgs := make([]store.WireMessage, 0, 2)
	if req.SystemPrompt != "" {
		msgs = append(msgs, store.WireMessage{Role: "system", Content: req.SystemPrompt})
	}
	msgs = append(msgs, store.WireMessage{Role: "user", Content: " "})

	payload := wireRequest{
		Messages:        msgs,
		Model:           req.Model,
		MaxTokens:       1,
		ReasoningEffort: effort,
		Stream:          false,
	}
	if tools := bytes.TrimSpace(req.ToolsJSON); len(tools) > 0 && !bytes.Equal(tools, []byte("[]")) && !bytes.Equal(tools, []byte("null")) {
		payload.Tools = tools
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(payload); err != nil {
		return false
	}
	body := bytes.TrimSuffix(buf.Bytes(), []byte("\n"))

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, to.BaseURL+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return false
	}
	httpReq.Header.Set("Content-Type", "application/json")
	if to.APIKey != "" {
		httpReq.Header.Set("Authorization", "Bearer "+to.APIKey)
	}
	resp, err := c.http.Do(httpReq)
	if err != nil {
		return false
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 8192))
	_ = resp.Body.Close()
	ok = resp.StatusCode >= 200 && resp.StatusCode < 300
	return ok
}
