package llm

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sort"
)

// DiscoveredModel describes a model returned directly by the gateway endpoint.
type DiscoveredModel struct {
	ID             string `json:"id"`
	ContextWindow  int    `json:"context_window"`
	SupportsVision *bool  `json:"supports_vision,omitempty"`
}

// ContextLimits returns the context size of each model the gateway serves. A model with several deployments gets
// the smallest of theirs, since a request can land on any of them.
func (c *Client) ContextLimits(ctx context.Context) (map[string]int, error) {
	models, err := c.DiscoverModels(ctx)
	if err != nil {
		return nil, err
	}
	limits := make(map[string]int, len(models))
	for _, m := range models {
		if m.ContextWindow > 0 {
			limits[m.ID] = m.ContextWindow
		}
	}
	return limits, nil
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
	if err := c.getJSON(ctx, "/model/info", &info); err == nil {
		for _, m := range info.Data {
			add(m.Name, m.Info.SupportsVision, m.Info.MaxInput, m.Info.Max)
		}
	}
	if len(byID) == 0 {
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
		if err := c.getJSON(ctx, "/v1/models", &list); err != nil {
			return nil, err
		}
		for _, m := range list.Data {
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

func (c *Client) getJSON(ctx context.Context, path string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+path, nil)
	if err != nil {
		return err
	}
	if c.apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+c.apiKey)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("model gateway returned %d for %s", resp.StatusCode, path)
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 16<<20)).Decode(out)
}
