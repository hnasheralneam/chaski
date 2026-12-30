package llm

import (
	"context"
	"encoding/json"
	"io"
	"maps"
	"net/http"
	"sort"
	"strings"
	"sync"
)

// DiscoveredModel describes a model an endpoint says it serves.
type DiscoveredModel struct {
	ID             string `json:"id"`
	ContextWindow  int    `json:"context_window"`
	SupportsVision *bool  `json:"supports_vision,omitempty"`
	SupportsAudio  *bool  `json:"supports_audio,omitempty"`
	// ListedContext is the public provider list's context size, for endpoints that do not report one.
	ListedContext int `json:"listed_context,omitempty"`
}

// ContextLimits returns the context size of each model the gateway serves. A model with several deployments gets
// the smallest of theirs, since a request can land on any of them.
func (c *Client) ContextLimits(ctx context.Context) (map[string]int, error) {
	models, err := c.DiscoverModels(ctx)
	return Limits(models), err
}

// Limits returns the context sizes the models came with, by model name.
func Limits(models []DiscoveredModel) map[string]int {
	limits := make(map[string]int, len(models))
	for _, m := range models {
		if m.ContextWindow > 0 {
			limits[m.ID] = m.ContextWindow
		}
	}
	return limits
}

// DiscoverModels queries the gateway for available models, their real context sizes, and vision support.
func (c *Client) DiscoverModels(ctx context.Context) ([]DiscoveredModel, error) {
	byID := map[string]*DiscoveredModel{}
	add := func(model string, vision *bool, sizes ...float64) {
		if model == "" {
			return
		}
		entry, ok := byID[model]
		if !ok {
			entry = &DiscoveredModel{ID: model}
			byID[model] = entry
		}
		if vision != nil {
			if entry.SupportsVision == nil {
				v := *vision
				entry.SupportsVision = &v
			} else if !*vision {
				// Multi-deployment models only count as vision-capable if every deployment supports it.
				f := false
				entry.SupportsVision = &f
			}
		}
		for _, size := range sizes {
			if n := int(size); n > 0 {
				if entry.ContextWindow == 0 || n < entry.ContextWindow {
					entry.ContextWindow = n
				}
				return
			}
		}
	}

	var info struct {
		Data []struct {
			Name string `json:"model_name"`
			Info struct {
				MaxInput       float64 `json:"max_input_tokens"`
				Max            float64 `json:"max_tokens"`
				SupportsVision *bool   `json:"supports_vision"`
			} `json:"model_info"`
		} `json:"data"`
	}
	// Only LiteLLM lists deployments; its /v1/models reports the largest one.
	root, versioned := strings.CutSuffix(c.main.BaseURL, "/v1")
	url := c.main.BaseURL + "/models"
	if isAnthropic(url) {
		url += "?limit=1000" // it sends 20 at a time otherwise
	}
	var list struct {
		Data []struct {
			ID            string  `json:"id"`
			MaxInput      float64 `json:"max_input_tokens"`
			MaxModelLen   float64 `json:"max_model_len"`  // vLLM
			ContextLength float64 `json:"context_length"` // OpenRouter
			Meta          struct {
				Ctx float64 `json:"n_ctx"` // llama.cpp
			} `json:"meta"`
		} `json:"data"`
	}
	var infoErr, listErr error
	var wg sync.WaitGroup
	if versioned {
		wg.Go(func() { infoErr = c.getJSON(ctx, root+"/model/info", &info) })
	}
	wg.Go(func() { listErr = c.getJSON(ctx, url, &list) })
	wg.Wait()

	if versioned && infoErr == nil {
		for _, m := range info.Data {
			add(m.Name, m.Info.SupportsVision, m.Info.MaxInput, m.Info.Max)
		}
	}
	if listErr != nil && len(byID) == 0 {
		return nil, listErr
	}
	// Chaski Relay can stand in front of several services, of which only some describe their deployments.
	described := maps.Clone(byID)
	for _, m := range list.Data {
		if isGoogle(url) {
			m.ID = strings.TrimPrefix(m.ID, "models/")
		}
		if described[m.ID] == nil {
			add(m.ID, nil, m.MaxInput, m.MaxModelLen, m.ContextLength, m.Meta.Ctx)
		}
	}

	out := make([]DiscoveredModel, 0, len(byID))
	for _, m := range byID {
		out = append(out, *m)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

// isGoogle reports whether an address is Gemini's, which needs its own additions to requests.
func isGoogle(url string) bool {
	return strings.HasPrefix(url, "https://generativelanguage.googleapis.com/")
}

// isAnthropic reports whether an address is Anthropic's, whose model list only takes its own kind of key header.
func isAnthropic(url string) bool { return strings.HasPrefix(url, "https://api.anthropic.com/") }

func (c *Client) getJSON(ctx context.Context, url string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	switch {
	case c.main.APIKey == "":
	case isAnthropic(url):
		req.Header.Set("x-api-key", c.main.APIKey)
		req.Header.Set("anthropic-version", "2023-06-01")
	default:
		req.Header.Set("Authorization", "Bearer "+c.main.APIKey)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return connError{err}
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return newAPIError(resp.StatusCode, string(body))
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 16<<20)).Decode(out)
}
