package config

import (
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"strings"
)

// coreWireTools are always exposed directly on the wire for 1-call latency.
var coreWireTools = map[string]bool{
	"read":     true,
	"edit":     true,
	"write":    true,
	"execute":  true,
	"glob":     true,
	"grep":     true,
	"question": true,
}

var wikiWireTools = map[string]bool{
	"wiki_list":   true,
	"wiki_search": true,
	"wiki_read":   true,
	"wiki_write":  true,
	"wiki_edit":   true,
	"wiki_delete": true,
}

var sessionWireTools = map[string]bool{
	"session_search": true,
	"session_read":   true,
}

var unifiedWikiParams = json.RawMessage(`{"type":"object","required":["action"],"properties":{` +
	`"action":{"type":"string","enum":["list","read","write","edit","delete"],"description":"Operation to perform"},` +
	`"slug":{"type":"string","description":"Page slug (read/write/edit/delete)"},` +
	`"query":{"type":"string","description":"Filter query (list)"},` +
	`"content":{"type":"string","description":"Full page markdown (write)"},` +
	`"old_string":{"type":"string","description":"Exact text to replace (edit)"},` +
	`"new_string":{"type":"string","description":"Replacement text (edit)"}` +
	`}}`)

var unifiedSessionParams = json.RawMessage(`{"type":"object","required":["action"],"properties":{` +
	`"action":{"type":"string","enum":["search","read"],"description":"search past sessions or read a transcript"},` +
	`"query":{"type":"string","description":"Search query (search)"},` +
	`"session_id":{"type":"string","description":"Session UUID or 'current'"},` +
	`"since":{"type":"string","description":"RFC3339 lower bound (search)"},` +
	`"limit":{"type":"integer","description":"Max results (search)"},` +
	`"start_seq":{"type":"integer","description":"First event seq (read)"},` +
	`"end_seq":{"type":"integer","description":"Last event seq (read)"}` +
	`}}`)

var useToolGatewayParams = json.RawMessage(`{"type":"object","properties":{` +
	`"describe":{"type":"array","items":{"type":"string"},"description":"Tool names to inspect for full parameters and plugin skill info"},` +
	`"tool":{"type":"string","description":"Name of the tool to run"},` +
	`"arguments":{"type":"object","description":"Arguments for tool"}` +
	`}}`)

// buildWireTools builds the compact wire tool list sent to the model while RequestHeader.Tools
// retains every full ToolSpec for authorization, execution, and use_tool(describe).
func buildWireTools(specs []ToolSpec) ([]wireTool, error) {
	var (
		direct   []ToolSpec
		wiki     []ToolSpec
		session  []ToolSpec
		deferred []ToolSpec
	)
	for _, s := range specs {
		switch {
		case coreWireTools[s.Name]:
			direct = append(direct, s)
		case wikiWireTools[s.Name]:
			wiki = append(wiki, s)
		case sessionWireTools[s.Name]:
			session = append(session, s)
		case s.Name == "tool_help":
			// Superseded by use_tool(describe) when deferred tools exist; kept direct otherwise.
			deferred = append(deferred, s)
		default:
			deferred = append(deferred, s)
		}
	}

	// Only collapse into gateways when there are enough tools to make it worthwhile;
	// tiny synthetic test toolsets stay direct.
	collapseWiki := len(wiki) >= 2
	if !collapseWiki {
		direct = append(direct, wiki...)
	}
	collapseSession := len(session) >= 2
	if !collapseSession {
		direct = append(direct, session...)
	}
	collapseDeferred := len(deferred) >= 3
	if !collapseDeferred {
		direct = append(direct, deferred...)
	}

	sort.Slice(direct, func(i, j int) bool { return direct[i].Name < direct[j].Name })

	wireTools := make([]wireTool, 0, len(direct)+3)
	for _, s := range direct {
		wt, err := specToWireTool(s)
		if err != nil {
			return nil, err
		}
		wireTools = append(wireTools, wt)
	}
	if collapseWiki {
		var params any
		_ = json.Unmarshal(unifiedWikiParams, &params)
		wireTools = append(wireTools, wireTool{
			Type: "function",
			Function: wireFunction{
				Name:        "wiki",
				Description: "List, read, write, edit, or delete wiki pages (durable memory and user notes).",
				Parameters:  params,
			},
		})
	}
	if collapseSession {
		var params any
		_ = json.Unmarshal(unifiedSessionParams, &params)
		wireTools = append(wireTools, wireTool{
			Type: "function",
			Function: wireFunction{
				Name:        "session",
				Description: "Search past sessions or read a session transcript.",
				Parameters:  params,
			},
		})
	}
	if collapseDeferred {
		var params any
		_ = json.Unmarshal(useToolGatewayParams, &params)
		wireTools = append(wireTools, wireTool{
			Type: "function",
			Function: wireFunction{
				Name:        "use_tool",
				Description: buildUseToolDescription(deferred),
				Parameters:  params,
			},
		})
	}

	offerApprovalReason(wireTools, specs)
	sort.Slice(wireTools, func(i, j int) bool { return wireTools[i].Function.Name < wireTools[j].Function.Name })
	return wireTools, nil
}

func specToWireTool(s ToolSpec) (wireTool, error) {
	var params any
	if err := json.Unmarshal(s.Parameters, &params); err != nil {
		return wireTool{}, err
	}
	paramCut := trimWireSchema(params, MaxWireParamDesc)
	desc, descCut := trimWireText(s.Description, MaxWireToolDesc)
	if descCut || paramCut {
		const hint = " (tool_help)"
		if len([]rune(desc))+len(hint) > MaxWireToolDesc {
			desc, _ = trimWireText(s.Description, MaxWireToolDesc-len(hint))
		}
		desc += hint
	}
	return wireTool{
		Type: "function",
		Function: wireFunction{
			Name:        s.Name,
			Description: desc,
			Parameters:  params,
		},
	}, nil
}

func buildUseToolDescription(deferred []ToolSpec) string {
	var builtins []string
	var mcps []string
	plugins := map[string][]string{}
	for _, s := range deferred {
		if s.Name == "tool_help" {
			continue
		}
		switch {
		case s.Handler == "mcp":
			mcps = append(mcps, s.Name)
		case s.PluginID != "":
			plugins[s.PluginID] = append(plugins[s.PluginID], s.Name)
		default:
			builtins = append(builtins, s.Name)
		}
	}
	slices.Sort(builtins)
	slices.Sort(mcps)

	var sections []string
	if len(builtins) > 0 {
		sections = append(sections, "tools: "+strings.Join(builtins, ", "))
	}
	if len(plugins) > 0 {
		ids := make([]string, 0, len(plugins))
		for id := range plugins {
			ids = append(ids, id)
		}
		slices.Sort(ids)
		var pparts []string
		for _, id := range ids {
			slices.Sort(plugins[id])
			pparts = append(pparts, fmt.Sprintf("%s(%s)", id, strings.Join(plugins[id], ", ")))
		}
		sections = append(sections, "plugins: "+strings.Join(pparts, "; "))
	}
	if len(mcps) > 0 {
		sections = append(sections, "mcp: "+strings.Join(mcps, ", "))
	}
	return "Discover and run extra tools, plugins, and MCP servers. Call with describe:[names] first to get parameters, then run with tool and arguments. Pass the bare tool name (not the plugin name or a plugin.tool prefix). Available — " + strings.Join(sections, " | ")
}
