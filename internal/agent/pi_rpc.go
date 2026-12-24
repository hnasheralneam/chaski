package agent

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"chaski/internal/store"

	"github.com/google/uuid"
)

type piRPCEvent struct {
	Type    string `json:"type"`
	Text    string `json:"text,omitempty"`
	Delta   string `json:"delta,omitempty"`
	Tool    string `json:"tool,omitempty"`
	Summary string `json:"summary,omitempty"`
	Error   string `json:"error,omitempty"`
}

// RunPiAgent spawns Pi CLI in strict JSONL RPC mode, streams events, and waits for agent_settled.
func (m *Manager) RunPiAgent(ctx context.Context, sessionID uuid.UUID, argsJSON json.RawMessage) (string, error) {
	var a struct {
		Prompt     string `json:"prompt"`
		Cwd        string `json:"cwd"`
		ModelAlias string `json:"model_alias"`
	}
	if err := json.Unmarshal(argsJSON, &a); err != nil {
		return "", err
	}
	if strings.TrimSpace(a.Prompt) == "" {
		return "", fmt.Errorf("pi_agent prompt is required")
	}

	sess, err := m.store.GetSession(ctx, sessionID)
	if err != nil {
		return "", err
	}
	cwd := sess.WorkspacePath
	if a.Cwd != "" {
		if filepath.IsAbs(a.Cwd) {
			cwd = filepath.Clean(a.Cwd)
		} else {
			cwd = filepath.Clean(filepath.Join(sess.WorkspacePath, a.Cwd))
		}
	}

	alias := a.ModelAlias
	if alias == "" {
		alias = m.cfg.Pi.ModelAlias
	}
	_, modelCfg, err := m.cfg.ResolveModel(alias)
	if err != nil {
		return "", err
	}

	cmd := exec.Command(m.cfg.Pi.Binary, "--mode", "rpc", "--no-session", "--provider", m.cfg.Pi.Provider, "--model", modelCfg.Model)
	cmd.Dir = cwd
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}

	stdin, err := cmd.StdinPipe()
	if err != nil {
		return "", err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return "", err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return "", err
	}
	if err := cmd.Start(); err != nil {
		return "", fmt.Errorf("start pi rpc: %w", err)
	}

	pgid := cmd.Process.Pid
	doneCancel := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			_, _ = io.WriteString(stdin, "{\"type\":\"abort\"}\n")
			time.Sleep(100 * time.Millisecond)
			_ = syscall.Kill(-pgid, syscall.SIGKILL)
		case <-doneCancel:
		}
	}()

	promptLine, _ := json.Marshal(map[string]any{"type": "prompt", "message": a.Prompt})
	if _, err := stdin.Write(append(promptLine, '\n')); err != nil {
		close(doneCancel)
		_ = syscall.Kill(-pgid, syscall.SIGKILL)
		return "", err
	}

	var stderrBuf strings.Builder
	go func() { _, _ = io.Copy(&stderrBuf, stderr) }()

	var output strings.Builder
	settled := false
	sc := bufio.NewScanner(stdout)
	sc.Buffer(make([]byte, 64*1024), 4*1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var ev piRPCEvent
		if err := json.Unmarshal([]byte(line), &ev); err != nil {
			continue
		}
		m.emitPiEvent(sessionID, ev)
		if ev.Delta != "" {
			output.WriteString(ev.Delta)
		}
		if ev.Text != "" {
			output.WriteString(ev.Text)
		}
		if ev.Summary != "" {
			output.WriteString(ev.Summary)
		}
		if ev.Type == "agent_settled" {
			settled = true
			break
		}
	}

	_ = stdin.Close()
	_ = cmd.Wait()
	close(doneCancel)

	if ctx.Err() != nil {
		return "", fmt.Errorf("pi_agent interrupted: %w", ctx.Err())
	}
	if !settled && output.Len() == 0 && stderrBuf.Len() > 0 {
		return "", fmt.Errorf("pi_agent exited before agent_settled: %s", strings.TrimSpace(stderrBuf.String()))
	}

	result := strings.TrimSpace(output.String())
	if gitSummary := collectGitSummary(cwd); gitSummary != "" {
		result += "\n\n" + gitSummary
	}
	return result, nil
}

func (m *Manager) emitPiEvent(sessionID uuid.UUID, ev piRPCEvent) {
	_, _ = m.store.AppendEvent(context.Background(), sessionID, store.EventInput{
		Kind:       store.KindPiEvent,
		Source:     "subagent",
		Payload:    ev,
		SearchText: ev.Type + " " + ev.Tool + " " + ev.Text + " " + ev.Summary,
	})
	m.Broadcast(StreamEvent{
		Type:      "pi_event",
		SessionID: sessionID.String(),
		ToolName:  ev.Tool,
		Status:    ev.Type,
		Delta:     ev.Delta + ev.Text + ev.Summary,
	})
}

func collectGitSummary(cwd string) string {
	statusOut, err := exec.Command("git", "-C", cwd, "status", "-sb").Output()
	if err != nil {
		return ""
	}
	diffOut, _ := exec.Command("git", "-C", cwd, "diff", "--stat").Output()
	var b strings.Builder
	b.WriteString("git status:\n")
	b.Write(statusOut)
	if len(diffOut) > 0 {
		b.WriteString("\ngit diff --stat:\n")
		b.Write(diffOut)
	}
	return strings.TrimSpace(b.String())
}
