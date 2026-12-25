package agent

import (
	"bytes"
	"cmp"
	"encoding/json"
	"maps"
	"slices"
	"strings"

	"chaski/internal/config"
	"chaski/internal/store"
)

// reviewText returns what a person reads before allowing a call: the server's description of an MCP tool, and the
// command, path, or arguments. MCP arguments are all listed, one per line, and the subject is empty without any.
func reviewText(spec config.ToolSpec, args json.RawMessage) (description, subject string) {
	if spec.Handler != "mcp" {
		return "", config.CallSubject(args)
	}
	description, _, _ = strings.Cut(strings.TrimSpace(strings.ReplaceAll(spec.Description, "\r\n", "\n")), "\n\n")
	description = strings.Join(strings.Fields(description), " ")
	if short := store.Truncate(description, 300); short != description {
		description = short + "…"
	}

	if len(bytes.TrimSpace(args)) == 0 {
		return description, ""
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(args, &fields) != nil {
		return description, string(args)
	}
	var lines []string
	for _, name := range slices.Sorted(maps.Keys(fields)) {
		value := string(fields[name])
		var s string
		if json.Unmarshal(fields[name], &s) == nil && value != "null" {
			value = cmp.Or(s, `""`)
		}
		// Indented, so that no line of a value can pass for another argument.
		if strings.Contains(value, "\n") {
			value = "\n  " + strings.ReplaceAll(value, "\n", "\n  ")
		} else {
			value = " " + value
		}
		lines = append(lines, name+":"+value)
	}
	return description, strings.Join(lines, "\n")
}
