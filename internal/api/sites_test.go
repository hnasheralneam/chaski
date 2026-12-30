package api

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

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

	ws := t.TempDir()
	outside := t.TempDir()
	inside := filepath.Join(ws, "my-app")
	if err := os.MkdirAll(inside, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := validateSiteConfig("static", inside, 0, ws); err != nil {
		t.Fatalf("expected dir inside workspace to be valid: %v", err)
	}
	if _, err := validateSiteConfig("static", outside, 0, ws); err == nil {
		t.Fatal("expected dir outside workspace to be rejected")
	}
	link := filepath.Join(ws, "escape-link")
	if err := os.Symlink(outside, link); err != nil {
		t.Fatal(err)
	}
	if _, err := validateSiteConfig("static", link, 0, ws); err == nil {
		t.Fatal("expected symlink escaping workspace to be rejected")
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

// siteFolder is a folder that sites may be served from.
func siteFolder(t *testing.T, s *site) string {
	t.Helper()
	dir, err := os.MkdirTemp(s.cfg.Workspace.Path, "site-")
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestSiteLifecycle(t *testing.T) {
	s := newSite(t, "")
	dir := siteFolder(t, s)
	events, stop := s.mgr.Subscribe()
	defer stop()
	changed := func(what string) {
		t.Helper()
		timeout := time.After(5 * time.Second)
		for {
			select {
			case ev := <-events:
				if ev.Type == "sites_updated" {
					return
				}
			case <-timeout:
				t.Fatalf("%s sent no sites_updated event", what)
			}
		}
	}
	get := func() (site SiteResponse) {
		t.Helper()
		if err := json.Unmarshal([]byte(s.do("GET", "/api/sites/demo", "", 200)), &site); err != nil {
			t.Fatal(err)
		}
		return site
	}
	publish := func(extra string) {
		t.Helper()
		s.do("POST", "/api/sites", fmt.Sprintf(`{"id":"demo","title":"Demo","kind":"static","root_dir":%q%s}`, dir, extra), 201)
		changed("publishing")
	}

	publish("")
	first := get()
	if first.Visibility != "private" {
		t.Fatalf("a new site is %s, want private", first.Visibility)
	}

	s.do("PATCH", "/api/sites/demo", `{"visibility":"public","title":"Renamed"}`, 200)
	changed("editing")
	edited := get()
	if edited.Visibility != "public" || edited.Title != "Renamed" || !edited.UpdatedAt.Equal(first.UpdatedAt) {
		t.Fatalf("after editing: %+v", edited.Site)
	}

	publish("")
	again := get()
	if again.Visibility != "public" || !again.UpdatedAt.After(first.UpdatedAt) {
		t.Fatalf("publishing again must keep the visibility and renew updated_at: %+v", again.Site)
	}
	publish(`,"visibility":"private"`)
	if v := get().Visibility; v != "private" {
		t.Fatalf("an explicit visibility was ignored: %s", v)
	}

	s.do("DELETE", "/api/sites/demo", "", 200)
	changed("deleting")
	s.do("GET", "/api/sites/demo", "", 404)
}

func TestSitePreviewTicket(t *testing.T) {
	s := newSite(t, "secret")
	dir := siteFolder(t, s)
	for name, text := range map[string]string{"index.html": "<head></head>APP", "app.js": "1"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	s.do("POST", "/api/auth/login", `{"token":"secret"}`, 200)
	for _, id := range []string{"demo", "other"} {
		s.do("POST", "/api/sites", fmt.Sprintf(`{"id":%q,"title":"Demo","kind":"static","root_dir":%q}`, id, dir), 201)
	}

	resp, err := s.cl.Get(s.url + "/s/demo/?q=1")
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	page := resp.Request.URL
	if !strings.HasPrefix(page.Path, "/s/demo/~") || page.RawQuery != "q=1" || resp.StatusCode != 200 {
		t.Fatalf("the preview ended at %s with %d", page, resp.StatusCode)
	}
	if !strings.HasPrefix(resp.Header.Get("Content-Security-Policy"), "sandbox ") {
		t.Fatal("the preview is not sandboxed")
	}

	// What a sandboxed page sends: no cookie, and an opaque origin.
	get := func(path string) *http.Response {
		t.Helper()
		req, _ := http.NewRequest("GET", s.url+path, nil)
		req.Header.Set("Origin", "null")
		resp, err := http.DefaultTransport.RoundTrip(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		return resp
	}
	if r := get(page.Path + "app.js"); r.StatusCode != 200 || r.Header.Get("Access-Control-Allow-Origin") != "*" {
		t.Fatalf("an asset got %d, allowed origin %q", r.StatusCode, r.Header.Get("Access-Control-Allow-Origin"))
	}
	ticket, _ := cutSiteTicket(strings.TrimPrefix(page.Path, "/s/demo/"))
	for _, path := range []string{
		"/s/demo/", "/s/demo/app.js", "/s/demo/~/app.js", "/s/demo/~" + ticket + "0/app.js",
		"/s/other/~" + ticket + "/app.js", "/s/demo%2F~" + ticket + "/app.js",
		"/s/demo/~" + newSiteTicket("demo", time.Now().Add(-siteTicketLife-time.Minute)) + "/app.js",
		"/api/sites", "/api/sites/~" + ticket,
	} {
		if r := get(path); r.StatusCode != 401 && r.StatusCode != 404 {
			t.Errorf("%s without a valid ticket got %d", path, r.StatusCode)
		} else if r.Header.Get("Access-Control-Allow-Origin") != "" {
			t.Errorf("%s without a valid ticket can be read by other origins", path)
		}
	}
}

func TestSiteVersionsPreviewAndRestore(t *testing.T) {
	s := newSite(t, "")
	dir := siteFolder(t, s)
	publish := func(text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte("<head></head>"+text), 0o644); err != nil {
			t.Fatal(err)
		}
		s.do("POST", "/api/sites", fmt.Sprintf(`{"id":"demo","title":"Demo","kind":"static","root_dir":%q}`, dir), 201)
	}
	publish("FIRST")
	publish("SECOND")

	var got struct {
		Versions []store.SiteVersion `json:"versions"`
		Current  int                 `json:"current"`
	}
	if err := json.Unmarshal([]byte(s.do("GET", "/api/sites/demo/versions", "", 200)), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Versions) != 2 || got.Current != 2 {
		t.Fatalf("versions: %+v", got)
	}

	resp, err := s.cl.Get(s.url + "/s/demo@1/some/route")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	page, _ := io.ReadAll(resp.Body)
	if !strings.Contains(string(page), "FIRST") || !strings.Contains(string(page), `<base href="/s/demo@1/~`) {
		t.Fatalf("the preview of version 1 is %q", page)
	}
	if !strings.HasPrefix(resp.Header.Get("Content-Security-Policy"), "sandbox ") || !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/html") {
		t.Fatalf("headers of the preview: %v", resp.Header)
	}
	s.do("GET", "/s/demo@9/", "", 404)
	s.do("GET", "/s/demo@x/", "", 404)
	if live := s.do("GET", "/s/demo/", "", 200); !strings.Contains(live, "SECOND") {
		t.Fatalf("the site itself is %q", live)
	}

	s.do("POST", "/api/sites/demo/versions/9/restore", "", 404)
	s.do("POST", "/api/sites/none/versions/1/restore", "", 404)
	s.do("POST", "/api/sites/demo/versions/1/restore", "", 200)
	if live := s.do("GET", "/s/demo/", "", 200); !strings.Contains(live, "FIRST") {
		t.Fatalf("after going back the site is %q", live)
	}
}
