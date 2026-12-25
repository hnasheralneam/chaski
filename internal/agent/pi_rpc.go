package agent

import (
	"bufio"
	"bytes"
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

type piArgs struct {
	Prompt     string `json:"prompt"`
	Cwd        string `json:"cwd"`
	ModelAlias string `json:"model_alias"`

	RunInBackground bool `json:"run_in_background"`
}

// RunPiAgent runs one prompt through Pi's JSONL RPC mode and returns its final message plus the git state. In the
// background it is a job, whose report carries them.
func (m *Manager) RunPiAgent(ctx context.Context, ec tools.ExecContext, a piArgs) (tools.Output, error) {
	if strings.TrimSpace(a.Prompt) == "" {
		return tools.Output{}, errors.New("pi_agent prompt is required")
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
	if a.ModelAlias == "" {
		a.ModelAlias = m.cfg.Settings().PiModelAlias
	}
	_, model, err := m.cfg.ResolveModel(a.ModelAlias)
	if err != nil {
		return tools.Output{}, err
	}
	limited := sess.ParentID == nil // a subagent already has a slot, and waiting for another could block them all
	if a.RunInBackground {
		job, err := m.tools.Jobs.StartTask(ec.SessionID, "pi_agent: "+a.Prompt, func(ctx context.Context, output io.Writer) (string, error) {
			return m.runPiTask(ctx, ec, cwd, model, a.Prompt, limited, output)
		})
		if err != nil {
			return tools.Output{}, err
		}
		return tools.Output{Text: fmt.Sprintf("Pi started in the background as job_id=%s. Its report arrives as a message when it is done; do not wait for it, and do not change the files it works on.", job.ID)}, nil
	}
	text, err := m.runPiTask(ctx, ec, cwd, model, a.Prompt, limited, io.Discard)
	return tools.Output{Text: text}, err
}

// runPiTask runs Pi to its end, once there is room for it if limited is set. Progress is stored under the tool call and written to output.
func (m *Manager) runPiTask(ctx context.Context, ec tools.ExecContext, cwd string, model config.ModelConfig, prompt string, limited bool, output io.Writer) (string, error) {
	cmd, err := m.piCommand(ctx, cwd, model)
	if err != nil {
		return "", err
	}
	report := func(status, detail string) {
		detail = m.cfg.Redact(detail)
		if status != "completed" { // the result itself follows
			fmt.Fprintf(output, "%s: %s\n", status, detail)
		}
		m.recordActivity(store.KindPiEvent, ec.SessionID, map[string]any{
			"tool_call_id": ec.CallID, "status": status, "detail": detail,
		})
	}
	if limited {
		free, ok := m.helpers.take(ctx, m.maxHelpers)
		if !ok {
			return "", errors.New("pi_agent was stopped before it started")
		}
		defer free()
	}
	report("started", store.Truncate(prompt, 160))
	answer, err := runPi(cmd, prompt, report)
	if ctx.Err() != nil {
		return answer, fmt.Errorf("pi_agent interrupted: %w", ctx.Err())
	}
	if err != nil {
		return answer, err
	}
	return strings.TrimSpace(answer + "\n\n" + collectGitSummary(ctx, cwd)), nil
}

// piCommand builds the Pi process. The "litellm" provider is described to Pi from Chaski's own gateway settings;
// any other provider uses the user's Pi configuration.
func (m *Manager) piCommand(ctx context.Context, cwd string, model config.ModelConfig) (*exec.Cmd, error) {
	args := []string{"--mode", "rpc", "--no-session", "--provider", m.cfg.Pi.Provider, "--model", model.Model}
	env := os.Environ()
	if m.cfg.Pi.Provider == "litellm" {
		dir := filepath.Join(m.cfg.Workspace.Path, ".chaski", "pi")
		if err := writePiModels(dir, m.cfg.LiteLLM.BaseURL, m.cfg.ResolvedModels()); err != nil {
			return nil, fmt.Errorf("configure pi: %w", err)
		}
		args = append(args, "--agent-dir", dir)
		env = append(env, "LITELLM_API_KEY="+m.cfg.LiteLLM.APIKey)
	}
	cmd := exec.CommandContext(ctx, m.cfg.Pi.Binary, args...)
	cmd.Dir = cwd
	cmd.Env = env
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = 2 * time.Second
	return cmd, nil
}

// writePiModels lists the gateway's models for Pi. The key stays in the environment, referenced by name.
func writePiModels(dir, baseURL string, catalog map[string]config.ModelSetting) error {
	type piModel struct {
		ID            string `json:"id"`
		ContextWindow int    `json:"contextWindow,omitempty"`
	}
	models := []piModel{}
	seen := map[string]bool{}
	for _, mc := range catalog {
		if !seen[mc.Model] {
			seen[mc.Model] = true
			models = append(models, piModel{ID: mc.Model, ContextWindow: mc.ContextWindow})
		}
	}
	raw, err := json.MarshalIndent(map[string]any{"providers": map[string]any{"litellm": map[string]any{
		"baseUrl": strings.TrimRight(baseURL, "/") + "/v1",
		"api":     "openai-completions",
		"apiKey":  "$LITELLM_API_KEY",
		"models":  models,
	}}}, "", "  ")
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
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return "", fmt.Errorf("start pi: %w", err)
	}
	line, _ := json.Marshal(map[string]string{"type": "prompt", "message": prompt})
	_, _ = stdin.Write(append(line, '\n'))

	answer, settled, runErr := readPi(stdout, progress)

	// Closing stdin asks Pi to exit; kill the group if it lingers.
	_ = stdin.Close()
	kill := time.AfterFunc(3*time.Second, func() { _ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) })
	_, _ = io.Copy(io.Discard, stdout)
	waitErr := cmd.Wait()
	kill.Stop()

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
