package tools

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"chaski/internal/config"
)

const UseToolName = "use_tool"

type useToolArgs struct {
	Describe  []string        `json:"describe"`
	Tool      string          `json:"tool"`
	Arguments json.RawMessage `json:"arguments"`
}

func (r *Registry) resolveGateway(specs []config.ToolSpec, name string, args json.RawMessage) (config.ToolSpec, json.RawMessage, bool, error) {
	switch name {
	case "wiki":
		var a struct {
			Action string `json:"action"`
		}
		if err := json.Unmarshal(args, &a); err != nil {
			return config.ToolSpec{}, nil, true, fmt.Errorf("invalid wiki arguments: %w", err)
		}
		target := ""
		switch strings.ToLower(strings.TrimSpace(a.Action)) {
		case "list":
			target = "wiki_list"
		case "read":
			target = "wiki_read"
		case "write":
			target = "wiki_write"
		case "edit":
			target = "wiki_edit"
		case "delete":
			target = "wiki_delete"
		default:
			return config.ToolSpec{}, nil, true, fmt.Errorf("wiki action must be one of: list, read, write, edit, delete")
		}
		i := slices.IndexFunc(specs, func(s config.ToolSpec) bool { return s.Name == target })
		if i < 0 {
			return config.ToolSpec{}, nil, true, fmt.Errorf("tool %q is not enabled in this session", target)
		}
		return specs[i], args, true, nil

	case "session":
		var a struct {
			Action string `json:"action"`
		}
		if err := json.Unmarshal(args, &a); err != nil {
			return config.ToolSpec{}, nil, true, fmt.Errorf("invalid session arguments: %w", err)
		}
		target := ""
		switch strings.ToLower(strings.TrimSpace(a.Action)) {
		case "search":
			target = "session_search"
		case "read":
			target = "session_read"
		default:
			return config.ToolSpec{}, nil, true, fmt.Errorf("session action must be 'search' or 'read'")
		}
		i := slices.IndexFunc(specs, func(s config.ToolSpec) bool { return s.Name == target })
		if i < 0 {
			return config.ToolSpec{}, nil, true, fmt.Errorf("tool %q is not enabled in this session", target)
		}
		return specs[i], args, true, nil

	case UseToolName:
		var a useToolArgs
		if len(args) > 0 {
			if err := json.Unmarshal(args, &a); err != nil {
				return config.ToolSpec{}, nil, true, fmt.Errorf("invalid use_tool arguments: %w", err)
			}
		}
		target := strings.TrimSpace(a.Tool)
		if target == "" {
			if len(a.Arguments) > 0 && string(a.Arguments) != "null" && string(a.Arguments) != "{}" {
				return config.ToolSpec{}, nil, true, fmt.Errorf("pass the tool name in \"tool\"")
			}
			return config.ToolSpec{Name: UseToolName, Handler: "builtin", ReadOnly: true}, args, true, nil
		}
		if len(a.Describe) > 0 {
			return config.ToolSpec{}, nil, true, fmt.Errorf("pass either describe or tool, not both")
		}
		i := slices.IndexFunc(specs, func(s config.ToolSpec) bool { return s.Name == target })
		if i < 0 {
			return config.ToolSpec{}, nil, true, fmt.Errorf("tool %q is not enabled in this session", target)
		}
		innerArgs := a.Arguments
		if len(innerArgs) == 0 || string(innerArgs) == "null" {
			innerArgs = json.RawMessage(`{}`)
		}
		if specs[i].Handler == "mcp" && r.ResolveMCP != nil {
			resolved, unwrapped, err := r.ResolveMCP(specs[i], innerArgs)
			return resolved, unwrapped, true, err
		}
		return specs[i], innerArgs, true, nil
	}
	return config.ToolSpec{}, nil, false, nil
}
