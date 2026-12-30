package schedule

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"

	"chaski/internal/agent"
)

const (
	commandTimeout   = 10 * time.Minute
	maxCommandOutput = 64 << 10
)

type outputTail struct {
	mu   sync.Mutex
	data []byte
}

func (b *outputTail) Write(p []byte) (int, error) {
	b.mu.Lock()
	b.data = append(b.data, p...)
	if len(b.data) > 2*maxCommandOutput {
		b.data = append([]byte(nil), b.data[len(b.data)-maxCommandOutput:]...)
	}
	b.mu.Unlock()
	return len(p), nil
}

func (b *outputTail) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.data) > maxCommandOutput {
		return string(b.data[len(b.data)-maxCommandOutput:])
	}
	return string(b.data)
}

func runCommand(parent context.Context, dir, command string) (status, summary string) {
	ctx, cancel := context.WithTimeout(parent, commandTimeout)
	defer cancel()

	var buf outputTail
	cmd, cleanup := shellCommand(ctx, dir, command)
	cmd.Stdout = &buf
	cmd.Stderr = &buf

	if err := cmd.Start(); err != nil {
		if parent.Err() != nil {
			return "stopped", "The server stopped during this run."
		}
		return agent.TurnFailed, err.Error()
	}
	untrack := cleanup(cmd)
	err := cmd.Wait()
	untrack()

	out := strings.TrimSpace(buf.String())
	if parent.Err() != nil {
		return "stopped", "The server stopped during this run."
	}
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return agent.TurnFailed, formatCommandFailure("command timed out after "+commandTimeout.String(), out)
	}
	if err != nil {
		return agent.TurnFailed, formatCommandFailure(err.Error(), out)
	}
	return agent.TurnOK, out
}

func formatCommandFailure(reason, out string) string {
	if out == "" {
		return reason
	}
	return out + "\n" + reason
}
