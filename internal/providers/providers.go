// Package providers reads the public list of model services at models.dev.
package providers

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"chaski/internal/llm"
)

const (
	// Source is the public list, which is open source and needs no key.
	Source = "https://models.dev/api.json"

	keepFor     = 24 * time.Hour
	maxListSize = 64 << 20
)

// Provider is a service Chaski can talk to once it has a key.
type Provider struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// BaseURL may hold ${NAME} parts, which the user has to fill in.
	BaseURL string `json:"base_url"`
	// Doc is the service's own page about its models.
	Doc string `json:"doc,omitempty"`
	// KeyName is what the service calls its key, such as OPENAI_API_KEY.
	KeyName string `json:"key_name,omitempty"`
	Popular bool   `json:"popular"`

	models map[string]model
}

type model struct {
	context int
	vision  bool
	audio   bool
	tools   bool
}

// known are the services listed first, and those whose OpenAI-compatible address the public list leaves out.
var known = []struct {
	id, name, baseURL string
	popular           bool
}{
	{"openai", "OpenAI", "https://api.openai.com/v1", true},
	{"anthropic", "Anthropic", "https://api.anthropic.com/v1", true},
	{"google", "Google Gemini", "https://generativelanguage.googleapis.com/v1beta/openai", true},
	{"openrouter", "OpenRouter", "https://openrouter.ai/api/v1", true},
	{"deepseek", "DeepSeek", "https://api.deepseek.com", true},
	{"groq", "Groq", "https://api.groq.com/openai/v1", true},
	{"mistral", "Mistral", "https://api.mistral.ai/v1", true},
	{"xai", "xAI", "https://api.x.ai/v1", true},
	{"togetherai", "Together AI", "https://api.together.xyz/v1", true},
	{"cerebras", "Cerebras", "https://api.cerebras.ai/v1", true},
	{"deepinfra", "Deep Infra", "https://api.deepinfra.com/v1/openai", false},
	{"cohere", "Cohere", "https://api.cohere.ai/compatibility/v1", false},
	{"perplexity", "Perplexity", "https://api.perplexity.ai", false},
	{"vercel", "Vercel AI Gateway", "https://ai-gateway.vercel.sh/v1", false},
	{"venice", "Venice AI", "https://api.venice.ai/api/v1", false},
	{"aihubmix", "AIHubMix", "https://aihubmix.com/v1", false},
	{"minimax", "MiniMax", "https://api.minimax.io/v1", false},
	{"minimax-coding-plan", "MiniMax Token Plan", "https://api.minimax.io/v1", false},
	{"minimax-cn", "MiniMax (China)", "https://api.minimaxi.com/v1", false},
	{"minimax-cn-coding-plan", "MiniMax Token Plan (China)", "https://api.minimaxi.com/v1", false},
}

// List holds the providers for a day, so that opening a dialog does not download them each time.
type List struct {
	URL string // instead of Source, for tests

	mu       sync.Mutex
	fetched  time.Time
	all      []Provider
	fetching chan struct{}
	lastErr  error
}

var httpClient = &http.Client{Timeout: 30 * time.Second}

// All returns the providers, well-known ones first. When the public list cannot be read, it returns the few Chaski
// knows by itself together with the error.
func (l *List) All(ctx context.Context) ([]Provider, error) {
	l.mu.Lock()
	if l.all != nil && time.Since(l.fetched) < keepFor {
		all := l.all
		l.mu.Unlock()
		return all, nil
	}
	if wait := l.fetching; wait != nil {
		l.mu.Unlock()
		select {
		case <-wait:
			l.mu.Lock()
			all, err := l.all, l.lastErr
			l.mu.Unlock()
			if all != nil && err == nil {
				return all, nil
			}
			if all != nil {
				return all, err
			}
			return builtIn(), err
		case <-ctx.Done():
			return builtIn(), ctx.Err()
		}
	}
	done := make(chan struct{})
	l.fetching = done
	url := cmp.Or(l.URL, Source)
	l.mu.Unlock()

	// Fetch with a bounded independent context so one caller canceling doesn't fail coalesced waiters.
	fetchCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	all, err := fetch(fetchCtx, url)
	cancel()

	l.mu.Lock()
	l.fetching = nil
	if err != nil {
		l.lastErr = fmt.Errorf("read the public provider list: %w", err)
		cached := l.all
		outErr := l.lastErr
		l.mu.Unlock()
		close(done)
		if cached != nil {
			return cached, outErr
		}
		return builtIn(), outErr
	}
	l.all, l.fetched, l.lastErr = all, time.Now(), nil
	l.mu.Unlock()
	close(done)
	return all, nil
}

func builtIn() []Provider {
	var out []Provider
	for _, k := range known {
		out = append(out, Provider{ID: k.id, Name: k.name, BaseURL: k.baseURL, Popular: k.popular})
	}
	return out
}

func fetch(ctx context.Context, url string) ([]Provider, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("the server answered %s", resp.Status)
	}
	var listed map[string]struct {
		Name   string   `json:"name"`
		NPM    string   `json:"npm"`
		API    string   `json:"api"`
		Doc    string   `json:"doc"`
		Env    []string `json:"env"`
		Models map[string]struct {
			ToolCall   bool `json:"tool_call"`
			Modalities struct {
				Input []string `json:"input"`
			} `json:"modalities"`
			Limit struct {
				Context float64 `json:"context"`
				Input   float64 `json:"input"`
			} `json:"limit"`
		} `json:"models"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxListSize)).Decode(&listed); err != nil {
		return nil, err
	}

	order := map[string]int{}
	for i, k := range known {
		order[k.id] = i
	}
	var out []Provider
	for id, p := range listed {
		e := Provider{ID: id, Name: cmp.Or(p.Name, id), BaseURL: strings.TrimRight(p.API, "/"), models: map[string]model{}}
		if i, ok := order[id]; ok {
			e.BaseURL, e.Popular = known[i].baseURL, known[i].popular
		} else if p.API == "" || p.NPM != "@ai-sdk/openai-compatible" && p.NPM != "@ai-sdk/openai" || id == "perplexity-agent" {
			continue // it does not offer chat completions
		}
		if strings.HasPrefix(p.Doc, "https://") {
			e.Doc = p.Doc
		}
		for _, name := range p.Env {
			if strings.Contains(name, "KEY") || strings.Contains(name, "TOKEN") {
				e.KeyName = name
				break
			}
		}
		for name, m := range p.Models {
			e.models[name] = model{context: int(cmp.Or(m.Limit.Input, m.Limit.Context)), vision: slices.Contains(m.Modalities.Input, "image"), audio: slices.Contains(m.Modalities.Input, "audio"), tools: m.ToolCall}
		}
		out = append(out, e)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("the list is empty")
	}
	slices.SortFunc(out, func(a, b Provider) int {
		if a.Popular != b.Popular {
			if a.Popular {
				return -1
			}
			return 1
		}
		if a.Popular {
			return cmp.Compare(order[a.ID], order[b.ID])
		}
		return cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	return out, nil
}

// Models completes what an endpoint of a provider reports with what the list knows, and leaves out models that cannot
// call tools. When the endpoint reported nothing, the list's own models are returned.
func (l *List) Models(ctx context.Context, provider string, reported []llm.DiscoveredModel) []llm.DiscoveredModel {
	if provider == "" {
		return reported
	}
	all, _ := l.All(ctx) // without the list, the reported models have to do
	i := slices.IndexFunc(all, func(p Provider) bool { return p.ID == provider })
	if i < 0 || len(all[i].models) == 0 {
		return reported
	}
	models := all[i].models
	if len(reported) == 0 {
		for name := range models {
			reported = append(reported, llm.DiscoveredModel{ID: name})
		}
		slices.SortFunc(reported, func(a, b llm.DiscoveredModel) int { return cmp.Compare(a.ID, b.ID) })
	}
	out := []llm.DiscoveredModel{}
	for _, m := range reported {
		if about, ok := models[m.ID]; ok {
			if !about.tools {
				continue
			}
			if m.SupportsVision == nil {
				m.SupportsVision = &about.vision
			}
			if m.SupportsAudio == nil {
				m.SupportsAudio = &about.audio
			}
			if m.ContextWindow == 0 {
				m.ListedContext = about.context
			}
		}
		out = append(out, m)
	}
	return out
}
