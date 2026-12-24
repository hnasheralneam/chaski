package config

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
)

type ToolSpec struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Parameters  json.RawMessage `json:"parameters"`
	Handler     string          `json:"handler"`
	Command     []string        `json:"command,omitempty"`
	URL         string          `json:"url,omitempty"`
	TimeoutSec  int             `json:"timeout_sec,omitempty"`
	// ReadOnly is set for MCP tools whose server says they change nothing.
	ReadOnly bool `json:"read_only,omitempty"`
	// UIOnly marks a plugin action callable from its UI but hidden from the model.
	UIOnly bool `json:"ui_only,omitempty"`
	// PluginID and BaseDir are set for tools loaded from a plugin directory.
	PluginID string `json:"plugin_id,omitempty"`
	BaseDir  string `json:"base_dir,omitempty"`
}

type RequestHeader struct {
	SystemPrompt string          `json:"system_prompt"`
	Tools        []ToolSpec      `json:"tools"`
	ToolsJSON    json.RawMessage `json:"tools_json"`
	HeaderHash   string          `json:"header_hash"`
}

type wireTool struct {
	Type     string       `json:"type"`
	Function wireFunction `json:"function"`
}

type wireFunction struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Parameters  any    `json:"parameters"`
}

// CanonicalJSON marshals v with deterministically sorted object keys and unescaped HTML.
func CanonicalJSON(v any) ([]byte, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	var generic any
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(&generic); err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(generic); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(buf.Bytes(), []byte("\n")), nil
}

// LoadSnapshot reads system_prompt.md and config/tools/*.json into a frozen KV-cache header.
func LoadSnapshot(configDir string) (*RequestHeader, error) {
	promptBytes, err := os.ReadFile(filepath.Join(configDir, "system_prompt.md"))
	if err != nil {
		return nil, fmt.Errorf("read system_prompt.md: %w", err)
	}
	systemPrompt := strings.TrimSpace(string(promptBytes))

	toolsDir := filepath.Join(configDir, "tools")
	entries, err := os.ReadDir(toolsDir)
	if err != nil {
		return nil, fmt.Errorf("read tools dir: %w", err)
	}

	var specs []ToolSpec
	seen := make(map[string]struct{})
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		path := filepath.Join(toolsDir, e.Name())
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("read tool %s: %w", e.Name(), err)
		}
		var spec ToolSpec
		if err := json.Unmarshal(data, &spec); err != nil {
			return nil, fmt.Errorf("parse tool %s: %w", e.Name(), err)
		}
		// Only the plugin loader sets these; a file must not claim another plugin's secrets.
		spec.PluginID, spec.BaseDir, spec.UIOnly = "", "", false
		if err := ValidateToolSpec(&spec); err != nil {
			return nil, fmt.Errorf("invalid tool %s: %w", e.Name(), err)
		}
		if _, dup := seen[spec.Name]; dup {
			return nil, fmt.Errorf("duplicate tool name %q", spec.Name)
		}
		seen[spec.Name] = struct{}{}

		canonParams, err := CanonicalJSON(spec.Parameters)
		if err != nil {
			return nil, fmt.Errorf("canonicalize params for %s: %w", spec.Name, err)
		}
		spec.Parameters = canonParams
		specs = append(specs, spec)
	}

	sort.Slice(specs, func(i, j int) bool {
		return specs[i].Name < specs[j].Name
	})

	return newHeader(systemPrompt, specs)
}

func newHeader(systemPrompt string, specs []ToolSpec) (*RequestHeader, error) {
	wireTools := make([]wireTool, len(specs))
	for i, s := range specs {
		var params any
		if err := json.Unmarshal(s.Parameters, &params); err != nil {
			return nil, err
		}
		wireTools[i] = wireTool{
			Type: "function",
			Function: wireFunction{
				Name:        s.Name,
				Description: s.Description,
				Parameters:  params,
			},
		}
	}

	toolsJSON, err := CanonicalJSON(wireTools)
	if err != nil {
		return nil, fmt.Errorf("marshal wire tools: %w", err)
	}

	h := sha256.New()
	h.Write([]byte(systemPrompt))
	h.Write([]byte{0})
	h.Write(toolsJSON)

	return &RequestHeader{
		SystemPrompt: systemPrompt,
		Tools:        specs,
		ToolsJSON:    toolsJSON,
		HeaderHash:   hex.EncodeToString(h.Sum(nil)),
	}, nil
}

// StripTools returns a derived RequestHeader excluding the named tools (e.g. for subagents).
func (h *RequestHeader) StripTools(exclude ...string) (*RequestHeader, error) {
	skip := make(map[string]struct{}, len(exclude))
	for _, name := range exclude {
		skip[name] = struct{}{}
	}
	var filtered []ToolSpec
	for _, t := range h.Tools {
		if _, drop := skip[t.Name]; !drop {
			filtered = append(filtered, t)
		}
	}
	return newHeader(h.SystemPrompt, filtered)
}

// WithTools returns a derived RequestHeader with more tools, in canonical order. Names already present win.
func (h *RequestHeader) WithTools(extra []ToolSpec) (*RequestHeader, error) {
	specs := slices.Clone(h.Tools)
	for _, t := range extra {
		if !slices.ContainsFunc(specs, func(s ToolSpec) bool { return s.Name == t.Name }) {
			specs = append(specs, t)
		}
	}
	sort.Slice(specs, func(i, j int) bool { return specs[i].Name < specs[j].Name })
	return newHeader(h.SystemPrompt, specs)
}

// ValidateToolSpec checks that a tool schema has required fields and a supported handler.
func ValidateToolSpec(s *ToolSpec) error {
	if s.Name == "" {
		return fmt.Errorf("missing name")
	}
	if s.Description == "" {
		return fmt.Errorf("missing description")
	}
	if len(s.Parameters) == 0 {
		s.Parameters = json.RawMessage(`{"type":"object","properties":{}}`)
	}
	switch s.Handler {
	case "builtin":
		return nil
	case "exec":
		if len(s.Command) == 0 {
			return fmt.Errorf("exec handler requires command")
		}
		return nil
	case "http":
		if s.URL == "" {
			return fmt.Errorf("http handler requires url")
		}
		return nil
	default:
		return fmt.Errorf("unsupported handler %q", s.Handler)
	}
}
