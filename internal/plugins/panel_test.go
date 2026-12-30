package plugins

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestPluginWithAPanel(t *testing.T) {
	const tool = `{"name":"show","description":"Show","handler":"exec","command":["true"],"panel":true}`
	const both = `{"name":"show","description":"Show","handler":"exec","command":["true"],"panel":true,"shows":"path"}`
	for name, tc := range map[string]struct{ manifest, page, tool, problem string }{
		"works":              {`{"name":"P","panel":true}`, "<p>hi</p>", tool, ""},
		"no page":            {`{"name":"P","panel":true}`, "", "", "panel needs a page"},
		"tool without panel": {`{"name":"P"}`, "<p>hi</p>", tool, `needs "panel": true`},
		"panel and file":     {`{"name":"P","panel":true}`, "<p>hi</p>", both, "not both"},
	} {
		t.Run(name, func(t *testing.T) {
			home := t.TempDir()
			dir := filepath.Join(home, "plugins", "p")
			writeFile(t, filepath.Join(dir, "plugin.json"), tc.manifest, 0o644)
			if tc.page != "" {
				writeFile(t, filepath.Join(dir, "ui", "index.html"), tc.page, 0o644)
			}
			if tc.tool != "" {
				writeFile(t, filepath.Join(dir, "tools", "show.json"), tc.tool, 0o644)
			}
			m, err := New(home)
			if err != nil {
				t.Fatal(err)
			}
			got := listed(t, m)[0]
			if tc.problem == "" && (got.Error != "" || !got.Panel) || !strings.Contains(got.Error, tc.problem) {
				t.Fatalf("panel = %v, error = %q, want %q", got.Panel, got.Error, tc.problem)
			}
		})
	}
}
