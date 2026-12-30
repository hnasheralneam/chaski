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
	"strconv"
	"strings"
	"sync"
)

type cachedSnapshot struct {
	stamp  string
	header *RequestHeader
}

var (
	snapCacheMu sync.Mutex
	snapCache   = map[string]cachedSnapshot{}
)

func snapshotStamp(promptPath string, toolsDir string) (string, []os.DirEntry, error) {
	pinfo, err := os.Stat(promptPath)
	if err != nil {
		return "", nil, fmt.Errorf("read system_prompt.md: %w", err)
	}
	entries, err := os.ReadDir(toolsDir)
	if err != nil {
		return "", nil, fmt.Errorf("read tools dir: %w", err)
	}
	var b strings.Builder
	b.WriteString(strconv.FormatInt(pinfo.ModTime().UnixNano(), 10))
	b.WriteByte(':')
	b.WriteString(strconv.FormatInt(pinfo.Size(), 10))
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		info, err := e.Info()
		if err != nil {
			return "", nil, fmt.Errorf("stat tool %s: %w", e.Name(), err)
		}
		b.WriteByte('|')
		b.WriteString(e.Name())
		b.WriteByte(':')
		b.WriteString(strconv.FormatInt(info.ModTime().UnixNano(), 10))
		b.WriteByte(':')
		b.WriteString(strconv.FormatInt(info.Size(), 10))
	}
	return b.String(), entries, nil
}

type ToolSpec struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Parameters  json.RawMessage `json:"parameters"`
	Handler     string          `json:"handler"`
	Command     []string        `json:"command,omitempty"`
	URL         string          `json:"url,omitempty"`
	TimeoutSec  int             `json:"timeout_sec,omitempty"`
	// ReadOnly is set for MCP and plugin tools whose server or author says they change nothing.
	ReadOnly bool `json:"read_only,omitempty"`
	// UIOnly marks a plugin action callable from its UI but hidden from the model.
	UIOnly bool `json:"ui_only,omitempty"`
	// Writes names the argument that holds the path of the file an exec tool writes, so the change can be undone.
	Writes string `json:"writes,omitempty"`
	// Shows names the argument that holds the path of the file an exec tool brings into view beside the chat.
	Shows string `json:"shows,omitempty"`
	// Panel marks a plugin tool that opens the plugin's page beside the chat, which then gets the call's arguments.
	Panel bool `json:"panel,omitempty"`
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
	promptPath := filepath.Join(configDir, "system_prompt.md")
	toolsDir := filepath.Join(configDir, "tools")
	stamp, entries, err := snapshotStamp(promptPath, toolsDir)
	if err != nil {
		return nil, err
	}
	snapCacheMu.Lock()
	if cached, ok := snapCache[configDir]; ok && cached.stamp == stamp {
		h := cached.header
		snapCacheMu.Unlock()
		return h.copy(), nil
	}
	snapCacheMu.Unlock()

	promptBytes, err := os.ReadFile(promptPath)
	if err != nil {
		return nil, fmt.Errorf("read system_prompt.md: %w", err)
	}
	systemPrompt := strings.TrimSpace(string(promptBytes))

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

		// Existing installations may have an execute schema from before desktop support.
		if spec.Name == "execute" && spec.Handler == "builtin" {
			var schema map[string]any
			if json.Unmarshal(spec.Parameters, &schema) == nil {
				if props, ok := schema["properties"].(map[string]any); ok && props["machine"] == nil {
					props["machine"] = map[string]string{"type": "string", "description": "Granted desktop ID. Omit for instance."}
					spec.Parameters, _ = json.Marshal(schema)
				}
			}
		}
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

	header, err := newHeader(systemPrompt, specs)
	if err != nil {
		return nil, err
	}
	snapCacheMu.Lock()
	snapCache[configDir] = cachedSnapshot{stamp: stamp, header: header.copy()}
	snapCacheMu.Unlock()
	return header, nil
}

// copy returns a header that shares no mutable bytes with h, so a caller cannot change a cached one.
func (h *RequestHeader) copy() *RequestHeader {
	tools := make([]ToolSpec, len(h.Tools))
	for i, t := range h.Tools {
		t.Parameters = bytes.Clone(t.Parameters)
		t.Command = slices.Clone(t.Command)
		tools[i] = t
	}
	return &RequestHeader{
		SystemPrompt: h.SystemPrompt,
		Tools:        tools,
		ToolsJSON:    bytes.Clone(h.ToolsJSON),
		HeaderHash:   h.HeaderHash,
	}
}

// Wire description caps keep tool schemas compact in the prompt; full text stays on ToolSpec for tool_help.
const (
	MaxWireToolDesc  = 140
	MaxWireParamDesc = 60
)

func trimWireText(s string, maxChars int) (string, bool) {
	s = strings.Join(strings.Fields(s), " ")
	runes := []rune(s)
	if len(runes) <= maxChars {
		return s, false
	}
	cut := maxChars - 1
	for cut > maxChars/2 && runes[cut] != ' ' {
		cut--
	}
	if runes[cut] != ' ' {
		cut = maxChars - 1
	}
	return strings.TrimRight(string(runes[:cut]), " .,;:") + "…", true
}

func trimWireSchema(v any, maxChars int) bool {
	trimmed := false
	switch node := v.(type) {
	case map[string]any:
		if desc, ok := node["description"].(string); ok {
			if short, cut := trimWireText(desc, maxChars); cut {
				node["description"] = short
				trimmed = true
			} else if short != desc {
				node["description"] = short
			}
		}
		for _, child := range node {
			if trimWireSchema(child, maxChars) {
				trimmed = true
			}
		}
	case []any:
		for _, child := range node {
			if trimWireSchema(child, maxChars) {
				trimmed = true
			}
		}
	}
	return trimmed
}

func newHeader(systemPrompt string, specs []ToolSpec) (*RequestHeader, error) {
	wireTools, err := buildWireTools(specs)
	if err != nil {
		return nil, err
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
