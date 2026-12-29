package config

import (
	"encoding/json"
	"slices"
	"strings"
)

// ApprovalReasonArg is an argument any call may carry: the model's sentence to the person who is asked to allow it.
// It belongs to the request for approval, not to the tool, so it is taken out before rules and tools see the arguments.
const ApprovalReasonArg = "approval_reason"

const approvalReasonDesc = "If this may need approval: one sentence telling the user why"

// TakeApprovalReason splits the model's sentence, on one line, from a call's other arguments.
func TakeApprovalReason(args json.RawMessage) (rest json.RawMessage, reason string) {
	var fields map[string]json.RawMessage
	if json.Unmarshal(args, &fields) != nil {
		return args, ""
	}
	raw, ok := fields[ApprovalReasonArg]
	if !ok {
		return args, ""
	}
	_ = json.Unmarshal(raw, &reason)
	delete(fields, ApprovalReasonArg)
	rest, err := json.Marshal(fields)
	if err != nil {
		return args, ""
	}
	return rest, strings.Join(strings.Fields(reason), " ")
}

// offerApprovalReason adds the argument to the schemas of the tools whose calls commonly need approval.
func offerApprovalReason(tools []wireTool, specs []ToolSpec) {
	for _, t := range tools {
		name := t.Function.Name
		if name != "use_tool" {
			i := slices.IndexFunc(specs, func(s ToolSpec) bool { return s.Name == name })
			if i < 0 || specs[i].ReadOnly || name != "execute" && (coreWireTools[name] || wikiWireTools[name] || sessionWireTools[name] || name == "tool_help") {
				continue
			}
		}
		schema, ok := t.Function.Parameters.(map[string]any)
		if !ok {
			continue
		}
		props, ok := schema["properties"].(map[string]any)
		if !ok {
			props = map[string]any{}
			schema["properties"] = props
		}
		props[ApprovalReasonArg] = map[string]any{"type": "string", "description": approvalReasonDesc}
	}
}
