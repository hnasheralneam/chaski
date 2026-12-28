package peer

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"chaski/internal/store"
)

func TestPeerSiteToolsJailed(t *testing.T) {
	dir := t.TempDir()
	outside := t.TempDir()
	secret := filepath.Join(outside, "secret.txt")
	if err := os.WriteFile(secret, []byte("top-secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte("<h1>Hi</h1>"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(secret, filepath.Join(dir, "escape.txt")); err != nil {
		t.Fatal(err)
	}

	sites := []store.Site{{ID: "demo-app", Title: "Demo", Kind: "static", RootDir: dir}}

	// Listing works for granted site and hides nothing inside root.
	list := execPeerSiteList(sites, `{"site_id":"demo-app"}`)
	if !strings.Contains(list, "index.html") {
		t.Fatalf("expected index.html in listing, got %q", list)
	}

	// Reading ungranted site returns opaque response.
	if got := execPeerSiteRead(sites, `{"site_id":"other","path":"index.html"}`); got != opaqueNotAvailable {
		t.Fatalf("ungranted site read = %q, want opaque", got)
	}

	// Path traversal is rejected.
	if got := execPeerSiteRead(sites, `{"site_id":"demo-app","path":"../secret.txt"}`); got != "Invalid path." {
		t.Fatalf("traversal read = %q, want Invalid path.", got)
	}

	// Symlink escape is blocked by os.OpenRoot.
	if got := execPeerSiteRead(sites, `{"site_id":"demo-app","path":"escape.txt"}`); strings.Contains(got, "top-secret") {
		t.Fatalf("symlink escaped root: %q", got)
	}

	// Writing a new nested file succeeds.
	if got := execPeerSiteWrite(sites, `{"site_id":"demo-app","path":"css/app.css","content":"body{}"}`); !strings.Contains(got, "Updated css/app.css") {
		t.Fatalf("write failed: %q", got)
	}
	b, err := os.ReadFile(filepath.Join(dir, "css", "app.css"))
	if err != nil || string(b) != "body{}" {
		t.Fatalf("unexpected written file: %q %v", b, err)
	}

	// Tool JSON includes site tools only when edit sites are granted.
	if strings.Contains(string(buildPeerToolsJSON(false)), "peer_site_write") {
		t.Fatal("site tools should not be included when no edit sites are granted")
	}
	if !strings.Contains(string(buildPeerToolsJSON(true)), "peer_site_write") {
		t.Fatal("site tools should be included when edit sites are granted")
	}
}
