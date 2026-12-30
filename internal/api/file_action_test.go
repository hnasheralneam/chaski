package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"chaski/internal/agent"
	"chaski/internal/blobs"
	"chaski/internal/config"
	"chaski/internal/llm"
	"chaski/internal/plugins"
	"chaski/internal/store"
	"chaski/internal/store/storetest"
	"chaski/internal/tools"
	"chaski/internal/wiki"
)

// A page that shows a document may change that document, with undo, and nothing else.
func TestPluginPageWorksOnTheFileItShows(t *testing.T) {
	ctx, st, home, ws, project := context.Background(), storetest.New(t), t.TempDir(), t.TempDir(), t.TempDir()
	write := func(path, body string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	plugin := filepath.Join(home, "plugins", "office")
	write(filepath.Join(plugin, "plugin.json"), `{"name":"Office","opens":[".bin"]}`)
	write(filepath.Join(plugin, "ui/index.html"), `<p>hi</p>`)
	write(filepath.Join(plugin, "tools/put.json"), `{"name":"put","description":"Put","handler":"exec","ui_only":true,"writes":"path","command":["sh","-c","printf 'x\\0new' > \"$TOOL_ARG_PATH\"; echo changed A1"]}`)
	write(filepath.Join(plugin, "tools/where.json"), `{"name":"where","description":"Where","handler":"exec","ui_only":true,"command":["pwd","-P"]}`)
	write(filepath.Join(plugin, "tools/model.json"), `{"name":"model_tool","description":"Model","handler":"exec","command":["echo","hi"]}`)

	w, err := wiki.New(ws)
	if err != nil {
		t.Fatal(err)
	}
	bl := blobs.New(filepath.Join(ws, ".chaski", "blobs"), st)
	cfg := &config.Config{
		Workspace: config.WorkspaceConfig{Path: ws, ConfigDir: home},
		LiteLLM:   config.LiteLLMConfig{DefaultAlias: "main", Models: map[string]config.ModelConfig{"main": {Model: "m"}}},
	}
	mgr := agent.NewManager(cfg, st, llm.NewClient("http://127.0.0.1:1", ""), tools.NewRegistry(cfg, st, w, bl), w)
	t.Cleanup(mgr.Shutdown)
	pm, err := plugins.New(home)
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(NewServer(ctx, Deps{Config: cfg, Store: st, Agent: mgr, Wiki: w, Blobs: bl, Plugins: pm}).Handler())
	defer ts.Close()
	do := func(method, path, body string, want int) (string, http.Header) {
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
		return string(raw), resp.Header
	}

	raw, _ := do("GET", "/api/plugins", "", 200)
	if !strings.Contains(raw, `"opens":[".bin"]`) {
		t.Fatalf("the plugin does not say what it opens: %s", raw)
	}

	// The upload is kept outside the session's folder.
	sess, err := st.CreateSession(ctx, store.NewSession{WorkspacePath: project, ModelAlias: "main"})
	if err != nil {
		t.Fatal(err)
	}
	other, err := st.CreateSession(ctx, store.NewSession{WorkspacePath: project, ModelAlias: "main"})
	if err != nil {
		t.Fatal(err)
	}
	raw, _ = do("POST", "/api/uploads?name=book.bin", "x\x00old", 201)
	var at store.Attachment
	if err := json.Unmarshal([]byte(raw), &at); err != nil {
		t.Fatal(err)
	}
	file := func(id, path string) string { return "/api/sessions/" + id + "/file?path=" + url.QueryEscape(path) }
	do("GET", file(sess.ID.String(), at.Path), "", 403)
	if _, err := st.AppendEvent(ctx, sess.ID, store.EventInput{Kind: store.KindUserMessage, Source: "web",
		Payload: map[string]any{"content": "look", "attachments": []store.Attachment{at}}}); err != nil {
		t.Fatal(err)
	}
	raw, header := do("GET", file(sess.ID.String(), at.Path), "", 200)
	if raw != "x\x00old" {
		t.Fatalf("read %q", raw)
	}
	do("GET", file(other.ID.String(), at.Path), "", 403)

	call := func(action, path, version string) string {
		return "/api/plugins/office/call/" + action + "?" + url.Values{"session": {sess.ID.String()}, "path": {path}, "version": {version}}.Encode()
	}
	version := strings.Trim(header.Get("ETag"), `"`)
	outside := filepath.Join(home, "outside.bin")
	write(outside, "keep")
	do("POST", call("model_tool", at.Path, version), `{}`, 403)
	do("POST", call("put", outside, ""), `{}`, 403)
	do("POST", call("put", at.Path, "stale"), `{}`, 409)
	// The page's own idea of the path does not count.
	do("POST", call("put", at.Path, version), `{"path":"`+outside+`"}`, 200)
	if got, _ := os.ReadFile(outside); string(got) != "keep" {
		t.Fatalf("the page wrote to another file: %q", got)
	}
	if got, _ := os.ReadFile(at.Path); string(got) != "x\x00new" {
		t.Fatalf("the file holds %q", got)
	}
	do("POST", call("put", at.Path, version), `{}`, 409)

	// Beside a chat without a file, an action runs in the folder of that chat.
	for query, folder := range map[string]string{"": ws, "?chat=" + sess.ID.String(): project} {
		folder, _ = filepath.EvalSymlinks(folder)
		if raw, _ := do("POST", "/api/plugins/office/call/where"+query, `{}`, 200); !strings.Contains(raw, folder) {
			t.Fatalf("where%s = %s, want %s", query, raw, folder)
		}
	}
	do("POST", "/api/plugins/office/call/where?chat=x", `{}`, 400)
	do("POST", "/api/plugins/office/call/where?chat=00000000-0000-0000-0000-000000000001", `{}`, 404)

	raw, _ = do("GET", "/api/sessions/"+sess.ID.String()+"/changes", "", 200)
	var list struct {
		Changes []changeEntry `json:"changes"`
	}
	if err := json.Unmarshal([]byte(raw), &list); err != nil || len(list.Changes) != 1 || !strings.Contains(list.Changes[0].Diff, "changed A1") {
		t.Fatalf("changes = %s", raw)
	}
	do("POST", "/api/sessions/"+sess.ID.String()+"/changes/"+jsonInt(list.Changes[0].Seq)+"/undo", "", 200)
	if got, _ := os.ReadFile(at.Path); string(got) != "x\x00old" {
		t.Fatalf("after undo the file holds %q", got)
	}
}

func jsonInt(n int64) string {
	b, _ := json.Marshal(n)
	return string(b)
}
