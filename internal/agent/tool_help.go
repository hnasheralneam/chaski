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
