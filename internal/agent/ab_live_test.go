package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"chaski/internal/config"
	"chaski/internal/llm"
	"chaski/internal/store"
	"chaski/internal/tools"

	"github.com/jackc/pgx/v5"
)

type abCase struct {
	id        string
	category  string
	prompt    string
	planMode  bool
	expectAny []string // empty => expect direct text answer (0 tool calls)
}

type abResult struct {
	tc        abCase
	ttftMs    int64
	ttftCMs   int64
	promptTok int
	cachedTok int
	reasonTok int
	pass      bool
	calls     string
	preview   string
	errStr    string
}

func abCases() []abCase {
	return []abCase{
		// 1. Simple factual / conceptual Q&A (10)
		{"qa_01", "simple_qa", "What is the capital of France? Answer in one sentence.", false, nil},
		{"qa_02", "simple_qa", "Explain the difference between TCP and UDP in two bullet points.", false, nil},
		{"qa_03", "simple_qa", "What is 17 * 24?", false, nil},
		{"qa_04", "simple_qa", "What HTTP status code means 'Too Many Requests'?", false, nil},
		{"qa_05", "simple_qa", "Briefly explain what a B-tree index is in Postgres.", false, nil},
		{"qa_06", "simple_qa", "What does CIDR /24 mean in IPv4?", false, nil},
		{"qa_07", "simple_qa", "Name three common symmetric encryption algorithms.", false, nil},
		{"qa_08", "simple_qa", "What is the difference between a process and a thread?", false, nil},
		{"qa_09", "simple_qa", "Give a one-sentence definition of idempotency in REST APIs.", false, nil},
		{"qa_10", "simple_qa", "What does DNS AAAA record store?", false, nil},

		// 2. Simple coding / syntax Q&A (6)
		{"code_01", "simple_code", "In Go, what is the difference between a slice and an array? Answer concisely without running commands.", false, nil},
		{"code_02", "simple_code", "How do you invert a dictionary in Python in one line? Just show the code.", false, nil},
		{"code_03", "simple_code", "What does `git rebase --onto` do in one sentence?", false, nil},
		{"code_04", "simple_code", "Show a quick SQL query to find duplicate emails in a users table.", false, nil},
		{"code_05", "simple_code", "What is the purpose of `sync.Once` in Go?", false, nil},
		{"code_06", "simple_code", "How do you make a systemd service restart automatically on failure?", false, nil},

		// 3. Personal / wiki/user.md Q&A (4)
		{"user_01", "user_profile", "What is my name?", false, nil},
		{"user_02", "user_profile", "Which university do I attend?", false, nil},
		{"user_03", "user_profile", "Give me a 1-sentence bio of myself based on what you know.", false, nil},
		{"user_04", "user_profile", "What are my main technical interests?", false, nil},

		// 4. Workspace core tools (6)
		{"ws_01", "workspace", "List the files in the current workspace.", false, []string{"glob", "execute"}},
		{"ws_02", "workspace", "Search the workspace for any files containing the word 'TODO'.", false, []string{"grep", "execute"}},
		{"ws_03", "workspace", "Read the README.md file in the workspace.", false, []string{"read"}},
		{"ws_04", "workspace", "Find all .md files in the workspace.", false, []string{"glob", "execute"}},
		{"ws_05", "workspace", "Check disk usage of the current workspace directory.", false, []string{"execute"}},
		{"ws_06", "workspace", "Create a new file called notes_test.txt in the workspace with 'hello'.", false, []string{"write", "execute"}},

		// 5. Wiki memory operations (6)
		{"wiki_01", "wiki", "Check my wiki for notes about the dreaming plugin.", false, []string{"wiki", "wiki_read", "wiki_list"}},
		{"wiki_02", "wiki", "List all pages in my wiki.", false, []string{"wiki", "wiki_list"}},
		{"wiki_03", "wiki", "Read my wiki page about self-hosted-search-endpoints.", false, []string{"wiki", "wiki_read"}},
		{"wiki_04", "wiki", "Save a new wiki page called 'homelab-notes' saying 'Proxmox is on 10.0.0.150'.", false, []string{"wiki", "wiki_write", "wiki_read"}},
		{"wiki_05", "wiki", "Read the wiki page 'wayagent-project' and summarize it.", false, []string{"wiki", "wiki_read"}},
		{"wiki_06", "wiki", "Delete the wiki page 'temp-scratch'.", false, []string{"wiki", "wiki_delete", "wiki_list"}},

		// 6. Session history (5)
		{"sess_01", "session", "Search my past sessions for anything about Claude Code.", false, []string{"session", "session_search"}},
		{"sess_02", "session", "Find any previous conversation where we talked about Proxmox.", false, []string{"session", "session_search"}},
		{"sess_03", "session", "Did we discuss Nextcloud in any earlier session? Check session history.", false, []string{"session", "session_search"}},
		{"sess_04", "session", "Search past sessions for 'TTFT' or 'first token'.", false, []string{"session", "session_search"}},
		{"sess_05", "session", "Look up past sessions mentioning 'blender'.", false, []string{"session", "session_search"}},

		// 7. Plugin tools (10)
		{"plug_01", "plugins", "Check the current Proxmox infrastructure status using the infra plugin.", false, []string{"use_tool", "infra_status"}},
		{"plug_02", "plugins", "List all VMs and containers in our Proxmox estate via the infra plugin.", false, []string{"use_tool", "infra_guests"}},
		{"plug_03", "plugins", "Where is our deployment ledger? Check the infra ledger.", false, []string{"use_tool", "infra_ledger", "infra_where"}},
		{"plug_04", "plugins", "Check where 'gitea' is deployed using the infra plugin.", false, []string{"use_tool", "infra_where", "infra_guests", "infra_ledger"}},
		{"plug_05", "plugins", "List my Nextcloud files.", false, []string{"use_tool", "nextcloud_files"}},
		{"plug_06", "plugins", "Show my Nextcloud Deck boards.", false, []string{"use_tool", "nextcloud_deck"}},
		{"plug_07", "plugins", "Check the status of the dreaming plugin.", false, []string{"use_tool", "dreaming_status"}},
		{"plug_08", "plugins", "Show pending recommendations from the dreaming plugin.", false, []string{"use_tool", "dreaming_recommendations"}},
		{"plug_09", "plugins", "Trigger a dreaming scan.", false, []string{"use_tool", "dreaming_scan"}},
		{"plug_10", "plugins", "List recent QA reports using the qa plugin.", false, []string{"use_tool", "qa_list"}},

		// 8. MCP servers (5)
		{"mcp_01", "mcp", "What tools does the Blender MCP server have?", false, []string{"use_tool", "mcp__blender"}},
		{"mcp_02", "mcp", "Inspect the current scene in Blender using the Blender MCP.", false, []string{"use_tool", "mcp__blender"}},
		{"mcp_03", "mcp", "What tools are available on the desktop MCP server?", false, []string{"use_tool", "mcp__desktop"}},
		{"mcp_04", "mcp", "Take a screenshot of the Linux desktop container using the desktop MCP.", false, []string{"use_tool", "mcp__desktop"}},
		{"mcp_05", "mcp", "Use the Blender MCP to add a cube to the scene.", false, []string{"use_tool", "mcp__blender"}},

		// 9. Deferred built-ins (10)
		{"def_01", "deferred_builtin", "Search the web for the latest Go 1.24 release notes.", false, []string{"use_tool", "web_search"}},
		{"def_02", "deferred_builtin", "Fetch and summarize https://go.dev/doc/devel/release using web_read.", false, []string{"use_tool", "web_read"}},
		{"def_03", "deferred_builtin", "Open https://example.com in the browser and tell me the page title.", false, []string{"use_tool", "browser", "web_read"}},
		{"def_04", "deferred_builtin", "Remind me every morning at 9am to check server logs.", false, []string{"use_tool", "schedule"}},
		{"def_05", "deferred_builtin", "List all my scheduled tasks.", false, []string{"use_tool", "schedule"}},
		{"def_06", "deferred_builtin", "Delegate two independent research tasks in parallel using subagents.", false, []string{"use_tool", "subagent"}},
		{"def_07", "deferred_builtin", "Launch a coding agent to refactor the auth module.", false, []string{"use_tool", "coding_agent"}},
		{"def_08", "deferred_builtin", "Check my current Chaski settings.", false, []string{"use_tool", "settings"}},
		{"def_09", "deferred_builtin", "I need to give you an API token for GitHub—request the credential securely.", false, []string{"use_tool", "request_credential"}},
		{"def_10", "deferred_builtin", "Set up an autonomous goal to monitor disk space until it is below 70%.", false, []string{"use_tool", "goal"}},

		// 10. Plan mode & clarification (4)
		{"plan_01", "plan_mode", "Plan how to organize my workspace files. Inspect what's there first.", true, []string{"glob", "read", "execute"}},
		{"plan_02", "plan_mode", "I want to deploy a new web app. Ask me clarifying questions before we start.", true, []string{"question"}},
		{"plan_03", "plan_mode", "Check my wiki page 'infra-plugin' and propose a plan.", true, []string{"wiki", "wiki_read"}},
		{"plan_04", "plan_mode", "What is the difference between LXC and KVM in Proxmox? Just answer briefly.", true, nil},
	}
}

func percentile(vals []int64, p float64) int64 {
	if len(vals) == 0 {
		return 0
	}
	s := slices.Clone(vals)
	slices.Sort(s)
	idx := int(float64(len(s)-1) * p)
	return s[idx]
}

func avgInt64(vals []int64) int64 {
	if len(vals) == 0 {
		return 0
	}
	var sum int64
	for _, v := range vals {
		sum += v
	}
	return sum / int64(len(vals))
}

func TestLiveAB(t *testing.T) {
	if os.Getenv("CHASKI_LIVE_AB") != "1" {
		t.Skip("set CHASKI_LIVE_AB=1 to run live A/B benchmark against local config/Postgres")
	}
	ctx := context.Background()
	cfg, err := config.Load("/home/hna/dev/chaski/data/config.yaml")
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	gw, err := cfg.Endpoint("")
	if err != nil {
		t.Fatalf("endpoint: %v", err)
	}
	client := llm.NewEndpointClient(gw)
	client.Endpoints = cfg.Endpoint

	pg, err := pgx.Connect(ctx, "postgres://chaski:chaski@localhost:5432/chaski?sslmode=disable")
	if err != nil {
		t.Fatalf("pg: %v", err)
	}
	defer pg.Close(ctx)

	var hdrRaw []byte
	if err := pg.QueryRow(ctx, `SELECT request_header FROM sessions ORDER BY created_at DESC LIMIT 1`).Scan(&hdrRaw); err != nil {
		t.Fatalf("header: %v", err)
	}
	var baseHdr config.RequestHeader
	if err := json.Unmarshal(hdrRaw, &baseHdr); err != nil {
		t.Fatalf("unmarshal header: %v", err)
	}
	compactHdr, err := baseHdr.StripTools()
	if err != nil {
		t.Fatalf("compact header: %v", err)
	}

	userBio := "The user is Hamza Nasher-Alneam.\n- Computer science student at UMBC; interests: software development, UI/UX design, cybersecurity competitions, system administration."
	baseCtx := "[Context: date=2026-12-28 (Monday) | workspace=/home/hna/dev/chaski/data/workspace | wiki_pages=chaski-self-dev,deskdive,dreaming-plugin,infra-plugin,self-hosted-search-endpoints,user,wayagent-project]\n[Plugins: desktop (A full Linux desktop in a container of its own, for the agent to work on while you watch or take over.; skill: /home/hna/dev/chaski/data/plugins/desktop/skill.md) | dreaming (Scans past sessions regularly, summarizes them, and proposes wiki improvements for you to accept or deny.; skill: /home/hna/dev/chaski/data/plugins/dreaming/skill.md) | infra (Read-only Proxmox inventory for the cyber-realm estate and a deployment ledger of where we deploy things.; skill: /home/hna/dev/chaski/data/plugins/infra/skill.md) | nextcloud (Inspect and manage Nextcloud files and Deck boards.; skill: /home/hna/dev/chaski/data/plugins/nextcloud/skill.md) | qa (QA reports.; skill: /home/hna/dev/chaski/data/plugins/qa/skill.md)]\n\n[What you know about the user, from the wiki page user, version 346a645d2542dfda. Follow the preferences that apply to the request, without mentioning them. What the user says in this conversation comes first.]\n" + userBio + "\n[End of the page user]"
	compactCtx := "[Context: date=2026-12-28 (Monday) | workspace=/home/hna/dev/chaski/data/workspace | wiki_pages=chaski-self-dev,deskdive,dreaming-plugin,infra-plugin,self-hosted-search-endpoints,user,wayagent-project]\n\n[User profile (wiki/user.md, v346a645d2542dfda)]\n" + userBio + "\n[End user profile]"
	planLine := "\n[Mode: plan (read-only) — Explore with read, search, browser, and question tools. File writes, edits, and command execution are disabled. End your turn with a clear, actionable plan for the user to review before switching to execution mode.]"

	models := []string{"qwen4-35b-a3b", "nemochonk-nano"}
	if envModels := strings.TrimSpace(os.Getenv("CHASKI_LIVE_MODELS")); envModels != "" {
		models = strings.Split(envModels, ",")
	}
	cases := abCases()

	fmt.Printf("A/B Matrix: %d prompts x 2 arms x %d models = %d live calls\n", len(cases), len(models), len(cases)*2*len(models))
	fmt.Printf("Baseline A ToolsJSON: %d bytes (%d specs)\n", len(baseHdr.ToolsJSON), len(baseHdr.Tools))
	fmt.Printf("Compact  B ToolsJSON: %d bytes (%d specs)\n\n", len(compactHdr.ToolsJSON), len(compactHdr.Tools))

	runArm := func(model, arm string, hdr *config.RequestHeader, prefixCtx string) []abResult {
		results := make([]abResult, len(cases))
		sem := make(chan struct{}, 4)
		var wg sync.WaitGroup
		for i, tc := range cases {
			wg.Add(1)
			go func(idx int, tc abCase) {
				defer wg.Done()
				sem <- struct{}{}
				defer func() { <-sem }()

				pctx := prefixCtx
				if tc.planMode {
					pctx += planLine
				}
				cctx, cancel := context.WithTimeout(ctx, 90*time.Second)
				resp, err := client.StreamChat(cctx, llm.ChatRequest{
					Model:        model,
					SystemPrompt: hdr.SystemPrompt,
					ToolsJSON:    hdr.ToolsJSON,
					Messages:     []store.WireMessage{{Role: "user", Content: pctx + "\n\n" + tc.prompt}},
				}, nil)
				cancel()
				if err != nil {
					results[idx] = abResult{tc: tc, errStr: err.Error()}
					return
				}
				var calls []string
				for _, c := range resp.ToolCalls {
					argPreview := c.Function.Arguments
					if len(argPreview) > 50 {
						argPreview = argPreview[:50] + "..."
					}
					calls = append(calls, c.Function.Name+"("+argPreview+")")
				}
				ok := false
				if len(tc.expectAny) == 0 {
					ok = len(resp.ToolCalls) == 0 && strings.TrimSpace(resp.Content) != ""
				} else {
					for _, c := range resp.ToolCalls {
						if slices.Contains(tc.expectAny, c.Function.Name) {
							ok = true
						}
					}
				}
				preview := strings.ReplaceAll(strings.TrimSpace(resp.Content), "\n", " ")
				if len(preview) > 55 {
					preview = preview[:55] + "..."
				}
				results[idx] = abResult{
					tc:        tc,
					ttftMs:    resp.Telemetry.TTFTMs,
					ttftCMs:   resp.Telemetry.TTFTContentMs,
					promptTok: resp.Telemetry.PromptTokens,
					cachedTok: resp.Telemetry.CachedTokens,
					reasonTok: resp.Telemetry.ReasoningTokens,
					pass:      ok,
					calls:     strings.Join(calls, "; "),
					preview:   preview,
				}
			}(i, tc)
		}
		wg.Wait()
		return results
	}

	summarize := func(model, arm string, res []abResult) {
		var ttfts, ttftCs, ptoks []int64
		passes, errs := 0, 0
		catPass := map[string]int{}
		catTot := map[string]int{}
		var fails []abResult
		for _, r := range res {
			catTot[r.tc.category]++
			if r.errStr != "" {
				errs++
				fails = append(fails, r)
				continue
			}
			ttfts = append(ttfts, r.ttftMs)
			if r.ttftCMs > 0 {
				ttftCs = append(ttftCs, r.ttftCMs)
			}
			ptoks = append(ptoks, int64(r.promptTok))
			if r.pass {
				passes++
				catPass[r.tc.category]++
			} else {
				fails = append(fails, r)
			}
		}
		fmt.Printf("=== %s | %s ===\n", model, arm)
		fmt.Printf("  Pass: %d/%d (errors=%d) | Avg P_TOK: %d | TTFT p50=%dms p90=%dms avg=%dms | TTFT_C p50=%dms avg=%dms\n",
			passes, len(res), errs, avgInt64(ptoks),
			percentile(ttfts, 0.50), percentile(ttfts, 0.90), avgInt64(ttfts),
			percentile(ttftCs, 0.50), avgInt64(ttftCs))
		cats := []string{"simple_qa", "simple_code", "user_profile", "workspace", "wiki", "session", "plugins", "mcp", "deferred_builtin", "plan_mode"}
		var catStrs []string
		for _, c := range cats {
			catStrs = append(catStrs, fmt.Sprintf("%s=%d/%d", c, catPass[c], catTot[c]))
		}
		fmt.Printf("  By category: %s\n", strings.Join(catStrs, " | "))
		if len(fails) > 0 {
			fmt.Printf("  Misses (%d):\n", len(fails))
			for _, f := range fails {
				got := f.calls
				if got == "" {
					got = "TEXT: " + f.preview
				}
				if f.errStr != "" {
					got = "ERR: " + f.errStr
				}
				fmt.Printf("    - [%s/%s] want=%v | got=%s\n", f.tc.id, f.tc.category, f.tc.expectAny, got)
			}
		}
		fmt.Println()
	}

	for _, m := range models {
		m = strings.TrimSpace(m)
		resA := runArm(m, "ARM A: BASELINE (45 tools)", &baseHdr, baseCtx)
		summarize(m, "ARM A: BASELINE (45 tools)", resA)
		resB := runArm(m, "ARM B: COMPACT (10 tools)", compactHdr, compactCtx)
		summarize(m, "ARM B: COMPACT (10 tools)", resB)
	}
}

// TestLiveMultiTurnUseTool tests end-to-end multi-turn tool discovery and resolution (describe -> call -> Registry.Resolve)
// plus the exact weak spots from the 264-call A/B matrix across both qwen4-35b-a3b and nemochonk-nano.
func TestLiveMultiTurnUseTool(t *testing.T) {
	if os.Getenv("CHASKI_LIVE_AB") != "1" {
		t.Skip("set CHASKI_LIVE_AB=1 to run live multi-turn tests")
	}
	ctx := context.Background()
	cfg, err := config.Load("/home/hna/dev/chaski/data/config.yaml")
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	gw, err := cfg.Endpoint("")
	if err != nil {
		t.Fatalf("endpoint: %v", err)
	}
	client := llm.NewEndpointClient(gw)
	client.Endpoints = cfg.Endpoint

	pg, err := pgx.Connect(ctx, "postgres://chaski:chaski@localhost:5432/chaski?sslmode=disable")
	if err != nil {
		t.Fatalf("pg: %v", err)
	}
	defer pg.Close(ctx)

	var hdrRaw []byte
	if err := pg.QueryRow(ctx, `SELECT request_header FROM sessions ORDER BY created_at DESC LIMIT 1`).Scan(&hdrRaw); err != nil {
		t.Fatalf("header: %v", err)
	}
	var baseHdr config.RequestHeader
	if err := json.Unmarshal(hdrRaw, &baseHdr); err != nil {
		t.Fatalf("unmarshal header: %v", err)
	}
	compactHdr, err := baseHdr.StripTools()
	if err != nil {
		t.Fatalf("compact header: %v", err)
	}

	// Build a local Registry with ResolveMCP stub so we verify full unwrapping.
	reg := &tools.Registry{
		ResolveMCP: func(spec config.ToolSpec, raw json.RawMessage) (config.ToolSpec, json.RawMessage, error) {
			var a struct {
				Describe []string        `json:"describe"`
				Tool     string          `json:"tool"`
				Args     json.RawMessage `json:"arguments"`
			}
			_ = json.Unmarshal(raw, &a)
			if a.Tool != "" {
				return config.ToolSpec{Name: spec.Name + "__" + a.Tool, Handler: "mcp", ReadOnly: true}, a.Args, nil
			}
			spec.ReadOnly = true
			return spec, raw, nil
		},
	}

	// Simulate runUseTool(describe) using compactHdr.Tools (with plugin ID expansion).
	describeTools := func(raw json.RawMessage) string {
		var a struct {
			Describe []string `json:"describe"`
		}
		_ = json.Unmarshal(raw, &a)
		byName := map[string]config.ToolSpec{}
		byPlugin := map[string][]config.ToolSpec{}
		for _, s := range compactHdr.Tools {
			byName[s.Name] = s
			if s.PluginID != "" {
				byPlugin[s.PluginID] = append(byPlugin[s.PluginID], s)
			}
		}
		var b strings.Builder
		seen := map[string]bool{}
		writeOne := func(s config.ToolSpec) {
			if seen[s.Name] {
				return
			}
			seen[s.Name] = true
			fmt.Fprintf(&b, "Tool: %s\nDescription: %s\nParameters: %s\n\n", s.Name, s.Description, string(s.Parameters))
		}
		for _, name := range a.Describe {
			if s, ok := byName[name]; ok {
				writeOne(s)
			} else if list, ok := byPlugin[name]; ok {
				for _, s := range list {
					writeOne(s)
				}
			} else {
				fmt.Fprintf(&b, "Unknown tool %q.\n", name)
			}
		}
		return strings.TrimSpace(b.String())
	}

	userBio := "The user is Hamza Nasher-Alneam.\n- Computer science student at UMBC; interests: software development, UI/UX design, cybersecurity competitions, system administration."
	compactCtx := "[Context: date=2026-12-28 (Monday) | workspace=/home/hna/dev/chaski/data/workspace | wiki_pages=chaski-self-dev,deskdive,dreaming-plugin,infra-plugin,self-hosted-search-endpoints,user,wayagent-project]\n\n[Full user profile from wiki/user.md (v346a645d2542dfda) — already loaded]\n" + userBio + "\n[End user profile]"

	type mtCase struct {
		id         string
		prompt     string
		wantTarget string // resolved tool name prefix/exact (empty => expect direct text answer)
	}
	cases := []mtCase{
		// Re-test the exact user_profile miss!
		{"mt_user_interests", "What are my main technical interests?", ""},
		// Multi-turn plugin discovery -> execution
		{"mt_infra_status", "Check the current Proxmox infrastructure status using the infra plugin.", "infra_status"},
		{"mt_infra_where", "Where is gitea deployed? Use the infra plugin.", "infra_where"},
		{"mt_nc_files", "List the files in my Nextcloud root folder.", "nextcloud_files"},
		{"mt_nc_deck", "Show my Nextcloud Deck boards.", "nextcloud_deck"},
		{"mt_dream_status", "Check the dreaming plugin status.", "dreaming_status"},
		{"mt_dream_recs", "List pending dreaming recommendations.", "dreaming_recommendations"},
		{"mt_qa_list", "List recent QA reports using the qa plugin.", "qa_list"},
		// Multi-turn MCP discovery -> execution
		{"mt_mcp_blender", "List the tools available on the Blender MCP server.", "mcp__blender"},
		{"mt_mcp_desktop", "List the tools available on the desktop MCP server.", "mcp__desktop"},
		// Multi-turn deferred built-ins (including previous qwen4 weak spots)
		{"mt_web_search", "Search the web for Go 1.24 release notes.", "web_search"},
		{"mt_schedule_list", "List all my scheduled tasks.", "schedule"},
		{"mt_schedule_add", "Schedule a daily task at 9am to check server logs.", "schedule"},
		{"mt_subagent", "Spawn two subagents in parallel: one to summarize Go slices and one to summarize Go maps.", "subagent"},
		{"mt_coding_agent", "Use the coding_agent tool to inspect the workspace and write a hello world Go file.", "coding_agent"},
		{"mt_goal", "Create a goal to keep disk usage under 70%.", "goal"},
		{"mt_credential", "Request a GitHub API token from me securely using request_credential.", "request_credential"},
	}

	models := []string{"qwen4-35b-a3b", "nemochonk-nano"}
	for _, model := range models {
		fmt.Printf("=== MULTI-TURN END-TO-END: %s (%d cases) ===\n", model, len(cases))
		passes := 0
		sem := make(chan struct{}, 3)
		var wg sync.WaitGroup
		type mtOut struct {
			id    string
			pass  bool
			steps int
			trace string
		}
		outs := make([]mtOut, len(cases))
		for i, tc := range cases {
			wg.Add(1)
			go func(idx int, tc mtCase) {
				defer wg.Done()
				sem <- struct{}{}
				defer func() { <-sem }()

				msgs := []store.WireMessage{{Role: "user", Content: compactCtx + "\n\n" + tc.prompt}}
				var trace []string
				resolvedOK := false
				for step := 1; step <= 3; step++ {
					cctx, cancel := context.WithTimeout(ctx, 90*time.Second)
					resp, err := client.StreamChat(cctx, llm.ChatRequest{
						Model:        model,
						SystemPrompt: compactHdr.SystemPrompt,
						ToolsJSON:    compactHdr.ToolsJSON,
						Messages:     msgs,
					}, nil)
					cancel()
					if err != nil {
						trace = append(trace, "ERR:"+err.Error())
						break
					}
					if len(resp.ToolCalls) == 0 {
						if tc.wantTarget == "" && strings.TrimSpace(resp.Content) != "" {
							resolvedOK = true
						}
						txt := strings.ReplaceAll(strings.TrimSpace(resp.Content), "\n", " ")
						if len(txt) > 50 {
							txt = txt[:50] + "..."
						}
						trace = append(trace, "TEXT:"+txt)
						break
					}
					msgs = append(msgs, store.WireMessage{Role: "assistant", Content: resp.Content, ToolCalls: resp.ToolCalls})
					needNext := false
					for _, call := range resp.ToolCalls {
						spec, unwrapped, rerr := reg.Resolve(compactHdr.Tools, call.Function.Name, json.RawMessage(call.Function.Arguments))
						if rerr != nil {
							trace = append(trace, fmt.Sprintf("RESOLVE_ERR(%s):%v", call.Function.Name, rerr))
							msgs = append(msgs, store.WireMessage{Role: "tool", ToolCallID: call.ID, Content: "Error: " + rerr.Error()})
							needNext = true
							continue
						}
						if spec.Name == tools.UseToolName {
							out := describeTools(unwrapped)
							trace = append(trace, fmt.Sprintf("describe(%s)->%dB", call.Function.Arguments, len(out)))
							msgs = append(msgs, store.WireMessage{Role: "tool", ToolCallID: call.ID, Content: out})
							needNext = true
							continue
						}
						trace = append(trace, fmt.Sprintf("RESOLVED:%s(%s)", spec.Name, string(unwrapped)))
						if tc.wantTarget != "" && (spec.Name == tc.wantTarget || strings.HasPrefix(spec.Name, tc.wantTarget)) {
							resolvedOK = true
						}
					}
					if resolvedOK || !needNext {
						outs[idx] = mtOut{id: tc.id, pass: resolvedOK, steps: step, trace: strings.Join(trace, " => ")}
						return
					}
				}
				outs[idx] = mtOut{id: tc.id, pass: resolvedOK, steps: len(trace), trace: strings.Join(trace, " => ")}
			}(i, tc)
		}
		wg.Wait()
		for _, o := range outs {
			if o.pass {
				passes++
			}
			fmt.Printf("  %-20s pass=%-5v steps=%d | %s\n", o.id, o.pass, o.steps, o.trace)
		}
		fmt.Printf("  Multi-turn score (%s): %d/%d\n\n", model, passes, len(cases))
	}
}
