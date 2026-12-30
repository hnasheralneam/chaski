//go:build windows

package schedule

import (
	"context"
	"os/exec"
	"time"
)

func shellCommand(ctx context.Context, dir, command string) (*exec.Cmd, func(*exec.Cmd) func()) {
	cmd := exec.CommandContext(ctx, "cmd", "/C", command)
	cmd.Dir = dir
	cmd.WaitDelay = time.Second
	return cmd, func(*exec.Cmd) func() { return func() {} }
}
