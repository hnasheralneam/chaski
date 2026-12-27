package tools

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// maxWebResponse caps what a search or scrape answer may carry; anything larger is an error from the service.
const maxWebResponse = 8 << 20

func runWebSearch(ctx context.Context, baseURL, query string, limit int) (string, error) {
	if baseURL == "" {
		return "", fmt.Errorf("searxng_url is not configured")
	}
	if limit <= 0 {
		limit = 5
	}
	endpoint := fmt.Sprintf("%s/search?format=json&q=%s", strings.TrimRight(baseURL, "/"), url.QueryEscape(query))
	reqCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, endpoint, nil)
	if err != nil {
		return "", err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		return "", fmt.Errorf("searxng status %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}

	var parsed struct {
		Results []struct {
			Title   string `json:"title"`
			URL     string `json:"url"`
			Content string `json:"content"`
		} `json:"results"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxWebResponse)).Decode(&parsed); err != nil {
		return "", err
	}
	if len(parsed.Results) > limit {
		parsed.Results = parsed.Results[:limit]
	}
	var b strings.Builder
	for i, r := range parsed.Results {
		fmt.Fprintf(&b, "%d. %s\n   %s\n   %s\n", i+1, r.Title, r.URL, strings.TrimSpace(r.Content))
	}
	if b.Len() == 0 {
		return "(no results)", nil
	}
	return b.String(), nil
}

func runWebRead(ctx context.Context, baseURL, apiKey, targetURL string) (string, error) {
	if baseURL == "" {
		return "", fmt.Errorf("firecrawl_url is not configured")
	}
	endpoint := strings.TrimRight(baseURL, "/") + "/v2/scrape"
	reqCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	payload, _ := json.Marshal(map[string]any{
		"url":     targetURL,
		"formats": []string{"markdown"},
	})
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	if apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+apiKey)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		return "", fmt.Errorf("firecrawl status %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}

	var parsed struct {
		Data struct {
			Markdown string `json:"markdown"`
		} `json:"data"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxWebResponse)).Decode(&parsed); err != nil {
		return "", err
	}
	return parsed.Data.Markdown, nil
}
