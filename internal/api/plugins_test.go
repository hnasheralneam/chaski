package api

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"chaski/internal/config"
	"chaski/internal/plugins"
)

func TestPluginEndpoints(t *testing.T) {
	home := t.TempDir()
	ws := filepath.Join(home, "workspace")
	if err := os.MkdirAll(ws, 0o755); err != nil {
		t.Fatal(err)
	}
	pDir := filepath.Join(home, "plugins", "hello")
	for rel, body := range map[string]string{
		"plugin.json":       `{"name":"Hello","nav":"Hello","icon":"bolt"}`,
		"ui/index.html":     `<p>hi</p>`,
		"tools/ping.json":   `{"name":"ping","description":"Ping","handler":"exec","command":["./bin/ping.sh"],"ui_only":true}`,
		"tools/fail.json":   `{"name":"fail","description":"Fail","handler":"exec","command":["sh","-c","echo no such board >&2; exit 1"],"ui_only":true}`,
		"tools/big.json":    `{"name":"big","description":"Big","handler":"exec","command":["echo","{\"id\":9007199254740993}"],"ui_only":true}`,
		"tools/bin/ping.sh": "#!/bin/sh\nprintf '{\"pong\":\"%s\"}' \"$TOOL_ARG_MSG\"\n",
	} {
		full := filepath.Join(pDir, rel)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		perm := os.FileMode(0o644)
		if filepath.Base(rel) == "ping.sh" {
			perm = 0o755
		}
		if err := os.WriteFile(full, []byte(body), perm); err != nil {
			t.Fatal(err)
		}
	}

	cfg := &config.Config{
		Workspace: config.WorkspaceConfig{Path: ws, ConfigDir: home},
	}
	pm, err := plugins.New(home)
	if err != nil {
		t.Fatal(err)
	}
	srv := &Server{
		cfg:     cfg,
		plugins: pm,
		ws:      NewWSHub(),
	}
	h := srv.Handler()

	// 1. List plugins.
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "http://localhost/api/plugins", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/plugins status %d: %s", rec.Code, rec.Body.String())
	}
	var listResp struct {
		Plugins []plugins.Summary `json:"plugins"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &listResp); err != nil || len(listResp.Plugins) != 1 || listResp.Plugins[0].ID != "hello" {
		t.Fatalf("unexpected list response: %s", rec.Body.String())
	}

	// 2. Fetch plugin UI.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "http://localhost/api/plugins/hello/ui", nil))
	var uiResp struct {
		ID   string `json:"id"`
		Name string `json:"name"`
		HTML string `json:"html"`
	}
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &uiResp) != nil || uiResp.HTML != "<p>hi</p>" {
		t.Fatalf("GET /api/plugins/hello/ui status %d: %s", rec.Code, rec.Body.String())
	}

	// 3. Call plugin action.
	req := httptest.NewRequest("POST", "http://localhost/api/plugins/hello/call/ping", bytes.NewBufferString(`{"msg":"world"}`))
	req.Header.Set("Origin", "http://localhost")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/plugins/hello/call/ping status %d: %s", rec.Code, rec.Body.String())
	}
	var callResp struct {
		Text string            `json:"text"`
		JSON map[string]string `json:"json"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &callResp); err != nil || callResp.JSON["pong"] != "world" {
		t.Fatalf("unexpected call response: %s", rec.Body.String())
	}

	do := func(method, path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, "http://localhost"+path, bytes.NewBufferString(body))
		req.Header.Set("Origin", "http://localhost")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
	for _, tc := range []struct {
		method, path, body string
		status             int
		contains           string
	}{
		{"POST", "/api/plugins/hello/call/fail", "", http.StatusBadGateway, "no such board"},
		{"POST", "/api/plugins/hello/call/ping", "[1]", http.StatusBadRequest, "JSON object"},
		{"POST", "/api/plugins/hello/call/ping", "{", http.StatusBadRequest, "JSON object"},
		{"POST", "/api/plugins/hello/call/other", "", http.StatusNotFound, "not available"},
		{"POST", "/api/plugins/ghost/call/ping", "", http.StatusNotFound, "not available"},
		{"POST", "/api/plugins/hello/call/big", "", http.StatusOK, `"json":{"id":9007199254740993}`},
		{"PUT", "/api/plugins/hello", "{}", http.StatusBadRequest, "enabled"},
		{"PUT", "/api/plugins/ghost", `{"enabled":true}`, http.StatusNotFound, "not available"},
		{"GET", "/api/plugins", "", http.StatusOK, `"tools":[]`},
	} {
		if rec := do(tc.method, tc.path, tc.body); rec.Code != tc.status || !bytes.Contains(rec.Body.Bytes(), []byte(tc.contains)) {
			t.Errorf("%s %s %s: %d %s", tc.method, tc.path, tc.body, rec.Code, rec.Body)
		}
	}

	// 4. Disable plugin -> UI returns 404.
	req = httptest.NewRequest("PUT", "http://localhost/api/plugins/hello", bytes.NewBufferString(`{"enabled":false}`))
	req.Header.Set("Origin", "http://localhost")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT /api/plugins/hello status %d: %s", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "http://localhost/api/plugins/hello/ui", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for disabled plugin UI, got %d", rec.Code)
	}
}

func TestPluginCatalogAndInstallEndpoints(t *testing.T) {
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for name, body := range map[string]string{
		"chaski-main/plugins/demo/plugin.json":   `{"name":"Demo","description":"Official demo plugin"}`,
		"chaski-main/plugins/demo/ui/index.html": `<p>demo</p>`,
	} {
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o644, Size: int64(len(body)), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}

	archiveSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(buf.Bytes())
	}))
	defer archiveSrv.Close()

	home := t.TempDir()
	ws := filepath.Join(home, "workspace")
	if err := os.MkdirAll(ws, 0o755); err != nil {
		t.Fatal(err)
	}
	pm, err := plugins.New(home)
	if err != nil {
		t.Fatal(err)
	}
	pm.CatalogURL = archiveSrv.URL
	srv := &Server{
		cfg:     &config.Config{Workspace: config.WorkspaceConfig{Path: ws, ConfigDir: home}},
		plugins: pm,
		ws:      NewWSHub(),
	}
	h := srv.Handler()

	do := func(method, path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, "http://localhost"+path, bytes.NewBufferString(body))
		req.Header.Set("Origin", "http://localhost")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}

	// 1. Fetch catalog.
	rec := do("GET", "/api/plugins/catalog", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/plugins/catalog: %d %s", rec.Code, rec.Body)
	}
	var cat plugins.CatalogResult
	if err := json.Unmarshal(rec.Body.Bytes(), &cat); err != nil || len(cat.Plugins) != 1 || cat.Plugins[0].ID != "demo" || cat.Plugins[0].Installed {
		t.Fatalf("unexpected catalog: %s", rec.Body)
	}

	if rec := do("GET", "/api/plugins/updates", ""); rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != `{"updates":{}}` {
		t.Fatalf("GET /api/plugins/updates: %d %s", rec.Code, rec.Body)
	}

	// 2. Install invalid and missing IDs.
	if rec := do("POST", "/api/plugins/install", `{}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for empty id, got %d", rec.Code)
	}
	if rec := do("POST", "/api/plugins/install", `{"id":"../bad"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid id, got %d", rec.Code)
	}
	if rec := do("POST", "/api/plugins/install", `{"id":"missing"}`); rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for missing id, got %d", rec.Code)
	}

	// 3. Install demo.
	rec = do("POST", "/api/plugins/install", `{"id":"demo"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/plugins/install: %d %s", rec.Code, rec.Body)
	}
	var listResp struct {
		Plugins []plugins.Summary `json:"plugins"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &listResp); err != nil || len(listResp.Plugins) != 1 || listResp.Plugins[0].ID != "demo" {
		t.Fatalf("unexpected install response: %s", rec.Body)
	}

	// 4. Uninstall demo.
	rec = do("DELETE", "/api/plugins/demo", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("DELETE /api/plugins/demo: %d %s", rec.Code, rec.Body)
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &listResp); err != nil || len(listResp.Plugins) != 0 {
		t.Fatalf("expected empty plugin list after uninstall: %s", rec.Body)
	}
}

func TestPluginAccessIsApprovedThroughTheAPI(t *testing.T) {
	home := t.TempDir()
	dir := filepath.Join(home, "plugins", "desk")
	if err := os.MkdirAll(filepath.Join(dir, "ui"), 0o755); err != nil {
		t.Fatal(err)
	}
	for rel, body := range map[string]string{
		"plugin.json":   `{"mcp":{"url":"http://127.0.0.1:1/mcp","headers":{"Authorization":"Bearer literal-secret"}},"network":["ws://127.0.0.1:6080"]}`,
		"ui/index.html": "x",
	} {
		if err := os.WriteFile(filepath.Join(dir, rel), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	pm, err := plugins.New(home)
	if err != nil {
		t.Fatal(err)
	}
	h := (&Server{cfg: &config.Config{Workspace: config.WorkspaceConfig{Path: home, ConfigDir: home}}, plugins: pm, ws: NewWSHub()}).Handler()
	call := func(method, url, body string, status int, want string) {
		t.Helper()
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(method, "http://localhost"+url, strings.NewReader(body)))
		if rec.Code != status || !strings.Contains(rec.Body.String(), want) {
			t.Fatalf("%s %s %s: %d %s", method, url, body, rec.Code, rec.Body)
		}
		if strings.Contains(rec.Body.String(), "literal-secret") {
			t.Fatalf("a header leaks: %s", rec.Body)
		}
	}
	call("GET", "/api/plugins", "", 200, `"pending":true`)
	call("GET", "/api/plugins/desk/ui", "", 200, `"network":[]`)
	call("PUT", "/api/plugins/desk", `{"enabled":true}`, 200, `"pending":true`)
	call("PUT", "/api/plugins/desk", `{}`, 400, "")
	call("PUT", "/api/plugins/desk", `{"approve":{"network":["ws://127.0.0.1:6081"]}}`, 409, "look at its request again")
	call("PUT", "/api/plugins/desk", `{"approve":{"mcp":"http://127.0.0.1:1/mcp","network":["ws://127.0.0.1:6080"]}}`, 200, `"pending":false`)
	call("GET", "/api/plugins/desk/ui", "", 200, `"network":["ws://127.0.0.1:6080"]`)
}
