package tools

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"chaski/internal/config"
)

// A command tool that says which file it writes gets the same record and undo as write and edit.
func TestExecToolThatWritesAFileCanBeUndone(t *testing.T) {
	r, ec := newTestRegistry(t, t.TempDir())
	path := filepath.Join(ec.Workspace, "a.bin")
	spec := config.ToolSpec{Name: "put", Handler: "exec", Writes: "path", Command: []string{"sh", "-c", `printf 'x\0%s' "$TOOL_ARG_V" > "$TOOL_ARG_PATH"; echo "set $TOOL_ARG_V"`}}
	run := func(args string) Result {
		t.Helper()
		res, err := r.Execute(context.Background(), ec, spec, json.RawMessage(args))
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	first := run(`{"path":"a.bin","v":"1"}`)
	if first.Change == nil || first.Change.Before != "" || first.Change.Path != path || first.Change.Diff != "set 1\n" {
		t.Fatalf("change = %+v", first.Change)
	}
	if again := run(`{"path":"a.bin","v":"1"}`); again.Change != nil {
		t.Fatalf("an unchanged file counts as changed: %+v", again.Change)
	}
	second := run(`{"path":"a.bin","v":"2"}`)
	if err := r.Undo(*second.Change); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(path); string(got) != "x\x001" {
		t.Fatalf("after undo the file holds %q", got)
	}
	if _, err := r.Execute(context.Background(), ec, spec, json.RawMessage(`{"v":"3"}`)); err == nil {
		t.Fatal("a call without its path ran")
	}
}
