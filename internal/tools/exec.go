package tools

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"chaski/internal/config"

	"github.com/google/uuid"
)

type Job struct {
	ID       string
	mu       sync.Mutex
	buf      bytes.Buffer
	done     bool
	exitCode int
	errText  string
}

type JobManager struct {
	mu   sync.Mutex
	jobs map[string]*Job
}

func NewJobManager() *JobManager {
	return &JobManager{jobs: make(map[string]*Job)}
}

func (jm *JobManager) Start(workspace, cwd, command string) (string, error) {
	dir := workspace
	if cwd != "" {
		dir = resolvePath(workspace, cwd)
	}
	cmd := exec.Command("bash", "-lc", command)
	cmd.Dir = dir
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}

	job := &Job{ID: uuid.NewString()[:8]}
	cmd.Stdout = &lockedWriter{mu: &job.mu, buf: &job.buf}
	cmd.Stderr = &lockedWriter{mu: &job.mu, buf: &job.buf}
	if err := cmd.Start(); err != nil {
		return "", err
	}

	jm.mu.Lock()
	jm.jobs[job.ID] = job
	jm.mu.Unlock()

	go func() {
		err := cmd.Wait()
		job.mu.Lock()
		defer job.mu.Unlock()
		job.done = true
		if err != nil {
			if ee, ok := err.(*exec.ExitError); ok {
				job.exitCode = ee.ExitCode()
			} else {
				job.exitCode = -1
			}
			job.errText = err.Error()
		}
	}()
	return fmt.Sprintf("started background job_id=%s", job.ID), nil
}

func (jm *JobManager) Poll(jobID string) (string, error) {
	jm.mu.Lock()
	job, ok := jm.jobs[jobID]
	jm.mu.Unlock()
	if !ok {
		return "", fmt.Errorf("unknown job_id %q", jobID)
	}
	job.mu.Lock()
	defer job.mu.Unlock()
	status := "running"
	if job.done {
		status = fmt.Sprintf("exited(%d)", job.exitCode)
	}
	return fmt.Sprintf("job_id=%s status=%s\n%s", job.ID, status, job.buf.String()), nil
}

type lockedWriter struct {
	mu  *sync.Mutex
	buf *bytes.Buffer
}

func (w *lockedWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.buf.Write(p)
}

// RunBash runs bash -lc in a dedicated process group and kills -pgid on cancellation or timeout.
func RunBash(ctx context.Context, workspace, cwd, command string, timeoutSec int, onOutput func(string)) (string, error) {
	if timeoutSec <= 0 {
		timeoutSec = 60
	}
	runCtx, cancel := context.WithTimeout(ctx, time.Duration(timeoutSec)*time.Second)
	defer cancel()

	dir := workspace
	if cwd != "" {
		dir = resolvePath(workspace, cwd)
	}
	return runProcessGroup(runCtx, dir, nil, nil, onOutput, "bash", "-lc", command)
}

// RunExecTool executes a custom config/tools/*.json exec handler with JSON stdin and TOOL_ARG_* env vars.
func RunExecTool(ctx context.Context, workspace, configDir string, spec config.ToolSpec, argsJSON json.RawMessage) (string, error) {
	timeout := spec.TimeoutSec
	if timeout <= 0 {
		timeout = 30
	}
	runCtx, cancel := context.WithTimeout(ctx, time.Duration(timeout)*time.Second)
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
	runCtx, cancel := context.WithTimeout(ctx, time.Duration(timeout)*time.Second)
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
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", err
	}
	if resp.StatusCode >= 400 {
		return "", fmt.Errorf("http tool status %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	return string(body), nil
}

func runProcessGroup(ctx context.Context, dir string, env []string, stdin []byte, onOutput func(string), name string, args ...string) (string, error) {
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	if env != nil {
		cmd.Env = env
	}
	if stdin != nil {
		cmd.Stdin = bytes.NewReader(stdin)
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}

	pr, pw, err := os.Pipe()
	if err != nil {
		return "", err
	}
	cmd.Stdout = pw
	cmd.Stderr = pw

	if err := cmd.Start(); err != nil {
		pr.Close()
		pw.Close()
		return "", err
	}
	pw.Close()

	pgid := cmd.Process.Pid
	doneKill := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			_ = syscall.Kill(-pgid, syscall.SIGKILL)
		case <-doneKill:
		}
	}()

	var out bytes.Buffer
	buf := make([]byte, 4096)
	for {
		n, rerr := pr.Read(buf)
		if n > 0 {
			chunk := string(buf[:n])
			out.WriteString(chunk)
			if onOutput != nil {
				onOutput(chunk)
			}
		}
		if rerr != nil {
			break
		}
	}
	pr.Close()

	waitErr := cmd.Wait()
	close(doneKill)

	if ctx.Err() != nil {
		return out.String(), fmt.Errorf("command interrupted: %w", ctx.Err())
	}
	if waitErr != nil {
		return fmt.Sprintf("%s\n[exit error: %v]", out.String(), waitErr), nil
	}
	return out.String(), nil
}
