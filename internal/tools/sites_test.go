package tools

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"chaski/internal/config"
	"chaski/internal/store/storetest"
)

func TestAgentPublishesVersionsAndGoesBack(t *testing.T) {
	cfg := &config.Config{Workspace: config.WorkspaceConfig{Path: t.TempDir()}}
	r := NewRegistry(cfg, storetest.New(t), nil, nil)
	dir := filepath.Join(cfg.Workspace.Path, "demo")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	index := filepath.Join(dir, "index.html")
	call := func(tool, args, want string) {
		t.Helper()
		out, err := r.builtins[tool](context.Background(), ExecContext{}, []byte(args))
		if err != nil || !strings.Contains(out.Text, want) {
			t.Fatalf("%s = %q, %v; want %q", tool, out.Text, err, want)
		}
	}
	for i, text := range []string{"one", "two"} {
		if err := os.WriteFile(index, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		call("site_publish", fmt.Sprintf(`{"id":"demo","title":"Demo","root_dir":%q,"note":"Wrote %s"}`, dir, text), fmt.Sprintf(`"version": %d`, i+1))
	}
	call("site_versions", `{"id":"demo"}`, `"note": "Wrote one"`)
	call("site_versions", `{"id":"demo"}`, `"current": 2`)
	call("site_versions", `{"id":"demo","restore":1}`, "back at version 1, saved as version 3")
	if raw, err := os.ReadFile(index); err != nil || string(raw) != "one" {
		t.Fatalf("after going back: %q, %v", raw, err)
	}
}
