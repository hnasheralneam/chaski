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
	"syscall"
	"time"

	"chaski/internal/config"
	"chaski/internal/procs"
	"chaski/internal/store"
	"chaski/internal/tools"
)

// piEvent holds the fields Chaski reads from Pi's RPC records.
type piEvent struct {
	Type         string          `json:"type"`
	Success      *bool           `json:"success"`
	Error        string          `json:"error"`
	ErrorMessage string          `json:"errorMessage"`
	ToolName     string          `json:"toolName"`
	Args         json.RawMessage `json:"args"`
	IsError      bool            `json:"isError"`
	Message      struct {
		Role         string          `json:"role"`
		Content      json.RawMessage `json:"content"`
		StopReason   string          `json:"stopReason"`
		ErrorMessage string          `json:"errorMessage"`
	} `json:"message"`
}

// text joins the text blocks of an assistant message.
func (ev piEvent) text() string {
	var blocks []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	_ = json.Unmarshal(ev.Message.Content, &blocks)
	var b strings.Builder
	for _, block := range blocks {
		if block.Type == "text" {
			b.WriteString(block.Text)
		}
	}
	return strings.TrimSpace(b.String())
}

type codingArgs struct {
	Harness    string `json:"harness"`
	Prompt     string `json:"prompt"`
	Cwd        string `json:"cwd"`
	ModelAlias string `json:"model_alias"`

	RunInBackground bool `json:"run_in_background"`
}

// RunCodingAgent runs one prompt through the selected CLI and returns its final message plus the git state. In the
// background it is a job, whose report carries them.
func (m *Manager) RunCodingAgent(ctx context.Context, ec tools.ExecContext, a codingArgs) (tools.Output, error) {
	if strings.TrimSpace(a.Prompt) == "" {
		return tools.Output{}, errors.New("coding_agent prompt is required")
	}
	sess, err := m.store.GetSession(ctx, ec.SessionID)
	if err != nil {
		return tools.Output{}, err
	}
	cwd := sess.WorkspacePath
	if filepath.IsAbs(a.Cwd) {
		cwd = a.Cwd
	} else if a.Cwd != "" {
		cwd = filepath.Join(cwd, a.Cwd)
	}
	a.Harness = cmp.Or(a.Harness, "pi")
	binary := m.cfg.HarnessBinary(a.Harness)
	if binary == "" {
		return tools.Output{}, fmt.Errorf("unknown coding harness %q", a.Harness)
	}
	if _, err := exec.LookPath(binary); err != nil {
		return tools.Output{}, fmt.Errorf("install %s and ensure %q is on PATH", a.Harness, binary)
	}
	settings := m.cfg.Settings()
	fallback := settings.GatewayEnabled(a.Harness)
	var model config.ModelConfig
	if a.Harness == "pi" || a.ModelAlias != "" {
		_, model, err = m.cfg.ResolveModel(cmp.Or(a.ModelAlias, settings.CodingAgentModelAlias))
		if err != nil {
			return tools.Output{}, err
		}
	}
	run := func(ctx context.Context, output io.Writer) (string, error) {
		return m.runCodingTask(ctx, ec, cwd, model, a, sess.ParentID == nil, fallback, settings.CodingAgentModelAlias, output)
	}
	if a.RunInBackground {
		job, err := m.tools.Jobs.StartTask(ec.SessionID, "coding_agent: "+a.Prompt, run)
		if err != nil {
			return tools.Output{}, err
		}
		return tools.Output{Text: fmt.Sprintf("%s started in the background as job_id=%s. Its report arrives as a message when it is done; do not wait for it, and do not change the files it works on.", a.Harness, job.ID)}, nil
	}
	text, err := run(ctx, io.Discard)
	return tools.Output{Text: text}, err
}

func (m *Manager) runCodingTask(ctx context.Context, ec tools.ExecContext, cwd string, model config.ModelConfig, task codingArgs, limited, fallback bool, defaultAlias string, output io.Writer) (string, error) {
	prompt := taskPrompt(task)
	report := func(status, detail string) {
		detail = m.cfg.Redact(detail)
		if status != "completed" { // the result itself follows
			fmt.Fprintf(output, "%s: %s\n", status, detail)
		}
		kind := store.KindPiEvent
		payload := map[string]any{
			"tool_call_id": ec.CallID, "status": status, "detail": detail,
		}
		if task.Harness != "pi" {
			kind = store.KindCodingAgentEvent
			payload["harness"] = task.Harness
		}
		m.recordActivity(kind, ec.SessionID, payload)
	}
	pool := &m.helpers
	limit := m.maxHelpers
	if !limited {
		pool = &m.subHelpers
		limit = func() int { return max(1, m.maxHelpers()) }
	}
	free, ok := pool.take(ctx, limit)
	if !ok {
		return "", errors.New("coding_agent was stopped before it started")
	}
	defer free()
	report("started", store.Truncate(task.Prompt, 160))
	var answer string
	var err error
	if task.Harness == "pi" {
		cmd, e := m.piCommand(ctx, cwd, model)
		if e != nil {
			return "", e
		}
		answer, err = runPi(cmd, prompt, report)
	} else {
		result := m.runLocalCLI(ctx, cwd, task, model.Model, prompt, fallback, defaultAlias, report)
		answer, err = m.cfg.Redact(result.answer), result.err
		if err != nil {
			err = errors.New(m.cfg.Redact(err.Error()))
		}
	}
	if ctx.Err() != nil {
		return answer, fmt.Errorf("coding_agent interrupted: %w", ctx.Err())
	}
	if err != nil {
		return answer, err
	}
	return strings.TrimSpace(answer + "\n\n" + collectGitSummary(ctx, cwd)), nil
}

// piCommand builds the Pi process. The "litellm" provider and added endpoints are described to
// Pi from Chaski's own settings; any other provider uses the user's Pi configuration.
func (m *Manager) piCommand(ctx context.Context, cwd string, model config.ModelConfig) (*exec.Cmd, error) {
	args := []string{"--mode", "rpc", "--no-session"}
	provider := m.cfg.Pi.Provider
	env := os.Environ()
	if provider == "litellm" || model.Endpoint != "" {
		endpoint, err := m.cfg.Endpoint(model.Endpoint)
		if err != nil {
			return nil, err
		}
		provider = piProvider(model.Endpoint)
		dir := filepath.Join(m.cfg.Workspace.Path, ".chaski", "pi")
		if err := m.writePiModels(dir); err != nil {
			return nil, fmt.Errorf("configure pi: %w", err)
		}
		args = append(args, "--agent-dir", dir)
		env = append(env, "CHASKI_MODEL_KEY="+cmp.Or(endpoint.APIKey, "none")) // Pi wants a key even where none is needed
	}
	args = append(args, "--provider", provider, "--model", model.Model)
	cmd := exec.CommandContext(ctx, m.cfg.Pi.Binary, args...)
	cmd.Dir = cwd
	cmd.Env = env
	processGroup(cmd)
	return cmd, nil
}

func processGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = 2 * time.Second
}

// piProvider names an endpoint for Pi, apart from the services Pi knows by itself.
func piProvider(endpoint string) string {
	if endpoint == "" {
		return "litellm"
	}
	return "chaski-" + endpoint
}

// writePiModels lists every endpoint's models for Pi. The key of the one in use stays in the environment.
func (m *Manager) writePiModels(dir string) error {
	type piModel struct {
		ID            string `json:"id"`
		ContextWindow int    `json:"contextWindow,omitempty"`
	}
	type piService struct {
		BaseURL string    `json:"baseUrl"`
		API     string    `json:"api"`
		APIKey  string    `json:"apiKey"`
		Models  []piModel `json:"models"`
	}
	services := map[string]*piService{}
	seen := map[[2]string]bool{}
	for _, mc := range m.cfg.ResolvedModels() {
		if seen[[2]string{mc.Endpoint, mc.Model}] {
			continue
		}
		seen[[2]string{mc.Endpoint, mc.Model}] = true
		name := piProvider(mc.Endpoint)
		if services[name] == nil {
			e, err := m.cfg.Endpoint(mc.Endpoint)
			if err != nil {
				continue // its endpoint is gone
			}
			services[name] = &piService{BaseURL: e.BaseURL, API: "openai-completions", APIKey: "$CHASKI_MODEL_KEY"}
		}
		services[name].Models = append(services[name].Models, piModel{ID: mc.Model, ContextWindow: mc.ContextWindow})
	}
	raw, err := json.MarshalIndent(map[string]any{"providers": services}, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	// Parallel runs share the file, so replace it atomically.
	tmp, err := os.CreateTemp(dir, "models-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, werr := tmp.Write(raw)
	if err := errors.Join(werr, tmp.Close()); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), filepath.Join(dir, "models.json"))
}

// runPi sends one prompt and reads records until agent_settled, returning the last assistant text.
func runPi(cmd *exec.Cmd, prompt string, progress func(status, detail string)) (string, error) {
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return "", err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return "", err
	}
	var stderr tailBuffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return "", fmt.Errorf("start pi: %w", err)
	}
	defer procs.Track(cmd)()
	line, _ := json.Marshal(map[string]string{"type": "prompt", "message": prompt})
	_, _ = stdin.Write(append(line, '\n'))

	answer, settled, runErr := readPi(stdout, progress)

	// Closing stdin asks Pi to exit; kill the group if it lingers.
	_ = stdin.Close()
	stopKill := killAfterGrace(cmd)
	_, _ = io.Copy(io.Discard, stdout)
	waitErr := cmd.Wait()
	stopKill()

	if runErr == nil && !settled {
		runErr = fmt.Errorf("pi exited before finishing (%v): %s", waitErr, store.Truncate(strings.TrimSpace(stderr.String()), 2000))
	}
	return answer, runErr
}

func readPi(stdout io.Reader, progress func(status, detail string)) (answer string, settled bool, err error) {
	r := bufio.NewReader(stdout)
	for {
		// Records can carry whole conversations, so lines have no fixed maximum length.
		line, readErr := r.ReadBytes('\n')
		var ev piEvent
		if json.Unmarshal(line, &ev) == nil {
			switch ev.Type {
			case "response":
				if ev.Success != nil && !*ev.Success {
					return answer, false, fmt.Errorf("pi rejected the prompt: %s", ev.Error)
				}
			case "tool_execution_start":
				progress("tool", ev.ToolName+" "+store.Truncate(string(ev.Args), 160))
			case "tool_execution_end":
				if ev.IsError {
					progress("tool failed", ev.ToolName)
				}
			case "auto_retry_start":
				progress("retrying", ev.ErrorMessage)
			case "message_end":
				if ev.Message.Role != "assistant" {
					break
				}
				err = nil
				if ev.Message.StopReason == "error" || ev.Message.StopReason == "aborted" {
					err = fmt.Errorf("pi model error: %s", ev.Message.ErrorMessage)
				}
				if text := ev.text(); text != "" {
					answer = text
				}
			case "agent_settled":
				progress("completed", store.Truncate(answer, 200))
				return answer, true, err
			}
		}
		if readErr != nil {
			return answer, false, err
		}
	}
}

func collectGitSummary(ctx context.Context, cwd string) string {
	status, err := exec.CommandContext(ctx, "git", "-C", cwd, "status", "-sb").Output()
	if err != nil {
		return ""
	}
	summary := "git status:\n" + string(status)
	if diff, _ := exec.CommandContext(ctx, "git", "-C", cwd, "diff", "--stat").Output(); len(diff) > 0 {
		summary += "\ngit diff --stat:\n" + string(diff)
	}
	return summary
}
