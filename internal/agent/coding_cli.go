package agent

import (
	"bufio"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"chaski/internal/procs"
	"chaski/internal/store"
)

type cliResult struct {
	answer                            string
	err                               error
	startedWork, authFailed, terminal bool
}

func (m *Manager) gatewayAttempt(ctx context.Context, cwd, name, alias, prompt string, report func(string, string)) cliResult {
	_, model, err := m.cfg.ResolveModel(alias)
	if err != nil {
		return cliResult{err: err}
	}
	endpoint, err := m.cfg.Endpoint(model.Endpoint)
	if err != nil {
		return cliResult{err: err}
	}
	if endpoint.APIKey == "" || endpoint.BaseURL == "" {
		return cliResult{err: errors.New("gateway fallback requires a configured endpoint URL and API key")}
	}
	env := []string{}
	for _, v := range os.Environ() {
		key, _, _ := strings.Cut(v, "=")
		switch key {
		case "ANTHROPIC_API_KEY", "ANTHROPIC_AUTH_TOKEN", "ANTHROPIC_BASE_URL", "CLAUDE_CODE_OAUTH_TOKEN", "CLAUDE_CODE_USE_BEDROCK", "CLAUDE_CODE_USE_VERTEX", "CLAUDE_CODE_USE_FOUNDRY", "OPENAI_API_KEY", "OPENAI_BASE_URL", "CODEX_API_KEY", "CODEX_HOME", "CHASKI_MODEL_KEY":
			continue
		}
		env = append(env, v)
	}
	if name == "claude_code" {
		env = append(env, "ANTHROPIC_BASE_URL="+strings.TrimSuffix(strings.TrimRight(endpoint.BaseURL, "/"), "/v1"), "ANTHROPIC_AUTH_TOKEN="+endpoint.APIKey)
	} else {
		dir, err := os.MkdirTemp("", "chaski-codex-*")
		if err != nil {
			return cliResult{err: err}
		}
		defer os.RemoveAll(dir)
		raw := fmt.Sprintf(`model_provider = "chaski"
[model_providers.chaski]
name = "Chaski"
base_url = %q
wire_api = "responses"
env_key = "CHASKI_MODEL_KEY"
`, strings.TrimRight(endpoint.BaseURL, "/"))
		if err := os.WriteFile(filepath.Join(dir, "config.toml"), []byte(raw), 0600); err != nil {
			return cliResult{err: err}
		}
		env = append(env, "CODEX_HOME="+dir, "CHASKI_MODEL_KEY="+endpoint.APIKey)
	}
	return runCLI(ctx, cwd, m.cfg.HarnessBinary(name), name, model.Model, prompt, env, report)
}

// taskPrompt asks not to commit, which the harnesses without instructions of their own would otherwise do on their
// own. Pi is left out because its prompt is used as it was given: the tool description asks for that instruction to be
// written into the prompt instead.
func taskPrompt(task codingArgs) string {
	if task.Harness == "pi" {
		return task.Prompt
	}
	return task.Prompt + "\n\nOnly commit changes if explicitly asked to do so."
}

func runCLI(ctx context.Context, cwd, binary, name, model, prompt string, env []string, report func(string, string)) cliResult {
	var args []string
	flag := "--model"
	modelFlag := true
	switch name {
	case "claude_code":
		args = []string{"-p", "--verbose", "--output-format", "stream-json", "--permission-mode", "bypassPermissions"}
	case "codex":
		args = []string{"exec", "--json", "--sandbox", "workspace-write", "--skip-git-repo-check"}
		flag = "-m"
	case "opencode":
		args = []string{"run", "--format", "json", "--auto"}
	case "vibe":
		args = []string{"--output", "streaming", "--auto-approve"}
		// Vibe takes --model only for a model it knows, by its own name or an alias in its config.toml, so a Chaski
		// model name is not one; it would stop the run, and Vibe still exits 0.
		modelFlag = false
	}
	if model != "" && modelFlag {
		args = append(args, flag, model)
	}
	switch name {
	case "codex":
		args = append(args, "-")
	case "vibe":
		args = append(args, "-p", prompt)
	case "opencode":
		args = append(args, "--", prompt)
	}
	cmd := exec.CommandContext(ctx, binary, args...)
	cmd.Dir = cwd
	cmd.Env = env
	if name == "codex" || name == "claude_code" {
		cmd.Stdin = strings.NewReader(prompt)
	}
	processGroup(cmd)
	var stderr tailBuffer
	cmd.Stderr = &stderr
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return cliResult{err: err}
	}
	if err = cmd.Start(); err != nil {
		return cliResult{err: err}
	}
	defer procs.Track(cmd)()
	result := readCLI(stdout, name, report)
	stopKill := killAfterGrace(cmd)
	_, _ = io.Copy(io.Discard, stdout)
	exit := cmd.Wait()
	stopKill()
	if ctx.Err() != nil {
		return cliResult{err: ctx.Err()}
	}
	if result.err == nil && (exit != nil || !result.terminal) {
		detail := strings.TrimSpace(stderr.String())
		result.authFailed = exit != nil && !result.terminal && !result.startedWork && loginFailure(detail)
		if exit == nil {
			result.err = fmt.Errorf("%s exited before a terminal record: %s", name, store.Truncate(detail, 2000))
			return result
		}
		result.err = fmt.Errorf("%s exited without success (%v): %s", name, exit, store.Truncate(detail, 2000))
	}
	if result.err == nil {
		report("completed", store.Truncate(result.answer, 200))
	}
	return result
}

const maxStderrTail = 64 << 10

// tailBuffer keeps at most the last maxStderrTail bytes written to it so a chatty subprocess cannot OOM the server.
type tailBuffer struct {
	mu  sync.Mutex
	buf []byte
}

func (b *tailBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(p) >= maxStderrTail {
		b.buf = append(b.buf[:0], p[len(p)-maxStderrTail:]...)
		return len(p), nil
	}
	b.buf = append(b.buf, p...)
	if over := len(b.buf) - maxStderrTail; over > 0 {
		copy(b.buf, b.buf[over:])
		b.buf = b.buf[:maxStderrTail]
	}
	return len(p), nil
}

func (b *tailBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return string(b.buf)
}

// killAfterGrace SIGKILLs the subprocess group after a grace period unless the returned stop function is called first
// (after cmd.Wait has reaped the process). Coordination prevents killing a reused PID/PGID.
func killAfterGrace(cmd *exec.Cmd) func() {
	var mu sync.Mutex
	done := false
	timer := time.AfterFunc(3*time.Second, func() {
		mu.Lock()
		defer mu.Unlock()
		if done || cmd.Process == nil {
			return
		}
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	})
	return func() {
		mu.Lock()
		done = true
		timer.Stop()
		mu.Unlock()
	}
}

// Only retry known login diagnostics. A tool's own 401 or a transient network error must not rerun a task.
func loginFailure(message string) bool {
	s := strings.ToLower(strings.TrimSpace(message))
	if strings.Contains(s, "timeout") || strings.Contains(s, "timed out") || strings.Contains(s, "deadline") {
		return false
	}
	for _, prefix := range []string{"not logged in", "please log in", "invalid api key", "invalid_api_key", "authentication_error", "authentication failed", "missing api key", "unauthorized: missing bearer", "unexpected status 401 unauthorized", "invalid authentication credentials", "your access token has expired"} {
		if strings.HasPrefix(s, prefix) {
			return true
		}
	}
	return false
}

type cliEvent struct {
	Type, Role, Result, Subtype string
	IsError                     bool `json:"is_error"`
	Error                       json.RawMessage
	Content                     string
	ToolCalls                   []json.RawMessage `json:"tool_calls"`
	Message                     struct {
		Content []struct{ Type, Text, Name string }
	}
	Item struct{ Type, Text, Command, Name string }
	Part struct{ Text, Tool, Reason string }
}

// readCLI consumes complete JSONL records. Only terminal records for the chosen protocol can finish a turn.
func readCLI(stdout io.Reader, name string, report func(string, string)) cliResult {
	var r cliResult
	reader := bufio.NewReader(stdout)
	for {
		line, err := reader.ReadBytes('\n')
		var ev cliEvent
		if json.Unmarshal(line, &ev) == nil {
			assistant := func(text string) {
				if text != "" {
					r.startedWork = true
					r.answer = text
					report("assistant", text)
				}
			}
			tool := func(detail string) { r.startedWork = true; report("tool", detail) }
			switch name {
			case "claude_code":
				switch ev.Type {
				case "assistant":
					if string(ev.Error) == `"authentication_failed"` && len(ev.Message.Content) <= 1 && (len(ev.Message.Content) == 0 || ev.Message.Content[0].Type == "text" && loginFailure(ev.Message.Content[0].Text)) {
						continue
					}
					r.startedWork = true
					for _, block := range ev.Message.Content {
						if block.Type == "tool_use" {
							tool(block.Name)
						} else if block.Type == "text" {
							assistant(block.Text)
						}
					}
				case "result":
					r.terminal = true
					if ev.IsError || strings.HasPrefix(ev.Subtype, "error") {
						r.err = fmt.Errorf("claude_code: %s", ev.Result)
						r.authFailed = loginFailure(ev.Result)
					} else {
						r.answer = ev.Result
					}
					return r
				}
			case "codex":
				switch ev.Type {
				case "error":
					var failure struct{ Message string }
					_ = json.Unmarshal(line, &failure)
					r.err = fmt.Errorf("codex: %s", failure.Message)
					r.authFailed = loginFailure(failure.Message)
				case "item.started", "item.completed", "item.updated":
					r.startedWork = true
					if ev.Item.Type == "agent_message" {
						if ev.Type == "item.completed" {
							assistant(ev.Item.Text)
						}
					} else if ev.Item.Type != "reasoning" {
						tool(strings.TrimSpace(ev.Item.Type + " " + ev.Item.Name + " " + ev.Item.Command))
					}
				case "turn.completed":
					r.terminal = true
					r.err = nil
					r.authFailed = false
					return r
				case "turn.failed":
					var failure struct{ Message string }
					_ = json.Unmarshal(ev.Error, &failure)
					if failure.Message != "" {
						r.err = fmt.Errorf("codex: %s", failure.Message)
						r.authFailed = loginFailure(failure.Message)
					} else if r.err == nil {
						r.err = errors.New("codex turn failed")
					}
					return r
				}
			case "vibe":
				if ev.Role == "assistant" {
					assistant(ev.Content)
					if len(ev.ToolCalls) > 0 {
						tool("tool call")
					}
				}
				if ev.Role == "tool" {
					tool(ev.Content)
				}
			case "opencode":
				switch ev.Type {
				case "text":
					r.terminal = false
					assistant(ev.Part.Text)
				case "tool_use":
					r.terminal = false
					tool(ev.Part.Tool)
				case "step_finish":
					r.terminal = ev.Part.Reason == "stop"
				case "error":
					r.err = fmt.Errorf("opencode: %s", ev.Error)
					return r
				}
			}
		}
		if err != nil {
			if name == "codex" && r.err == nil {
				r.authFailed = false
			}
			if name == "vibe" {
				r.terminal = r.answer != ""
			}
			return r
		}
	}
}

func (m *Manager) runLocalCLI(ctx context.Context, cwd string, task codingArgs, model, prompt string, fallback bool, defaultAlias string, report func(string, string)) cliResult {
	result := runCLI(ctx, cwd, m.cfg.HarnessBinary(task.Harness), task.Harness, model, prompt, nil, report)
	if fallback && result.authFailed && !result.startedWork && ctx.Err() == nil {
		report("retrying", "Local authentication failed. Using the configured gateway.")
		result = m.gatewayAttempt(ctx, cwd, task.Harness, cmp.Or(task.ModelAlias, defaultAlias), prompt, report)
	}
	return result
}
