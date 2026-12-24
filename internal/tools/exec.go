package tools

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"chaski/internal/config"
)

func withTimeout(ctx context.Context, seconds int) (context.Context, context.CancelFunc) {
	d := time.Duration(seconds) * time.Second
	return context.WithTimeoutCause(ctx, d, fmt.Errorf("timed out after %s", d))
}

type executeArgs struct {
	Command         string `json:"command"`
	Cwd             string `json:"cwd"`
	TimeoutSec      int    `json:"timeout_sec"`
	RunInBackground bool   `json:"run_in_background"`
	JobID           string `json:"job_id"`
	Kill            bool   `json:"kill"`
}

// runExecute runs a command, or checks on one that runs in the background. A command that outlives its timeout
// keeps running in the background instead of losing its work.
func (r *Registry) runExecute(ctx context.Context, ec ExecContext, a executeArgs) (Output, error) {
	if a.JobID != "" {
		return r.checkJob(ec, a)
	}
	if strings.TrimSpace(a.Command) == "" {
		return Output{}, errors.New("command is required")
	}
	dir := ec.Workspace
	if a.Cwd != "" {
		dir = resolvePath(ec.Workspace, a.Cwd)
	}
	job, err := r.Jobs.Start(ec.SessionID, dir, a.Command, ec.OnOutput)
	if err != nil {
		return Output{}, err
	}
	if a.RunInBackground && r.Jobs.Detach(job) {
		return Output{Text: fmt.Sprintf("Started in the background as job_id=%s. You are told when it finishes, so do not wait or poll unless you need its output now.", job.ID)}, nil
	}
	if a.TimeoutSec <= 0 {
		a.TimeoutSec = 60
	}
	timeout := time.NewTimer(time.Duration(a.TimeoutSec) * time.Second)
	defer timeout.Stop()
	select {
	case <-job.done:
	case <-ctx.Done():
		job.kill()
		<-job.done
		return Output{Text: job.output.String()}, ctx.Err()
	case <-timeout.C:
		if r.Jobs.Detach(job) {
			return Output{Text: fmt.Sprintf("%s\n[Still running after %ds, now in the background as job_id=%s. You are told when it finishes; stop it with job_id and kill.]",
				job.output.String(), a.TimeoutSec, job.ID)}, nil
		}
	}
	return Output{Text: job.text()}, nil
}

func (r *Registry) checkJob(ec ExecContext, a executeArgs) (Output, error) {
	job, err := r.Jobs.Get(ec.SessionID, a.JobID)
	if err != nil {
		return Output{}, err
	}
	if a.Kill {
		if err := r.Jobs.Kill(ec.SessionID, a.JobID); err != nil {
			return Output{}, err
		}
	}
	if !job.running() {
		job.reported.Store(true)
	}
	return Output{Text: fmt.Sprintf("job_id=%s status=%s\n%s", job.ID, job.Status(), job.output)}, nil
}

// RunExecTool executes a custom config/tools/*.json exec handler with JSON stdin and TOOL_ARG_* env vars.
func RunExecTool(ctx context.Context, workspace, configDir string, spec config.ToolSpec, argsJSON json.RawMessage) (string, error) {
	timeout := spec.TimeoutSec
	if timeout <= 0 {
		timeout = 30
	}
	runCtx, cancel := withTimeout(ctx, timeout)
	defer cancel()

	bin := spec.Command[0]
	if strings.HasPrefix(bin, "./") || strings.HasPrefix(bin, "../") {
		bin = filepath.Join(configDir, "tools", bin)
	}
	env := os.Environ()
	var argMap map[string]any
	if err := json.Unmarshal(argsJSON, &argMap); err == nil {
		for k, v := range argMap {
			switch val := v.(type) {
			case string, float64, bool:
				env = append(env, fmt.Sprintf("TOOL_ARG_%s=%v", strings.ToUpper(k), val))
			}
		}
	}
	return runProcessGroup(runCtx, workspace, env, argsJSON, nil, bin, spec.Command[1:]...)
}

func RunHTTPTool(ctx context.Context, spec config.ToolSpec, argsJSON json.RawMessage) (string, error) {
	timeout := spec.TimeoutSec
	if timeout <= 0 {
		timeout = 30
	}
	runCtx, cancel := withTimeout(ctx, timeout)
	defer cancel()

	req, err := http.NewRequestWithContext(runCtx, http.MethodPost, spec.URL, bytes.NewReader(argsJSON))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxCommandOutput))
	if err != nil {
		return "", err
	}
	if resp.StatusCode >= 400 {
		return "", fmt.Errorf("http tool status %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	return string(body), nil
}

func runProcessGroup(ctx context.Context, dir string, env []string, stdin []byte, onOutput func(string), name string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir
	cmd.Env = env
	if stdin != nil {
		cmd.Stdin = bytes.NewReader(stdin)
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	// A process left behind with "&" keeps the output pipe open; do not wait for it once the command itself exits.
	cmd.WaitDelay = time.Second
	out := &tailBuffer{limit: maxCommandOutput, onWrite: onOutput}
	cmd.Stdout, cmd.Stderr = out, out

	err := cmd.Run()
	text := out.String()
	switch {
	case ctx.Err() != nil:
		return text, fmt.Errorf("command stopped: %w", context.Cause(ctx))
	case errors.Is(err, exec.ErrWaitDelay):
		return text + "\n[A background process is still attached; use run_in_background for long-running commands.]", nil
	case cmd.ProcessState == nil:
		return text, err
	case err != nil:
		return fmt.Sprintf("%s\n[exit error: %v]", text, err), nil
	}
	return text, nil
}
