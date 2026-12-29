package peer

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"chaski/internal/sites"
	"chaski/internal/store"
	"chaski/internal/store/storetest"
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

func TestGroupWritesCanBeUndone(t *testing.T) {
	ctx, st, dir := context.Background(), storetest.New(t), t.TempDir()
	index := filepath.Join(dir, "index.html")
	if err := os.WriteFile(index, []byte("mine"), 0o644); err != nil {
		t.Fatal(err)
	}
	site, err := st.UpsertSite(ctx, store.Site{ID: "demo", Kind: "static", RootDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	m := &Manager{Sites: sites.New(t.TempDir(), st)}
	saved := map[string]bool{}
	for _, text := range []string{"theirs", "theirs again"} {
		tc := store.WireToolCall{}
		tc.Function.Name = "peer_site_write"
		tc.Function.Arguments = `{"site_id":"demo","path":"index.html","content":"` + text + `"}`
		if err := m.saveSite(ctx, store.PeerChannel{Name: "team"}, []store.Site{site}, tc, saved); err != nil {
			t.Fatal(err)
		}
		execPeerSiteWrite([]store.Site{site}, tc.Function.Arguments)
	}
	versions, _, err := m.Sites.List(ctx, site)
	if err != nil || len(versions) != 1 || versions[0].Note != "Before changes from team" {
		t.Fatalf("a turn saved %+v, %v; want one version", versions, err)
	}
	if _, err := m.Sites.Restore(ctx, site, 1); err != nil {
		t.Fatal(err)
	}
	if raw, _ := os.ReadFile(index); string(raw) != "mine" {
		t.Fatalf("after going back: %q", raw)
	}
}
