package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
)

// Approval actions.
const (
	ActionAllow = "allow"
	ActionAsk   = "ask"
	ActionDeny  = "deny"
)

// ApprovalRule decides what happens to matching tool calls. Tool is a glob over tool names. Pattern is a regular
// expression over the command, the path, or for other tools the raw arguments; empty matches every call.
type ApprovalRule struct {
	Action  string `yaml:"action" json:"action"`
	Tool    string `yaml:"tool" json:"tool"`
	Pattern string `yaml:"pattern,omitempty" json:"pattern"`
	Reason  string `yaml:"reason,omitempty" json:"reason"`
}

const secretFiles = `(^|[\s/"'=:])(\.env($|[^.\w-]|\.(local|prod|production|dev|development|staging|test)\b)|(mcp|endpoints|credentials)\.json\b|id_(rsa|ed25519|ecdsa)\b|\.ssh/|\.aws/|\.netrc\b|\.pgpass\b)`

// gitVerb is Git up to its subcommand, with any options in between. Anchoring it there keeps words in a commit message
// from counting as subcommands.
const gitVerb = `\bgit(?:(?:[ \t]|\\\n)+-(?:"[^"]*"|'[^']*'|[^\s"'|;&])+(?:(?:[ \t]|\\\n)+(?:"[^"]*"|'[^']*'|[^\s"'|;&-])(?:"[^"]*"|'[^']*'|[^\s"'|;&])*)?)*(?:[ \t]|\\\n)+`

// buildOutput is a command that does nothing but delete folders tools can make again, by relative paths without "..".
const buildOutput = `^[ \t]*rm(?:[ \t]+-[rRfv]+)+(?:[ \t]+(?:\./)?(?:[\w@][\w@.-]*/)*(?:node_modules|dist|__pycache__|\.pytest_cache|\.mypy_cache|\.ruff_cache|\.next|\.turbo|\.vite|\.parcel-cache|\.nyc_output)/?)+\s*\z`

// gitAndCleanupRules let commits, new tags, and deleting build output through. Each reason covers one kind of risk,
// because allowing a reason for a session allows everything that shares it.
func gitAndCleanupRules() []ApprovalRule {
	return []ApprovalRule{
		{ActionAsk, "execute", gitVerb + `push\b[^|;&\n]*\s(--force|--delete\b|--mirror\b|--prune\b|-[a-zA-Z]*[fd][a-zA-Z]*\b|\+\S|:\S)`, "Overwrites or deletes work on the Git remote"},
		{ActionAsk, "execute", gitVerb + `push([^\w-]|\z)`, "Pushes to the Git remote"},
		{ActionAsk, "execute", gitVerb + `(reset\b[^|;&\n]*\s--hard\b|clean\b|checkout\s+--\s|restore\b|stash\s+(drop|clear)\b|branch\s+-D\b|tag\b[^|;&\n]*\s(-[a-zA-Z]*[df][a-zA-Z]*\b|--delete\b|--force\b))`, "Discards work in Git"},
		{ActionAsk, "execute", gitVerb + `((rebase|merge|filter-branch)([^\w-]|\z)|commit\b[^|;&\n]*\s--amend\b)`, "Merges or rewrites Git history"},
		{ActionAllow, "execute", buildOutput, "Deletes build output"},
	}
}

// oldGitRule was a default until it was split up. Saving any approval rule used to save it along.
var oldGitRule = ApprovalRule{ActionAsk, "execute", `\bgit\b[^|;&\n]*\s(commit|push|rebase|merge|tag|clean|filter-branch)\b|\bgit\b[^|;&\n]*\s(reset\s+--hard|checkout\s+--|restore|branch\s+-D|stash\s+(drop|clear))`, "Changes Git history or discards work"}

// upgradeApprovals puts the present defaults in place of the old Git rule in a saved list, if the user left it as it was.
func upgradeApprovals(rules []ApprovalRule) []ApprovalRule {
	i := slices.Index(rules, oldGitRule)
	if i < 0 {
		return rules
	}
	return slices.Concat(rules[:i], gitAndCleanupRules(), rules[i+1:])
}

// DefaultApprovals apply when config.yaml has no approvals list.
func DefaultApprovals() []ApprovalRule {
	return append(gitAndCleanupRules(), []ApprovalRule{
		{ActionAsk, "execute", `(^|[\s;&|(])(rm|rmdir|shred|unlink|truncate|mkfs\S*|dd)\s|\s-delete\b`, "Deletes or destroys files"},
		{ActionAsk, "execute", `(^|[\s;&|(])(sudo|doas|su|pkexec)\s`, "Runs with administrator rights"},
		{ActionAsk, "execute", `(^|[\s;&|(])(kill|pkill|killall|shutdown|reboot|systemctl\s+(stop|restart|disable|mask))\b`, "Stops programs or services"},
		{ActionAsk, "execute", `\b(curl|wget)\b[^\n]*\|\s*(sudo\s+)?(ba|z|fi)?sh\b|\b(npm|cargo|gem|twine|docker)\s+(publish|push|upload)\b|\bgh\s+(pr|release|repo|issue)\s+(create|merge|delete|edit|close)\b`, "Publishes something or runs a downloaded script"},
		{ActionAsk, "execute", secretFiles, "Touches secrets"},
		{ActionAsk, "execute", `\bplugins/+state\.json\b`, "Touches what plugins may reach"},
		{ActionAsk, "read", secretFiles, "Reads secrets"},
		{ActionAsk, "write", secretFiles, "Changes secrets"},
		{ActionAsk, "edit", secretFiles, "Changes secrets"},
		{ActionAsk, "grep", secretFiles, "Reads secrets"},
		{ActionAsk, "browser", secretFiles, "Reads secrets"},
		{ActionAsk, "coding_agent", "", "The coding agent runs its own commands without asking"},
	}...)
}

// Validate checks that a rule has a valid action, tool glob, and pattern.
func (r ApprovalRule) Validate() error {
	switch r.Action {
	case ActionAllow, ActionAsk, ActionDeny:
	default:
		return errors.New("an approval rule must allow, ask, or deny")
	}
	if _, err := path.Match(r.Tool, ""); err != nil || strings.TrimSpace(r.Tool) == "" {
		return errors.New("an approval rule needs a tool name; * matches any")
	}
	if _, err := regexp.Compile(r.Pattern); err != nil {
		return fmt.Errorf("approval pattern for %q: %w", r.Tool, err)
	}
	// Loading config.yaml expands $NAME, so such a pattern would not survive a restart.
	if os.Expand(r.Pattern, func(string) string { return "" }) != r.Pattern {
		return fmt.Errorf("approval pattern for %q must not contain $ followed by a name", r.Tool)
	}
	return nil
}

var approvalRegexCache sync.Map // pattern -> *regexp.Regexp

func compileApprovalPattern(pattern string) (*regexp.Regexp, error) {
	if cached, ok := approvalRegexCache.Load(pattern); ok {
		return cached.(*regexp.Regexp), nil
	}
	re, err := regexp.Compile(pattern)
	if err != nil {
		return nil, err
	}
	approvalRegexCache.Store(pattern, re)
	return re, nil
}

func (r ApprovalRule) matches(tool, subject string) bool {
	if ok, _ := path.Match(r.Tool, tool); !ok {
		return false
	}
	re, err := compileApprovalPattern(r.Pattern)
	return err != nil || re.MatchString(subject)
}

// CallSubject returns the part of a tool call that approval rules match and people review.
func CallSubject(args json.RawMessage) string {
	var a struct {
		Command string `json:"command"`
		Path    string `json:"path"`
	}
	_ = json.Unmarshal(args, &a)
	switch {
	case a.Command != "":
		return a.Command
	case a.Path != "":
		return a.Path
	}
	return string(args)
}

// CheckApproval returns the action for a tool call and why. The first matching user rule wins; without one, calls are
// allowed, except changes to Chaski's own configuration or settings and MCP tools not marked read-only, which ask.
//
// Handing a saved credential to a command always asks, whatever a rule allows. It has its own reason, so that allowing
// one credential for a session covers neither other credentials nor other reasons to ask.
func (c *Config) CheckApproval(spec ToolSpec, args json.RawMessage) (action, reason string) {
	action, reason = c.checkRules(spec, args)
	names := usedCredentials(spec, args)
	if len(names) == 0 || action == ActionDeny {
		return action, reason
	}
	use := "Uses the saved credential " + strings.Join(names, ", ")
	if action == ActionAsk && reason != "" {
		use += ". " + reason
	}
	return ActionAsk, use
}

func usedCredentials(spec ToolSpec, args json.RawMessage) []string {
	var a struct {
		Credentials []string `json:"credentials"`
	}
	if spec.Name != "execute" || spec.Handler != "builtin" || json.Unmarshal(args, &a) != nil {
		return nil
	}
	slices.Sort(a.Credentials)
	return slices.Compact(a.Credentials)
}

func (c *Config) checkRules(spec ToolSpec, args json.RawMessage) (action, reason string) {
	c.sessionsMu.RLock()
	rules := c.approvalsLocked()
	c.sessionsMu.RUnlock()
	subject := CallSubject(args)
	for _, r := range rules {
		if r.matches(spec.Name, subject) {
			return r.Action, r.Reason
		}
	}
	action, reason = c.builtinApproval(spec, args, subject)
	if c.PluginApprovals != nil {
		for _, r := range c.PluginApprovals(spec) {
			if !r.matches(spec.Name, subject) {
				continue
			}
			// A plugin can be stricter than the built-in checks, never looser.
			if r.Action == ActionDeny || action == ActionAllow {
				return r.Action, r.Reason
			}
			break
		}
	}
	return action, reason
}

// canonicalizeApprovalPath mirrors tools.resolvePath (~/ expansion and workspace-relative resolution) and resolves
// symlinks along the deepest existing ancestor so symlinks and relative traversals cannot bypass builtinApproval.
func canonicalizeApprovalPath(workspace, p string) (clean, resolved string) {
	if p == "~" || strings.HasPrefix(p, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			p = home + p[1:]
		}
	}
	clean = filepath.Clean(p)
	if filepath.IsAbs(p) {
		resolved = clean
	} else if workspace != "" {
		resolved = filepath.Clean(filepath.Join(workspace, p))
	} else {
		resolved = clean
	}
	resolved = evalSymlinksAncestor(resolved)
	return clean, resolved
}

func evalSymlinksAncestor(p string) string {
	var tail []string
	cur := p
	for {
		if real, err := filepath.EvalSymlinks(cur); err == nil {
			for i := len(tail) - 1; i >= 0; i-- {
				real = filepath.Join(real, tail[i])
			}
			return filepath.Clean(real)
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return p
		}
		tail = append(tail, filepath.Base(cur))
		cur = parent
	}
}

// builtinApproval decides on a call that none of the user's rules match.
func (c *Config) builtinApproval(spec ToolSpec, args json.RawMessage, subject string) (action, reason string) {
	if spec.Name == "write" || spec.Name == "edit" {
		clean, resolved := canonicalizeApprovalPath(c.Workspace.Path, subject)
		configDir := c.Workspace.ConfigDir
		if configDir != "" {
			configDir = evalSymlinksAncestor(filepath.Clean(configDir))
		}
		base := filepath.Base(resolved)
		if base == "config.yaml" || base == "mcp.json" {
			if (configDir != "" && filepath.Dir(resolved) == configDir) || strings.HasPrefix(clean, "..") {
				return ActionAsk, "Changes Chaski's own configuration"
			}
		}
		// The user's approvals of what plugins may reach are kept there.
		stateFile := ""
		if configDir != "" {
			stateFile = filepath.Join(configDir, "plugins", "state.json")
		}
		if (stateFile != "" && resolved == stateFile) ||
			(strings.HasPrefix(clean, "..") && strings.HasSuffix(filepath.ToSlash(clean), "plugins/state.json")) {
			return ActionAsk, "Changes which plugins are on and what they may reach"
		}
	}
	if spec.Name == SettingsTool && spec.Handler == "builtin" {
		return settingsApproval(args)
	}
	if spec.Handler == "mcp" && !spec.ReadOnly {
		return ActionAsk, "This MCP tool may change things outside Chaski"
	}
	return ActionAllow, ""
}

func (c *Config) approvalsLocked() []ApprovalRule {
	if c.Approvals == nil {
		return DefaultApprovals()
	}
	return slices.Clone(*c.Approvals)
}

// alwaysRule returns the rule that would let a call through from now on, and its place in rules: before the one that
// asks. For a command it covers exactly that command, and for an MCP tool every call. There is none for other tools, for
// calls that always ask, or when it would go around a rule about certain arguments of an MCP tool.
func alwaysRule(rules []ApprovalRule, spec ToolSpec, args json.RawMessage) (rule ApprovalRule, at int, ok bool) {
	subject := CallSubject(args)
	at = slices.IndexFunc(rules, func(r ApprovalRule) bool { return r.matches(spec.Name, subject) })
	if at >= 0 && rules[at].Action == ActionDeny {
		return rule, 0, false
	}
	rule = ApprovalRule{Action: ActionAllow, Tool: spec.Name}
	switch {
	case spec.Handler == "mcp":
		if at >= 0 && rules[at].Pattern != "" {
			return rule, 0, false
		}
	case spec.Name == "execute" && spec.Handler == "builtin":
		var a struct {
			Command string `json:"command"`
			Machine string `json:"machine"`
		}
		if json.Unmarshal(args, &a) != nil || strings.TrimSpace(a.Command) == "" || a.Machine != "" || len(usedCredentials(spec, args)) > 0 {
			return rule, 0, false
		}
		// Loading config.yaml would expand a $.
		rule.Pattern = `\A` + strings.ReplaceAll(regexp.QuoteMeta(a.Command), `\$`, `\x24`) + `\z`
	default:
		return rule, 0, false
	}
	if at < 0 {
		at = len(rules)
	}
	return rule, at, rule.Validate() == nil && rule.matches(spec.Name, subject)
}

// CanAlwaysAllow reports whether AlwaysAllow has a rule for a call.
func (c *Config) CanAlwaysAllow(spec ToolSpec, args json.RawMessage) bool {
	c.sessionsMu.RLock()
	defer c.sessionsMu.RUnlock()
	_, _, ok := alwaysRule(c.approvalsLocked(), spec, args)
	return ok && c.path != ""
}

// AlwaysAllow saves a rule that lets this call through from now on.
func (c *Config) AlwaysAllow(spec ToolSpec, args json.RawMessage) error {
	return c.ChangeSettings(func(s Settings) (Settings, error) {
		rule, at, ok := alwaysRule(s.Approvals, spec, args)
		if !ok {
			return s, errors.New("this call cannot be allowed for good; allow it once instead")
		}
		if !slices.Contains(s.Approvals, rule) {
			s.Approvals = slices.Insert(slices.Clone(s.Approvals), at, rule)
		}
		return s, nil
	})
}
