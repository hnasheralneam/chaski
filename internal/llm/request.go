package llm

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"

	"chaski/internal/store"
)

type wireStreamOptions struct {
	IncludeUsage bool `json:"include_usage"`
}

type wireRequest struct {
	Messages        []store.WireMessage `json:"messages"`
	Model           string              `json:"model"`
	MaxTokens       int                 `json:"max_tokens,omitempty"`
	ReasoningEffort string              `json:"reasoning_effort,omitempty"`
	Stream          bool                `json:"stream"`
	StreamOptions   *wireStreamOptions  `json:"stream_options,omitempty"`
	Tools           json.RawMessage     `json:"tools,omitempty"`
}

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

	payload := wireRequest{
		Messages:        msgs,
		Model:           req.Model,
		ReasoningEffort: req.Effort,
		Stream:          true,
		StreamOptions:   &wireStreamOptions{IncludeUsage: true},
	}
	if tools := bytes.TrimSpace(req.ToolsJSON); len(tools) > 0 && !bytes.Equal(tools, []byte("[]")) && !bytes.Equal(tools, []byte("null")) {
		payload.Tools = tools
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(payload); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(buf.Bytes(), []byte("\n")), nil
}
