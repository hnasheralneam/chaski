//go:build !windows

package schedule

import (
	"context"
	"os/exec"
	"syscall"
	"time"

	"chaski/internal/procs"
)

func shellCommand(ctx context.Context, dir, command string) (*exec.Cmd, func(*exec.Cmd) func()) {
	cmd := exec.CommandContext(ctx, "sh", "-c", command)
	cmd.Dir = dir
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
	cmd.WaitDelay = time.Second
	return cmd, procs.Track
}
