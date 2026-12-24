package tools

import (
	"os"
	"path/filepath"
	"testing"
)

func TestNearImage(t *testing.T) {
	root := t.TempDir()
	put := func(name string) string {
		p := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	hero := put("turbofan/hero.png")
	put("a/plot.png")
	b := put("b/plot.png")
	put(".cache/only-hidden.png")
	put("notes.txt")

	for path, want := range map[string]string{
		"hero.png":        hero,
		"img/HERO.png":    hero,
		"b/plot.png":      b,
		"plot.png":        "", // two fit equally well
		"only-hidden.png": "",
		"other/notes.txt": "",
		"gone.png":        "",
	} {
		if got, _ := NearImage(root, filepath.Join(root, "missing", path)); got != want {
			t.Errorf("%s: got %q, want %q", path, got, want)
		}
	}
	if _, similar := NearImage(root, filepath.Join(root, "plot.png")); len(similar) != 2 {
		t.Errorf("similar = %v", similar)
	}
}
