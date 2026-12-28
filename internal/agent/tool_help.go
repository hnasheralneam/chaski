package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"chaski/internal/tools"
)

const toolHelpTool = "tool_help"

type toolHelpArgs struct {
	Name string `json:"name"`
}

// runToolHelp returns the full untrimmed description and JSON schema for a tool in the current session.
func (m *Manager) runToolHelp(ctx context.Context, ec tools.ExecContext, args toolHelpArgs) (tools.Output, error) {
	name := strings.TrimSpace(args.Name)
	if name == "" {
		return tools.Output{}, fmt.Errorf("name is required")
	}
	sess, err := m.store.GetSession(ctx, ec.SessionID)
	if err != nil {
		return tools.Output{}, err
	}
	if sess.RequestHeader == nil {
		return tools.Output{}, fmt.Errorf("session has no tool definitions")
	}
	var available []string
	for _, t := range sess.RequestHeader.Tools {
		available = append(available, t.Name)
		if t.Name != name {
			continue
		}
		var pretty bytes.Buffer
		if err := json.Indent(&pretty, t.Parameters, "", "  "); err != nil {
			pretty.Write(t.Parameters)
		}
		return tools.Output{
			Text: fmt.Sprintf("Tool: %s\nDescription: %s\nParameters:\n%s", t.Name, t.Description, pretty.String()),
		}, nil
	}
	return tools.Output{}, fmt.Errorf("unknown tool %q (available: %s)", name, strings.Join(available, ", "))
}

type useToolDescribeArgs struct {
	Describe []string `json:"describe"`
}

// runUseTool handles discovery calls to use_tool (when no "tool" to execute was passed).
func (m *Manager) runUseTool(ctx context.Context, ec tools.ExecContext, args useToolDescribeArgs) (tools.Output, error) {
	sess, err := m.store.GetSession(ctx, ec.SessionID)
	if err != nil {
		return tools.Output{}, err
	}
	if sess.RequestHeader == nil {
		return tools.Output{}, fmt.Errorf("session has no tool definitions")
	}
	byName := make(map[string]int, len(sess.RequestHeader.Tools))
	byPlugin := make(map[string][]int)
	for i, t := range sess.RequestHeader.Tools {
		byName[t.Name] = i
		if t.PluginID != "" {
			byPlugin[t.PluginID] = append(byPlugin[t.PluginID], i)
		}
	}

	var b strings.Builder
	if len(args.Describe) == 0 {
		for _, t := range sess.RequestHeader.Tools {
			if t.Name == toolHelpTool {
				continue
			}
			fmt.Fprintf(&b, "- %s: %s\n", t.Name, t.Description)
		}
		return tools.Output{Text: strings.TrimSpace(b.String())}, nil
	}

	seenTools := map[string]bool{}
	seenPlugins := map[string]bool{}
	writeSpec := func(idx int) {
		t := sess.RequestHeader.Tools[idx]
		if seenTools[t.Name] {
			return
		}
		seenTools[t.Name] = true
		var pretty bytes.Buffer
		if err := json.Indent(&pretty, t.Parameters, "", "  "); err != nil {
			pretty.Write(t.Parameters)
		}
		fmt.Fprintf(&b, "Tool: %s\nDescription: %s\nParameters:\n%s\n", t.Name, t.Description, pretty.String())
		if t.PluginID != "" && m.cfg.PluginInfo != nil && !seenPlugins[t.PluginID] {
			seenPlugins[t.PluginID] = true
			desc, skillPath := m.cfg.PluginInfo(t.PluginID)
			if desc != "" {
				fmt.Fprintf(&b, "Plugin %s: %s\n", t.PluginID, desc)
			}
			if skillPath != "" {
				fmt.Fprintf(&b, "Plugin skill guide: %s (read if needed for workflows)\n", skillPath)
			}
		}
		b.WriteByte('\n')
	}

	for _, raw := range args.Describe {
		name := strings.TrimSpace(raw)
		if name == "" {
			continue
		}
		if idx, ok := byName[name]; ok {
			writeSpec(idx)
			continue
		}
		if idxs, ok := byPlugin[name]; ok {
			for _, idx := range idxs {
				writeSpec(idx)
			}
			continue
		}
		// Handle models copying "plugin(tool)" or "mcp__server:tool" notation.
		if prefix, _, cut := strings.Cut(name, "("); cut {
			prefix = strings.TrimSpace(prefix)
			if idxs, ok := byPlugin[prefix]; ok {
				for _, idx := range idxs {
					writeSpec(idx)
				}
				continue
			}
		}
		if prefix, _, cut := strings.Cut(name, ":"); cut {
			prefix = strings.TrimSpace(prefix)
			if idx, ok := byName[prefix]; ok {
				writeSpec(idx)
				continue
			}
		}
		fmt.Fprintf(&b, "Unknown tool %q.\n\n", name)
	}
	return tools.Output{Text: strings.TrimSpace(b.String())}, nil
}
