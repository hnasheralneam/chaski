package plugins

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func makeCatalogTarball(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for name, body := range files {
		data := []byte(body)
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o644, Size: int64(len(data))}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestAutoUpdateSafeAndBlocked(t *testing.T) {
	home := t.TempDir()
	// Installed: office 1.0.0 (no extra permissions) and netplug 1.0.0 (no network)
	for id, manifest := range map[string]string{
		"office":  `{"name":"Office","version":"1.0.0"}`,
		"netplug": `{"name":"Net","version":"1.0.0"}`,
	} {
		dir := filepath.Join(home, "plugins", id)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "plugin.json"), []byte(manifest), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	tarball := makeCatalogTarball(t, map[string]string{
		"chaski-main/plugins/office/plugin.json":            `{"name":"Office","version":"1.1.0"}`,
		"chaski-main/plugins/office/tools/slides_edit.json": `{"name":"slides_edit","description":"Create or edit slides","handler":"exec","command":["echo","ok"],"parameters":{"type":"object"}}`,
		"chaski-main/plugins/netplug/plugin.json":           `{"name":"Net","version":"1.1.0","network":["https://example.com"]}`,
	})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/gzip")
		_, _ = w.Write(tarball)
	}))
	defer srv.Close()

	mgr, err := New(home)
	if err != nil {
		t.Fatal(err)
	}
	mgr.CatalogURL = srv.URL
	changed := 0
	mgr.OnChange = func() { changed++ }

	updated, err := mgr.AutoUpdate(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(updated) != 1 || updated[0].ID != "office" || updated[0].From != "1.0.0" || updated[0].To != "1.1.0" {
		t.Fatalf("unexpected updated list: %+v", updated)
	}
	if changed != 1 {
		t.Fatalf("expected OnChange to be called once, got %d", changed)
	}
	if _, err := os.Stat(filepath.Join(home, "plugins", "office", "tools", "slides_edit.json")); err != nil {
		t.Fatalf("expected slides_edit.json after auto-update: %v", err)
	}
	if v := mgr.plugins["netplug"].manifest.Version; v != "1.0.0" {
		t.Fatalf("expected netplug to stay at 1.0.0 due to expanded network permission, got %s", v)
	}

	// Opt-out disables auto-update
	t.Setenv("CHASKI_PLUGIN_AUTO_UPDATE", "no")
	if got, err := mgr.AutoUpdate(context.Background()); err != nil || len(got) != 0 {
		t.Fatalf("expected no updates when opted out, got %+v, %v", got, err)
	}
}
