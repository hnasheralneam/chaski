package tools

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"chaski/internal/blobs"
	"chaski/internal/config"
	"chaski/internal/store/storetest"
	"chaski/internal/wiki"

	"github.com/google/uuid"
)

func newTestRegistry(t *testing.T, ws string) (*Registry, ExecContext) {
	t.Helper()
	st := storetest.New(t)
	w, err := wiki.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	r := NewRegistry(&config.Config{Workspace: config.WorkspaceConfig{Path: ws}}, st, w, blobs.New(t.TempDir(), st))
	t.Cleanup(r.Close)
	return r, ExecContext{SessionID: uuid.New(), Workspace: ws, Observer: NewFileObserver()}
}

func TestFileSafetyCASAndSpill(t *testing.T) {
	ws := t.TempDir()
	r, ec := newTestRegistry(t, ws)
	ctx := context.Background()
	existing := filepath.Join(ws, "hello.txt")
	if err := os.WriteFile(existing, []byte("line1\nline2\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// write must refuse overwriting an unread existing file
	if _, err := r.runWrite(ctx, ec, writeArgs{Path: "hello.txt", Content: "clobber"}); err == nil {
		t.Fatalf("expected write refusal for unread existing file")
	}
	// edit works even without prior read
	if _, err := r.runEdit(ctx, ec, editArgs{Path: "hello.txt", OldString: "line2", NewString: "line2-edited"}); err != nil {
		t.Fatalf("edit should succeed without prior read: %v", err)
	}
	// read records observation; subsequent external change triggers FS_STALE_VERSION
	if _, err := r.runRead(ctx, ec, readArgs{Path: "hello.txt", Limit: 10}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(15 * time.Millisecond)
	if err := os.WriteFile(existing, []byte("external-change\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := r.runEdit(ctx, ec, editArgs{Path: "hello.txt", OldString: "external", NewString: "x"}); err == nil || !strings.Contains(err.Error(), "FS_STALE_VERSION") {
		t.Fatalf("expected FS_STALE_VERSION, got %v", err)
	}

	// spill manager truncates >12KB output and writes spill file
	sm := NewSpillManager(ws, nil)
	big := strings.Repeat("abcdefghij\n", 1500)
	res := sm.Cap(context.Background(), big)
	if !res.Spilled || !strings.Contains(res.Text, ".chaski/spills/") {
		t.Fatalf("expected spilled output, got %+v", res)
	}
	if _, err := os.Stat(filepath.Join(ws, res.SpillPath)); err != nil {
		t.Fatalf("spill file missing: %v", err)
	}
}

func TestExecuteInterruptKillsProcessGroup(t *testing.T) {
	ws := t.TempDir()
	pidFile := filepath.Join(ws, "child.pid")
	r, ec := newTestRegistry(t, ws)
	ctx, cancel := context.WithCancel(context.Background())
	ec.OnOutput = func(chunk string) {
		if strings.Contains(chunk, "READY") {
			cancel()
		}
	}

	_, err := r.runExecute(ctx, ec, executeArgs{Command: "sleep 30 & echo $! > child.pid; echo READY; wait", TimeoutSec: 10})
	if err == nil {
		t.Fatalf("expected cancellation error")
	}
	time.Sleep(100 * time.Millisecond)
	raw, err := os.ReadFile(pidFile)
	if err != nil {
		t.Fatalf("expected child.pid to be written: %v", err)
	}
	var pid int
	if err := json.Unmarshal(raw, &pid); err != nil {
		t.Fatalf("parse child pid %q: %v", string(raw), err)
	}
	if err := syscall.Kill(pid, 0); err == nil {
		t.Fatalf("orphan child process %d is still alive after -pgid kill", pid)
	}
}

func TestCustomExecTool(t *testing.T) {
	ws := t.TempDir()
	cfgDir := t.TempDir()
	binDir := filepath.Join(cfgDir, "tools", "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatal(err)
	}
	script := "#!/usr/bin/env bash\necho \"env=$TOOL_ARG_NAME stdin=$(cat)\"\n"
	scriptPath := filepath.Join(binDir, "echo_tool.sh")
	if err := os.WriteFile(scriptPath, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	spec := config.ToolSpec{
		Name:       "echo_tool",
		Handler:    "exec",
		Command:    []string{"./bin/echo_tool.sh"},
		TimeoutSec: 5,
	}
	out, err := RunExecTool(context.Background(), ws, cfgDir, spec, json.RawMessage(`{"name":"chaski"}`), nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "env=chaski") || !strings.Contains(out, `stdin={"name":"chaski"}`) {
		t.Fatalf("unexpected custom exec output: %q", out)
	}
}
