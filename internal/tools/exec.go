package tools

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"

	"chaski/internal/config"
	"chaski/internal/procs"
	"chaski/internal/store"
)

// maxErrorText bounds the output quoted in an error, which skips the size cap for results.
const maxErrorText = 4000

func withTimeout(ctx context.Context, seconds int) (context.Context, context.CancelFunc) {
	d := time.Duration(seconds) * time.Second
	return context.WithTimeoutCause(ctx, d, fmt.Errorf("timed out after %s", d))
}

type executeArgs struct {
	Machine         string `json:"machine"`
	Command         string `json:"command"`
	Cwd             string `json:"cwd"`
	TimeoutSec      int    `json:"timeout_sec"`
	RunInBackground bool   `json:"run_in_background"`
	JobID           string `json:"job_id"`
	Kill            bool   `json:"kill"`
	// Credentials names saved credentials whose fields the command gets as environment variables.
	Credentials []string `json:"credentials"`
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
	env, err := r.cfg.CredentialEnv(a.Credentials)
	if err != nil {
		return Output{}, err
	}
	started := time.Now()
	var beforeDocs docSnapshot
	if a.Machine == "" && !a.RunInBackground {
		beforeDocs = r.snapshotDocuments(ec.Workspace)
	}
	var job *Job
	if a.Machine != "" {
		session := ec.deviceSession()
		computer, e := r.Computers.Lookup(session, a.Machine)
		if e != nil {
			return Output{}, e
		}
		label := fmt.Sprintf("[%s] %s", computer.Name, a.Command)
		job, err = r.Jobs.startDesktop(ec.SessionID, label, ec.OnOutput, func(ctx context.Context, w io.Writer) error {
			return computer.Run(ctx, session, a.Machine, a.Command, a.Cwd, env, w)
		})
	} else {
		job, err = r.Jobs.Start(ec.SessionID, dir, a.Command, env, ec.OnOutput)
	}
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
	if a.Machine != "" {
		return Output{Text: "[machine=" + a.Machine + "]\n" + job.text()}, nil
	}
	shown := r.writtenDocument(ec.Workspace, started)
	var change *FileChange
	if shown != "" {
		if data, readErr := os.ReadFile(shown); readErr == nil {
			before, hadBytes := beforeDocs.data[shown]
			existed := beforeDocs.existed[shown]
			// Never record an empty Before for a file that already existed (or Undo would delete it).
			if !existed || hadBytes {
				change = &FileChange{Path: shown}
				if hadBytes && r.blobs != nil {
					if sha, putErr := r.blobs.Put(ctx, before, "application/octet-stream"); putErr == nil {
						change.Before = sha
					} else {
						change = nil
					}
				}
				if change != nil {
					change.describe(before, data)
					change.After = ""
					if r.blobs != nil {
						if sha, putErr := r.blobs.Put(ctx, data, "application/octet-stream"); putErr == nil {
							change.After = sha
						}
					}
					if change.Before != "" && change.Before == change.After {
						change = nil
					}
				}
			}
		}
	}
	return Output{Text: job.text(), Shown: shown, Change: change}, nil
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

// RunExecTool runs an exec handler with JSON stdin and TOOL_ARG_* variables, and with a plugin's own variables in env.
func RunExecTool(ctx context.Context, workspace, configDir string, spec config.ToolSpec, args json.RawMessage, env []string) (string, error) {
	ctx, cancel := withTimeout(ctx, cmp.Or(max(spec.TimeoutSec, 0), 30))
	defer cancel()
	bin, env := execCommand(configDir, spec, args, env)
	return runProcessGroup(ctx, workspace, env, args, nil, bin, spec.Command[1:]...)
}

// RunAction runs a plugin tool for the plugin's own UI. Unlike the model, code wants standard output alone, and an
// error when the command fails.
func RunAction(ctx context.Context, workspace, configDir string, spec config.ToolSpec, args json.RawMessage, env []string) (string, error) {
	switch spec.Handler {
	case "exec":
	case "http":
		return RunHTTPTool(ctx, spec, args, env)
	default:
		return "", fmt.Errorf("unsupported tool handler %q", spec.Handler)
	}
	ctx, cancel := withTimeout(ctx, cmp.Or(max(spec.TimeoutSec, 0), 30))
	defer cancel()
	bin, env := execCommand(configDir, spec, args, env)
	stdout, stderr := &tailBuffer{limit: maxCommandOutput}, &tailBuffer{limit: maxErrorText}
	err := startProcessGroup(ctx, workspace, env, args, stdout, stderr, bin, spec.Command[1:]...)
	switch {
	case ctx.Err() != nil:
		return "", fmt.Errorf("command stopped: %w", context.Cause(ctx))
	case err != nil && !errors.Is(err, exec.ErrWaitDelay):
		if why := strings.TrimSpace(cmp.Or(strings.TrimSpace(stderr.String()), stdout.String())); why != "" {
			return "", fmt.Errorf("%s (%w)", store.Truncate(why, maxErrorText), err)
		}
		return "", err
	}
	return stdout.String(), nil
}

// execCommand returns the program and environment of an exec handler. Relative programs start at the folder of the
// tool's JSON file.
func execCommand(configDir string, spec config.ToolSpec, args json.RawMessage, extra []string) (string, []string) {
	bin := spec.Command[0]
	if strings.HasPrefix(bin, "./") || strings.HasPrefix(bin, "../") {
		bin = filepath.Join(cmp.Or(spec.BaseDir, filepath.Join(configDir, "tools")), bin)
	}
	env := append(os.Environ(), extra...)
	var argMap map[string]any
	if err := json.Unmarshal(args, &argMap); err == nil {
		for k, v := range argMap {
			switch val := v.(type) {
			case string, float64, bool:
				env = append(env, fmt.Sprintf("TOOL_ARG_%s=%v", strings.ToUpper(k), val))
			}
		}
	}
	return bin, env
}

// RunHTTPTool posts the arguments to an http handler's URL. ${NAME} in a plugin's URL stands for a variable in env.
func RunHTTPTool(ctx context.Context, spec config.ToolSpec, args json.RawMessage, env []string) (string, error) {
	ctx, cancel := withTimeout(ctx, cmp.Or(max(spec.TimeoutSec, 0), 30))
	defer cancel()

	target := spec.URL
	if spec.PluginID != "" {
		var err error
		if target, err = expandVars(target, env); err != nil {
			return "", err
		}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target, bytes.NewReader(args))
	if err != nil {
		return "", withoutURL(err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", withoutURL(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxCommandOutput))
	if err != nil {
		return "", err
	}
	if resp.StatusCode >= 400 {
		return "", fmt.Errorf("http tool status %d: %s", resp.StatusCode, store.Truncate(strings.TrimSpace(string(body)), maxErrorText))
	}
	return string(body), nil
}

var varPattern = regexp.MustCompile(`\$\{(\w+)\}`)

// expandVars leaves other uses of $ alone, since they are common in query strings.
func expandVars(text string, env []string) (string, error) {
	var missing string
	out := varPattern.ReplaceAllStringFunc(text, func(ref string) string {
		name := ref[2 : len(ref)-1]
		for _, kv := range env {
			if k, v, _ := strings.Cut(kv, "="); k == name {
				return v
			}
		}
		missing = cmp.Or(missing, name)
		return ""
	})
	if missing != "" {
		return "", fmt.Errorf("%s is not set, or not listed under env in plugin.json", missing)
	}
	return out, nil
}

// withoutURL drops the address from an HTTP error, because it may contain a token.
func withoutURL(err error) error {
	if ue, ok := errors.AsType[*url.Error](err); ok {
		return fmt.Errorf("http tool request failed: %w", ue.Err)
	}
	return err
}

// startProcessGroup runs a command to its end and kills everything it started when ctx ends.
func startProcessGroup(ctx context.Context, dir string, env []string, stdin []byte, stdout, stderr io.Writer, name string, args ...string) error {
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
	cmd.Stdout, cmd.Stderr = stdout, stderr
	if err := cmd.Start(); err != nil {
		return err
	}
	defer procs.Track(cmd)()
	err := cmd.Wait()
	if errors.Is(err, exec.ErrWaitDelay) && cmd.Process != nil {
		// Kill orphaned children left holding stdout/stderr open.
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
	return err
}

// runProcessGroup returns standard output and errors as one text, with a failing exit status noted at its end.
func runProcessGroup(ctx context.Context, dir string, env []string, stdin []byte, onOutput func(string), name string, args ...string) (string, error) {
	text, _, err := runProcessGroupStatus(ctx, dir, env, stdin, onOutput, name, args...)
	return text, err
}

// runProcessGroupStatus is like runProcessGroup and also returns the raw *exec.ExitError (if any).
func runProcessGroupStatus(ctx context.Context, dir string, env []string, stdin []byte, onOutput func(string), name string, args ...string) (string, *exec.ExitError, error) {
	out := &tailBuffer{limit: maxCommandOutput, onWrite: onOutput}
	err := startProcessGroup(ctx, dir, env, stdin, out, out, name, args...)
	text := out.String()
	exit, exited := errors.AsType[*exec.ExitError](err)
	switch {
	case ctx.Err() != nil:
		return text, nil, fmt.Errorf("command stopped: %w", context.Cause(ctx))
	case errors.Is(err, exec.ErrWaitDelay):
		return text + "\n[A background process is still attached; use run_in_background for long-running commands.]", nil, nil
	case exited:
		return fmt.Sprintf("%s\n[exit error: %v]", text, exit), exit, nil
	}
	return text, nil, err
}
