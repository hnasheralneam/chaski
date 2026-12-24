package tools

import (
	"bytes"
	"context"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestChangesCanBeUndone(t *testing.T) {
	ws := t.TempDir()
	r, ec := newTestRegistry(t, ws)
	ctx := context.Background()
	path := filepath.Join(ws, "a.txt")

	made, err := r.runWrite(ctx, ec, writeArgs{Path: "a.txt", Content: "one\ntwo\n"})
	if err != nil || made.Change == nil || made.Change.Added != 2 || made.Change.Before != "" {
		t.Fatalf("change = %+v, err = %v", made.Change, err)
	}
	edited, err := r.runEdit(ctx, ec, editArgs{Path: "a.txt", OldString: "two", NewString: "2"})
	if err != nil || edited.Change.Added != 1 || edited.Change.Removed != 1 || !strings.Contains(edited.Change.Diff, "-two\n+2\n") {
		t.Fatalf("change = %+v, err = %v", edited.Change, err)
	}
	if err := r.Undo(*made.Change); err != ErrChangedSince {
		t.Fatalf("undoing the older change must be refused, got %v", err)
	}
	if err := r.Undo(*edited.Change); err != nil {
		t.Fatal(err)
	}
	if raw, _ := os.ReadFile(path); string(raw) != "one\ntwo\n" {
		t.Fatalf("content = %q", raw)
	}
	if err := r.Undo(*made.Change); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("undoing a creation must remove the file")
	}
}

func TestReadImagesAndExplainErrors(t *testing.T) {
	ws := t.TempDir()
	t.Setenv("HOME", ws)
	r, ec := newTestRegistry(t, ws)
	ctx := context.Background()
	var buf bytes.Buffer
	_ = png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 3000, 1500)))
	_ = os.WriteFile(filepath.Join(ws, "shot.png"), buf.Bytes(), 0o644)
	_ = os.WriteFile(filepath.Join(ws, "blob.bin"), []byte("a\x00b"), 0o644)

	out, err := r.runRead(ctx, ec, readArgs{Path: "~/shot.png"})
	if err != nil || len(out.Images) != 1 || out.Images[0].Width != 1568 || out.Images[0].Height != 784 {
		t.Fatalf("out = %+v, err = %v", out, err)
	}
	for path, want := range map[string]string{"blob.bin": "binary file", "no/such.txt": "contains: blob.bin, shot.png", ".": "is a directory"} {
		if _, err := r.runRead(ctx, ec, readArgs{Path: path}); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("read %s: %v, want %q", path, err, want)
		}
	}
	_ = r.wiki.Write("user", "x")
	if err := r.explainMissingPage("projects", r.wiki.Delete("projects")); err == nil || !strings.Contains(err.Error(), "existing pages: user") {
		t.Fatalf("err = %v", err)
	}
}
