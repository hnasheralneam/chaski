package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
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
	// an edit still applies next to someone else's change, but replacing everything needs another read
	if _, err := r.runRead(ctx, ec, readArgs{Path: "hello.txt", Limit: 10}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(15 * time.Millisecond)
	if err := os.WriteFile(existing, []byte("external-change\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := r.runEdit(ctx, ec, editArgs{Path: "hello.txt", OldString: "external", NewString: "x"}); err != nil || !strings.Contains(out.Text, "Someone else changed") {
		t.Fatalf("%q %v", out.Text, err)
	}
	if raw, _ := os.ReadFile(existing); string(raw) != "x-change\n" {
		t.Fatalf("file = %q", raw)
	}
	_, gone := r.runEdit(ctx, ec, editArgs{Path: "hello.txt", OldString: "line1", NewString: "x"})
	_, all := r.runEdit(ctx, ec, editArgs{Path: "hello.txt", OldString: "x", NewString: "y", ReplaceAll: true})
	_, write := r.runWrite(ctx, ec, writeArgs{Path: "hello.txt", Content: "clobber"})
	for _, err := range []error{gone, all, write} {
		if err == nil || !strings.Contains(err.Error(), "FS_STALE_VERSION") {
			t.Fatalf("expected FS_STALE_VERSION, got %v", err)
		}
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

// Many agents, each with its own view of the files, change one file and one wiki page at the same time.
func TestSharedFilesKeepEveryChange(t *testing.T) {
	ws := t.TempDir()
	r, _ := newTestRegistry(t, ws)
	ctx := context.Background()
	const agents, rounds = 12, 8
	var body strings.Builder
	for a := range agents {
		fmt.Fprintf(&body, "agent%d=0;\n", a)
	}
	_ = os.WriteFile(filepath.Join(ws, "f"), []byte(body.String()), 0o644)
	_ = os.Symlink("f", filepath.Join(ws, "link"))
	run := func(ec ExecContext, name string, args map[string]any) (string, error) {
		raw, _ := json.Marshal(args)
		res, err := r.Execute(ctx, ec, config.ToolSpec{Name: name, Handler: "builtin"}, raw)
		return res.Text, err
	}
	var wg sync.WaitGroup
	for a := range agents {
		wg.Go(func() {
			ec := ExecContext{SessionID: uuid.New(), Workspace: ws, Observer: NewFileObserver()}
			path := []string{"f", "link"}[a%2]
			for n := range rounds {
				if _, err := run(ec, "edit", map[string]any{"path": path, "old_string": fmt.Sprintf("agent%d=%d;", a, n), "new_string": fmt.Sprintf("agent%d=%d;", a, n+1)}); err != nil {
					t.Error(err)
				}
			}
			// Each adds a line to the page the way models do: by writing all of it again.
			page := ""
			for range 100 {
				_, err := run(ec, "wiki_write", map[string]any{"slug": "team", "content": page + fmt.Sprintf("line of agent %d\n", a)})
				if err == nil {
					return
				}
				_, page, _ = strings.Cut(err.Error(), "\n\n")
			}
			t.Error("the page could not be written")
		})
	}
	wg.Wait()
	raw, _ := os.ReadFile(filepath.Join(ws, "f"))
	page, _ := r.wiki.Read("team")
	for a := range agents {
		if !strings.Contains(string(raw), fmt.Sprintf("agent%d=%d;", a, rounds)) || !strings.Contains(page, fmt.Sprintf("line of agent %d\n", a)) {
			t.Fatalf("a change of agent %d is lost:\n%s\n%s", a, raw, page)
		}
	}
	if len(r.files.locks) != 0 {
		t.Fatal("locks must not pile up")
	}
}

func TestWikiWriteNeedsTheCurrentPage(t *testing.T) {
	r, ec := newTestRegistry(t, t.TempDir())
	run := func(name string, args map[string]any) error {
		raw, _ := json.Marshal(args)
		_, err := r.Execute(context.Background(), ec, config.ToolSpec{Name: name, Handler: "builtin"}, raw)
		return err
	}
	write := func(text string) error { return run("wiki_write", map[string]any{"slug": "p", "content": text}) }
	if err := write("one\n"); err != nil {
		t.Fatal("a new page needs no reading:", err)
	}
	if err := write("two\n"); err != nil {
		t.Fatal("the agent knows what it wrote itself:", err)
	}
	_ = r.wiki.Write("p", strings.Repeat("a long page by the user\n", 500))
	if err := write("three\n"); err == nil || strings.Contains(err.Error(), "by the user") {
		t.Fatalf("a long page must be read first: %v", err)
	}
	if err := write("three\n"); err == nil {
		t.Fatal("being refused is not reading")
	}
	if err := run("wiki_edit", map[string]any{"slug": "p", "old_string": "a long page", "new_string": "x"}); err == nil {
		t.Fatal("an ambiguous edit must be refused")
	}
	if err := run("wiki_edit", map[string]any{"slug": "none", "old_string": "a", "new_string": "x"}); err == nil || !strings.Contains(err.Error(), "existing pages: p") {
		t.Fatalf("%v", err)
	}
	if err := run("wiki_read", map[string]any{"slug": "p.md"}); err != nil {
		t.Fatal(err)
	}
	if err := write("three\n"); err != nil {
		t.Fatal(err)
	}
}
