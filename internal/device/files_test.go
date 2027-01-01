package device

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRemotePathHelpers(t *testing.T) {
	if !IsAbsPath("/Users/alice/notes") {
		t.Fatal("expected unix path to be absolute")
	}
	if !IsAbsPath(`C:\Users\alice\notes`) || !IsAbsPath("D:/work") || !IsAbsPath(`\\server\share\dir`) {
		t.Fatal("expected windows paths to be absolute")
	}
	if IsAbsPath("relative/path.txt") {
		t.Fatal("expected relative path not to be absolute")
	}
	if !WithinFolder("/Users/alice/notes", "/Users/alice/notes/sub/a.md") {
		t.Fatal("expected child inside unix folder")
	}
	if WithinFolder("/Users/alice/notes", "/Users/alice/notes2/a.md") {
		t.Fatal("prefix collision should not match")
	}
	if !WithinFolder(`C:\Users\Alice\Docs`, `c:/users/alice/docs/report.txt`) {
		t.Fatal("expected case-insensitive windows containment")
	}
	if got := JoinRemotePath(`C:\Users\Alice\Docs`, "sub/a.txt"); got != `C:\Users\Alice\Docs\sub\a.txt` {
		t.Fatalf("JoinRemotePath windows = %q", got)
	}
	if got := JoinRemotePath("/home/alice/docs/", "sub/a.txt"); got != "/home/alice/docs/sub/a.txt" {
		t.Fatalf("JoinRemotePath unix = %q", got)
	}
	if got := CleanRemotePath(`C:/Users//Alice\Docs\`); got != `C:\Users\Alice\Docs` {
		t.Fatalf("CleanRemotePath windows = %q", got)
	}
}

func TestIsWithinLocalSymlinkEscape(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	secret := filepath.Join(outside, "secret.txt")
	if err := os.WriteFile(secret, []byte("top secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	inside := filepath.Join(root, "note.txt")
	if err := os.WriteFile(inside, []byte("ok"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "escape.txt")
	if err := os.Symlink(secret, link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if !IsWithinLocal(root, inside) {
		t.Fatal("expected inside file to be allowed")
	}
	if IsWithinLocal(root, secret) {
		t.Fatal("expected outside file to be rejected")
	}
	if IsWithinLocal(root, link) {
		t.Fatal("expected symlink escaping root to be rejected")
	}
}

func TestListReadGlobGrep(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".git", "HEAD"), []byte("ref: refs/heads/main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "README.md"), []byte("line1\nneedle here\nline3\nline4\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "sub", "data.txt"), []byte("alpha\nbeta needle\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "bin.dat"), []byte{0, 1, 2, 3}, 0o644); err != nil {
		t.Fatal(err)
	}

	listing, err := ListDir(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(listing.Entries) < 4 || !listing.Entries[0].IsDir {
		t.Fatalf("expected directories sorted first, got %+v", listing.Entries)
	}

	res, err := ReadFile(FileReadRequest{Path: filepath.Join(root, "README.md"), Offset: 2, Limit: 2})
	if err != nil {
		t.Fatal(err)
	}
	if res.StartLine != 2 || res.Text != "needle here\nline3" || !res.Truncated {
		t.Fatalf("unexpected ReadFile result: %+v", res)
	}

	binRes, err := ReadFile(FileReadRequest{Path: filepath.Join(root, "bin.dat")})
	if err != nil {
		t.Fatal(err)
	}
	if !binRes.Binary {
		t.Fatalf("expected binary file detection, got %+v", binRes)
	}

	globbed, err := Glob(context.Background(), SearchRequest{Root: root, Pattern: "**/*.{md,txt}"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(globbed, "README.md") || !strings.Contains(globbed, "sub/data.txt") || strings.Contains(globbed, ".git") {
		t.Fatalf("unexpected Glob result: %q", globbed)
	}

	grepped, err := Grep(context.Background(), SearchRequest{Root: root, Pattern: "needle", Glob: "*.md"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(grepped, "README.md:2:needle here") || strings.Contains(grepped, "sub/data.txt") {
		t.Fatalf("unexpected Grep result: %q", grepped)
	}
}
