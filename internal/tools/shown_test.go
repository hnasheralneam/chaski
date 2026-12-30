package tools

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"chaski/internal/config"
)

func TestCommandsShowTheDocumentTheyWrote(t *testing.T) {
	r, ec := newTestRegistry(t, t.TempDir())
	old := filepath.Join(ec.Workspace, "old.pdf")
	if err := os.WriteFile(old, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	hourAgo := time.Now().Add(-time.Hour)
	if err := os.Chtimes(old, hourAgo, hourAgo); err != nil {
		t.Fatal(err)
	}
	run := func(command string) string {
		t.Helper()
		args, _ := json.Marshal(map[string]string{"command": command})
		res, err := r.Execute(context.Background(), ec, config.ToolSpec{Name: "execute", Handler: "builtin"}, args)
		if err != nil {
			t.Fatal(err)
		}
		return res.Shown
	}
	if got := run("echo x > a.pdf"); got != "" {
		t.Fatalf("shown without a plugin that opens it: %q", got)
	}
	time.Sleep(20 * time.Millisecond)
	r.Opens = func() []string { return []string{".pdf", ".xlsx", ".deck.html"} }
	for command, want := range map[string]string{
		"cat old.pdf": "",
		"mkdir -p .cache node_modules && echo x > .cache/a.pdf && echo x > node_modules/a.pdf && echo x > notes.txt": "",
		"mkdir -p out && echo x > out/Book.XLSX": filepath.Join(ec.Workspace, "out", "Book.XLSX"),
		"echo x > pitch.deck.html":               filepath.Join(ec.Workspace, "pitch.deck.html"),
	} {
		time.Sleep(20 * time.Millisecond)
		if got := run(command); got != want {
			t.Errorf("%s: shown = %q, want %q", command, got, want)
		}
	}
}

func TestToolThatShowsAFile(t *testing.T) {
	r, ec := newTestRegistry(t, t.TempDir())
	spec := config.ToolSpec{Name: "show", Handler: "exec", Shows: "path", Command: []string{"sh", "-c", `test -f "$TOOL_ARG_PATH"`}}
	args := json.RawMessage(`{"path":"a.pdf"}`)
	if res, err := r.Execute(context.Background(), ec, spec, args); err == nil || res.Shown != "" {
		t.Fatalf("a missing file is shown: %q, %v", res.Shown, err)
	}
	path := filepath.Join(ec.Workspace, "a.pdf")
	if err := os.WriteFile(path, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if res, err := r.Execute(context.Background(), ec, spec, args); err != nil || res.Shown != path {
		t.Fatalf("shown = %q, %v", res.Shown, err)
	}
}

func TestPluginToolOpensItsPanel(t *testing.T) {
	r, ec := newTestRegistry(t, t.TempDir())
	spec := config.ToolSpec{Name: "pick", Handler: "exec", Panel: true, PluginID: "palette", Command: []string{"sh", "-c", `test "$TOOL_ARG_COLOR" = red`}}
	if res, err := r.Execute(context.Background(), ec, spec, json.RawMessage(`{"color":"blue"}`)); err == nil || res.Panel != nil {
		t.Fatalf("a failed call opens a panel: %+v, %v", res.Panel, err)
	}
	args := `{"color":"red"}`
	res, err := r.Execute(context.Background(), ec, spec, json.RawMessage(args))
	if err != nil || res.Panel == nil || res.Panel.Plugin != "palette" || string(res.Panel.Args) != args {
		t.Fatalf("panel = %+v, %v", res.Panel, err)
	}
	// The user's own tools have no page to open.
	spec.PluginID = ""
	if res, err := r.Execute(context.Background(), ec, spec, json.RawMessage(args)); err != nil || res.Panel != nil {
		t.Fatalf("panel = %+v, %v", res.Panel, err)
	}
}
