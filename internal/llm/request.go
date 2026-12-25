package llm

import (
	"encoding/json"
	"fmt"
	"slices"

	"chaski/internal/config"
	"chaski/internal/store"
)

// BuildRequest returns the exact request body for req; identical inputs give identical bytes.
func BuildRequest(req ChatRequest, images ImageLoader) ([]byte, error) {
	msgs := make([]store.WireMessage, 0, len(req.Messages)+1)
	if req.SystemPrompt != "" {
		msgs = append(msgs, store.WireMessage{Role: "system", Content: req.SystemPrompt})
	}
	if req.TextOnly {
		images = nil
	}
	for _, m := range req.Messages {
		for _, img := range m.Images {
			url, err := "", error(nil)
			if images != nil {
				url, err = images(img)
			}
			if err != nil || url == "" {
				m.Content += fmt.Sprintf("\n[Image %s is not shown: this model cannot see it.]", img.Name)
				continue
			}
			m.ImageURLs = append(m.ImageURLs, url)
		}
		if !req.keepExtra {
			m.ToolCalls = slices.Clone(m.ToolCalls)
			for i := range m.ToolCalls {
				m.ToolCalls[i].ExtraContent = nil
			}
		}
		msgs = append(msgs, m)
	}

	payload := map[string]any{
		"model":          req.Model,
		"messages":       msgs,
		"stream":         true,
		"stream_options": map[string]any{"include_usage": true},
	}
	if req.Effort != "" {
		payload["reasoning_effort"] = req.Effort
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
