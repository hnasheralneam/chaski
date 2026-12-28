package tools

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLastMatchesTheEndOfTheOutput(t *testing.T) {
	for _, tc := range []struct {
		name, in string
		limit, n int
	}{
		{"short", "hello", 100, 10},
		{"exact", "0123456789", 100, 10},
		{"long", strings.Repeat("a", 50) + "end", 100, 10},
		{"cut inside a character", "xx" + strings.Repeat("é", 20), 100, 5},
		{"dropped, still short", strings.Repeat("b", 30), 5, 200},
	} {
		b := &tailBuffer{limit: tc.limit}
		_, _ = b.Write([]byte(tc.in))
		if tc.limit < len(tc.in) {
			b.setLimit(tc.limit)
		}
		if got, want := b.Last(tc.n), tail(b.String(), tc.n); got != want {
			t.Errorf("%s: got %q, want %q", tc.name, got, want)
		}
	}
}

func TestSpillPathCanBeReadFromAnotherFolder(t *testing.T) {
	workspace, own := t.TempDir(), t.TempDir()
	m := NewSpillManager(workspace, nil)
	long := strings.Repeat("line\n", 5000)
	if res := m.Cap(context.Background(), long); filepath.IsAbs(res.SpillPath) {
		t.Errorf("path in the workspace itself is %q, want it relative", res.SpillPath)
	}
	res := m.CapFor(context.Background(), own, long)
	raw, err := os.ReadFile(resolvePath(own, res.SpillPath))
	if err != nil || string(raw) != long {
		t.Fatalf("read %q from %s: %v", res.SpillPath, own, err)
	}
	if !strings.Contains(res.Text, res.SpillPath) {
		t.Error("the text does not name the path")
	}
}
