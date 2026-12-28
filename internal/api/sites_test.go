package api

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"chaski/internal/store"
)

func TestValidateSiteConfig(t *testing.T) {
	if _, err := validateSiteConfig("server", "", 8085); err == nil {
		t.Fatal("expected reserved port 8085 to be rejected")
	}
	if _, err := validateSiteConfig("server", "", 5432); err == nil {
		t.Fatal("expected reserved port 5432 to be rejected")
	}
	if _, err := validateSiteConfig("server", "", 80); err == nil {
		t.Fatal("expected privileged port 80 to be rejected")
	}
	if _, err := validateSiteConfig("server", "", 3000); err != nil {
		t.Fatalf("expected port 3000 to be valid: %v", err)
	}
	if _, err := validateSiteConfig("static", "", 0); err == nil {
		t.Fatal("expected empty root_dir to be rejected for static site")
	}
}

func TestInjectBaseTag(t *testing.T) {
	in := []byte("<!doctype html><html><head><title>App</title></head><body>ok</body></html>")
	got := string(injectBaseTag(in, "/s/demo/"))
	if !strings.Contains(got, `<head><base href="/s/demo/"><title>App</title>`) {
		t.Fatalf("unexpected injected html: %s", got)
	}
	existing := []byte(`<html><head><base href="/custom/"></head></html>`)
	if string(injectBaseTag(existing, "/s/demo/")) != string(existing) {
		t.Fatal("should not inject duplicate base tag")
	}
}

func TestServeStaticSiteAndSPA(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte("<html><head></head><body>APP</body></html>"), 0o644); err != nil {
		t.Fatal(err)
	}
	srv := &Server{}
	site := store.Site{ID: "demo", Kind: "static", RootDir: dir, SPAFallback: true}

	// Root HTML gets <base> tag injected.
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/s/demo/", nil)
	srv.serveStaticSite(rec, req, site, "", "/s/demo/")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `<base href="/s/demo/">`) {
		t.Fatalf("root = %d %q", rec.Code, rec.Body.String())
	}

	// Extension-less SPA route falls back to index.html.
	rec2 := httptest.NewRecorder()
	req2 := httptest.NewRequest(http.MethodGet, "/s/demo/dashboard/settings", nil)
	srv.serveStaticSite(rec2, req2, site, "dashboard/settings", "/s/demo/")
	if rec2.Code != http.StatusOK || !strings.Contains(rec2.Body.String(), "APP") {
		t.Fatalf("spa fallback = %d %q", rec2.Code, rec2.Body.String())
	}

	// Traversal attempt is rejected.
	rec3 := httptest.NewRecorder()
	req3 := httptest.NewRequest(http.MethodGet, "/s/demo/../../etc/passwd", nil)
	srv.serveStaticSite(rec3, req3, site, "../../etc/passwd", "/s/demo/")
	if rec3.Code != http.StatusNotFound {
		t.Fatalf("traversal = %d, want 404", rec3.Code)
	}
}
