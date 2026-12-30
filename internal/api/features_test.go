package api

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"chaski/internal/agent"
	"chaski/internal/blobs"
	"chaski/internal/config"
	"chaski/internal/llm"
	"chaski/internal/mcp"
	"chaski/internal/notify"
	"chaski/internal/schedule"
	"chaski/internal/store"
	"chaski/internal/store/storetest"
	"chaski/internal/tools"
	"chaski/internal/wiki"
)

func TestFeatureEndpoints(t *testing.T) {
	ctx, st, ws := context.Background(), storetest.New(t), t.TempDir()
	w, err := wiki.New(ws)
	if err != nil {
		t.Fatal(err)
	}
	bl := blobs.New(filepath.Join(ws, ".chaski", "blobs"), st)
	cfg := &config.Config{
		Workspace: config.WorkspaceConfig{Path: ws, ConfigDir: "../defaults/files"},
		LiteLLM:   config.LiteLLMConfig{DefaultAlias: "main", Models: map[string]config.ModelConfig{"main": {Model: "m"}}},
	}
	mgr := agent.NewManager(cfg, st, llm.NewClient("http://127.0.0.1:1", ""), tools.NewRegistry(cfg, st, w, bl), w)
	t.Cleanup(mgr.Shutdown)
	push, err := notify.New(ctx, st)
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(NewServer(ctx, Deps{Config: cfg, Store: st, Agent: mgr, Wiki: w, Blobs: bl, Push: push,
		Schedules: schedule.New(ctx, cfg, st, mgr), MCP: mcp.New(ctx, filepath.Join(ws, "mcp.json"), ws, bl)}).Handler())
	defer ts.Close()

	do := func(method, path, body string, want int) string {
		t.Helper()
		req, _ := http.NewRequest(method, ts.URL+path, strings.NewReader(body))
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(resp.Body)
		if resp.StatusCode != want {
			t.Fatalf("%s %s = %d, want %d: %s", method, path, resp.StatusCode, want, raw)
		}
		return string(raw)
	}
	id := func(raw string) string {
		var v struct {
			ID string `json:"id"`
		}
		_ = json.Unmarshal([]byte(raw), &v)
		return v.ID
	}

	do("POST", "/api/sessions", `{"workspace_path":"/no/such/folder"}`, 400)
	do("POST", "/api/sessions", `{"approval":"whatever"}`, 400)
	project := t.TempDir()
	sess := id(do("POST", "/api/sessions", `{"workspace_path":"`+project+`","effort":"high","approval":"full"}`, 201))
	if raw := do("PATCH", "/api/sessions/"+sess, `{"effort":""}`, 200); !strings.Contains(raw, `"effort":""`) || !strings.Contains(raw, `"approval":"full"`) {
		t.Fatalf("patch = %s", raw)
	}

	var buf bytes.Buffer
	_ = png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 4, 4)))
	var img store.Attachment
	_ = json.Unmarshal([]byte(do("POST", "/api/uploads?name=a.png", buf.String(), 201)), &img)
	if img.Width != 4 || do("GET", "/api/blobs/"+img.SHA256, "", 200) != buf.String() {
		t.Fatalf("image = %+v", img)
	}
	if raw := do("POST", "/api/uploads?name=../../evil.html", "<script>", 201); !strings.Contains(raw, "/uploads/") || strings.Contains(raw, "..") {
		t.Fatalf("upload = %s", raw)
	}

	// A file the agent changed: listed, downloadable, undone once, never served as a blob.
	path := filepath.Join(project, "a.txt")
	_ = os.WriteFile(path, []byte("new"), 0o644)
	before, _ := bl.Put(ctx, []byte("old"), "text/plain")
	sid, _ := st.ListSessions(ctx, 1)
	_, _ = st.AppendEvent(ctx, sid[0].ID, store.EventInput{Kind: store.KindToolResult, Payload: map[string]any{
		"change": tools.FileChange{Path: path, Before: before, After: blobs.Hash([]byte("new")), Added: 1, Removed: 1}}})
	do("GET", "/api/blobs/"+before, "", 404)
	if got := do("GET", "/api/sessions/"+sess+"/file?path=a.txt", "", 200); got != "new" {
		t.Fatalf("download = %q", got)
	}
	do("GET", "/api/sessions/"+sess+"/file?path=/etc/hostname", "", 403)
	pic := filepath.Join(project, "pic.png")
	_ = os.WriteFile(pic, buf.Bytes(), 0o644)
	if a, b := imageType(pic), imageType(path); a != "image/png" || b != "application/octet-stream" {
		t.Fatalf("types = %s, %s", a, b)
	}
	svg := filepath.Join(t.TempDir(), "a.svg")
	if err := os.WriteFile(svg, []byte("<svg xmlns=\"http://www.w3.org/2000/svg\"/>"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := imageType(svg); got != "image/svg+xml" {
		t.Fatalf("svg type = %s", got)
	}
	do("GET", "/api/sessions/"+sess+"/file?path=../../../etc/hostname", "", 403)

	// An image is found without its folder; a missing file is not called forbidden.
	_ = os.Mkdir(filepath.Join(project, "out"), 0o755)
	_ = os.WriteFile(filepath.Join(project, "out", "hero.png"), buf.Bytes(), 0o644)
	if got := do("GET", "/api/sessions/"+sess+"/file?path=hero.png", "", 200); got != buf.String() {
		t.Fatal("the image in a subfolder was not found")
	}
	if raw := do("GET", "/api/sessions/"+sess+"/file?path=gone.png", "", 404); !strings.Contains(raw, "no file gone.png") {
		t.Fatalf("missing file = %s", raw)
	}

	// Pinned sessions come first, and pinning is not activity.
	was, _ := st.GetSession(ctx, sid[0].ID)
	_, _ = st.CreateSession(ctx, store.NewSession{Title: "newer"})
	do("PATCH", "/api/sessions/"+sess, `{"pinned":true}`, 200)
	if list, _ := st.ListSessions(ctx, 1); list[0].ID != was.ID || list[0].PinnedAt == nil || !list[0].UpdatedAt.Equal(was.UpdatedAt) {
		t.Fatalf("pinned list = %+v", list)
	}
	if raw := do("PATCH", "/api/sessions/"+sess, `{"pinned":false}`, 200); strings.Contains(raw, "pinned_at") {
		t.Fatalf("unpinned = %s", raw)
	}
	if raw := do("GET", "/api/sessions", "", 200); !strings.Contains(raw, `"approvals":[]`) {
		t.Fatalf("sessions = %s", raw)
	}
	do("GET", "/api/logs", "", 200)
	do("POST", "/api/sessions/"+sess+"/changes/1/undo", "", 200)
	do("POST", "/api/sessions/"+sess+"/changes/1/undo", "", 404)
	if raw, _ := os.ReadFile(path); string(raw) != "old" {
		t.Fatalf("file = %q", raw)
	}
	if raw := do("GET", "/api/sessions/"+sess+"/changes", "", 200); !strings.Contains(raw, `"undone":true`) {
		t.Fatalf("changes = %s", raw)
	}

	do("POST", "/api/sessions/"+sess+"/branch", `{"seq":99}`, 400)
	branch := id(do("POST", "/api/sessions/"+sess+"/branch", `{"seq":1}`, 201))
	if raw := do("GET", "/api/sessions/"+branch+"/export", "", 200); !strings.Contains(raw, "(branch)") {
		t.Fatalf("export = %s", raw)
	}

	do("POST", "/api/schedules", `{"prompt":"x"}`, 400)
	sc := id(do("POST", "/api/schedules", `{"prompt":"x","cron":"0 9 * * *"}`, 200))
	if raw := do("PUT", "/api/schedules/"+sc, `{"enabled":false}`, 200); !strings.Contains(raw, `"cron":"0 9 * * *"`) || !strings.Contains(raw, `"enabled":false`) {
		t.Fatalf("schedule = %s", raw)
	}
	do("GET", "/api/schedules/"+sc+"/runs", "", 200)
	do("DELETE", "/api/schedules/"+sc, "", 200)
	do("POST", "/api/schedules", `{"kind":"command","cron":"0 9 * * *"}`, 400)
	cmdID := id(do("POST", "/api/schedules", `{"kind":"command","command":"echo hi","cron":"0 9 * * *"}`, 200))
	if raw := do("PUT", "/api/schedules/"+cmdID, `{"enabled":false}`, 200); !strings.Contains(raw, `"kind":"command"`) || !strings.Contains(raw, `"command":"echo hi"`) {
		t.Fatalf("command schedule = %s", raw)
	}
	do("DELETE", "/api/schedules/"+cmdID, "", 200)
	do("GET", "/api/usage?days=7&zone=America/New_York", "", 200)
	do("GET", "/api/folders?path="+ws, "", 200)
	do("POST", "/api/push/subscriptions", `{"endpoint":"http://x"}`, 400)
	do("POST", "/api/approvals/"+sess, `{"decision":"allow"}`, 409)
	do("PUT", "/api/mcp/x", `{}`, 400)
	do("GET", "/api/mcp", "", 200)
}
