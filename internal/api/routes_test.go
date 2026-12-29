package api

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"chaski/internal/agent"
	"chaski/internal/blobs"
	"chaski/internal/compaction"
	"chaski/internal/config"
	"chaski/internal/llm"
	"chaski/internal/llmtest"
	"chaski/internal/mcp"
	"chaski/internal/notify"
	"chaski/internal/schedule"
	"chaski/internal/store"
	"chaski/internal/store/storetest"
	"chaski/internal/tools"
	"chaski/internal/wiki"

	"github.com/google/uuid"
)

type site struct {
	t   *testing.T
	url string
	st  *store.Store
	mgr *agent.Manager
	cfg *config.Config
	cl  *http.Client
}

// newSite serves the whole API with a model that answers "ok", or waits when the message says so.
func newSite(t *testing.T, token string) *site {
	ctx, st, ws := context.Background(), storetest.New(t), t.TempDir()
	gateway := llmtest.New(func(req llmtest.Request) llmtest.Reply {
		if last := req.Last(); last.Role == "user" && strings.Contains(last.Content, "HANG") {
			return llmtest.Reply{Hang: true}
		}
		return llmtest.Reply{Text: "ok"}
	})
	gateway.Model = "m"
	gateway.MaxInputTokens = 9000
	model := httptest.NewServer(gateway)
	t.Cleanup(model.Close)
	w, err := wiki.New(ws)
	if err != nil {
		t.Fatal(err)
	}
	bl := blobs.New(filepath.Join(ws, ".chaski", "blobs"), st)
	// Settings routes persist changes to the file loaded at startup.
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte("server: {}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Server.AuthToken = token
	cfg.Workspace = config.WorkspaceConfig{Path: ws, ConfigDir: "../defaults/files"}
	cfg.LiteLLM = config.LiteLLMConfig{BaseURL: model.URL, DefaultAlias: "main", Models: map[string]config.ModelConfig{"main": {Model: "m", ContextWindow: 9000}}}
	client := llm.NewClient(model.URL, "")
	reg := tools.NewRegistry(cfg, st, w, bl)
	mgr := agent.NewManager(cfg, st, client, reg, w)
	mgr.SetCompactor(compaction.New(cfg, st, client))
	t.Cleanup(mgr.Shutdown)
	push, err := notify.New(ctx, st)
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(NewServer(ctx, Deps{
		Config: cfg, Store: st, Agent: mgr, Wiki: w, Blobs: bl, Sites: reg.Sites, Push: push, Schedules: schedule.New(ctx, cfg, st, mgr),
		MCP: mcp.New(ctx, filepath.Join(ws, "mcp.json"), ws, bl),
		Web: fstest.MapFS{"index.html": {Data: []byte("<title>Chaski")}, "assets/app-1.js": {Data: []byte("1")}},
	}).Handler())
	t.Cleanup(ts.Close)
	jar, _ := cookiejar.New(nil)
	return &site{t: t, url: ts.URL, st: st, mgr: mgr, cfg: cfg, cl: &http.Client{Jar: jar}}
}

func (s *site) do(method, path, body string, want int) string {
	s.t.Helper()
	req, _ := http.NewRequest(method, s.url+path, strings.NewReader(body))
	resp, err := s.cl.Do(req)
	if err != nil {
		s.t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != want {
		s.t.Fatalf("%s %s = %d, want %d: %s", method, path, resp.StatusCode, want, raw)
	}
	return string(raw)
}

func (s *site) session() string {
	s.t.Helper()
	sess, err := s.st.CreateSession(context.Background(), store.NewSession{WorkspacePath: s.t.TempDir(), Header: &config.RequestHeader{}, Title: "T"})
	if err != nil {
		s.t.Fatal(err)
	}
	return "/api/sessions/" + sess.ID.String()
}

func (s *site) until(path, text string) string {
	s.t.Helper()
	var raw string
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(15 * time.Millisecond) {
		if raw = s.do("GET", path, "", 200); strings.Contains(raw, text) {
			return raw
		}
	}
	s.t.Fatalf("%s never showed %q: %s", path, text, raw)
	return ""
}

func TestLoginWorksWithAnyToken(t *testing.T) {
	for _, token := range []string{"plain-Token_1", `quote"and;semi colon\slash`, "base64+/==", "über"} {
		s := newSite(t, token)
		s.do("GET", "/api/sessions", "", 401)
		if raw := s.do("GET", "/api/auth/status", "", 200); !strings.Contains(raw, `"authorized":false`) {
			t.Fatal(raw)
		}
		s.do("POST", "/api/auth/login", `{"token":"wrong"}`, 401)
		s.do("POST", "/api/auth/login", fmt.Sprintf(`{"token":%q}`, token), 200)
		s.do("GET", "/api/sessions", "", 200)
		s.do("POST", "/api/auth/logout", "", 200)
		if raw := s.do("GET", "/api/auth/status", "", 200); !strings.Contains(raw, `"authorized":false`) {
			t.Fatal(raw)
		}
		s.do("GET", "/api/sessions", "", 401)
	}
}

func TestSetAuthToken(t *testing.T) {
	s := newSite(t, "")
	s.do("GET", "/api/sessions", "", 200)

	// Unset token returns empty string.
	if raw := s.do("GET", "/api/auth/token", "", 200); !strings.Contains(raw, `"token":""`) {
		t.Fatalf("expected empty token, got %s", raw)
	}

	// Setting a token rejects $ because config.yaml expands env refs on load.
	s.do("PUT", "/api/auth/token", `{"token":"bad$tok"}`, 400)

	// Setting a token enables auth and keeps the caller signed in.
	raw := s.do("PUT", "/api/auth/token", `{"token":"new-secret-123"}`, 200)
	if !strings.Contains(raw, `"auth_required":true`) {
		t.Fatalf("expected auth_required:true, got %s", raw)
	}
	s.do("GET", "/api/sessions", "", 200)
	if raw := s.do("GET", "/api/auth/token", "", 200); !strings.Contains(raw, `"token":"new-secret-123"`) {
		t.Fatalf("expected configured token, got %s", raw)
	}

	// Logging out now blocks access until signed in again.
	s.do("POST", "/api/auth/logout", "", 200)
	s.do("GET", "/api/sessions", "", 401)
	s.do("GET", "/api/auth/token", "", 401)
	s.do("POST", "/api/auth/login", `{"token":"new-secret-123"}`, 200)
	s.do("GET", "/api/sessions", "", 200)

	// Managed mode forbids reading the platform-owned token.
	s.cfg.Server.Managed = true
	s.do("GET", "/api/auth/token", "", 403)
	s.cfg.Server.Managed = false

	// Clearing the token disables auth again.
	raw = s.do("PUT", "/api/auth/token", `{"token":""}`, 200)
	if !strings.Contains(raw, `"auth_required":false`) {
		t.Fatalf("expected auth_required:false, got %s", raw)
	}
	s.do("GET", "/api/sessions", "", 200)
	if raw := s.do("GET", "/api/auth/token", "", 200); !strings.Contains(raw, `"token":""`) {
		t.Fatalf("expected empty token after clearing, got %s", raw)
	}
}

func TestUnknownAddresses(t *testing.T) {
	s := newSite(t, "")
	if raw := s.do("GET", "/api/nope", "", 404); !strings.Contains(raw, `"error"`) {
		t.Fatalf("an API client needs JSON, got %s", raw)
	}
	s.do("GET", "/assets/app-0.js", "", 404)
	if s.do("GET", "/assets/app-1.js", "", 200) != "1" || !strings.Contains(s.do("GET", "/some/page", "", 200), "Chaski") {
		t.Fatal("the app is not served")
	}
	gone := "/api/sessions/" + uuid.NewString()
	s.do("GET", gone, "", 404)
	s.do("GET", "/api/sessions/nope", "", 400)
	if resp, err := s.cl.Get(s.url + "/api/sessions"); err != nil || resp.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("conversations must not be kept in the browser's cache: %v %v", resp, err)
	}
	s.do("DELETE", gone, "", 404)
	s.do("POST", gone+"/messages", `{"text":"x"}`, 404)
	s.do("POST", gone+"/resume", "", 404)
	s.do("POST", gone+"/goal", `{"command":"x"}`, 404)
	s.do("POST", "/api/schedules/"+uuid.NewString()+"/run", "", 404)
	s.do("POST", "/api/sessions", `{"approval":`, 400)
	s.do("POST", "/api/sessions", "", 201)
}

func TestRunningASession(t *testing.T) {
	s := newSite(t, "")
	at := s.session()
	s.do("POST", at+"/messages", `{"text":"  "}`, 400)
	s.do("POST", at+"/messages", `{"text":"hello"}`, 202)
	detail := s.until(at, `"kind":"assistant/message"`)
	s.until(at, `"status":"idle"`)
	if !strings.Contains(detail, `"context_limit":9000`) {
		t.Fatal(detail)
	}
	if raw := s.do("GET", at+"/events/2/request", "", 200); !strings.Contains(raw, "hello") || !strings.Contains(raw, `"header_exact":true`) {
		t.Fatal(raw)
	}
	s.do("GET", at+"/events/1/request", "", 404)
	s.do("POST", at+"/resume", "", 409)
	s.do("POST", at+"/goal", `{"command":" "}`, 409)
	s.do("POST", at+"/goal", `{"command":"pause"}`, 409)
	s.do("POST", at+"/compact", "", 200)
	s.until(at, "Nothing to compact yet")

	s.do("POST", at+"/messages", `{"text":"HANG"}`, 202)
	s.until(at, `"status":"running"`)
	s.do("POST", at+"/compact", "", 409)
	if raw := s.do("POST", at+"/btw", `{"question":"why?"}`, 200); !strings.Contains(raw, `{"delta":"ok"}`) {
		t.Fatal(raw)
	}
	s.do("POST", at+"/btw", `{"question":" "}`, 400)
	raw := s.do("POST", at+"/messages", `{"text":"later"}`, 202)
	qid := strings.Split(strings.Split(raw, `"id":"`)[1], `"`)[0]
	s.do("PATCH", at+"/queue/"+qid, `{"text":" "}`, 400)
	s.do("PATCH", at+"/queue/"+qid, `{"text":"much later"}`, 200)
	s.until(at, "much later")
	s.do("DELETE", at+"/queue/"+qid, "", 200)
	s.do("DELETE", at+"/queue/"+qid, "", 409)
	s.do("PATCH", at+"/queue/"+qid, `{"text":"x"}`, 409)
	s.do("POST", at+"/queue/"+qid+"/interrupt", "", 409)
	raw = s.do("POST", at+"/messages", `{"text":"answer now"}`, 202)
	qid2 := strings.Split(strings.Split(raw, `"id":"`)[1], `"`)[0]
	s.do("POST", at+"/queue/"+qid2+"/interrupt", "", 200)
	s.until(at, `"kind":"run/interrupted"`)
	s.until(at, "answer now")
	s.until(at, `"status":"idle"`)
	s.do("DELETE", at+"/jobs/none", "", 404)
	s.do("POST", at+"/stop", "", 200)
	s.do("POST", at+"/queue/send", "", 200)
	if raw := s.do("GET", at, "", 200); !strings.Contains(raw, `"header_outdated":true`) {
		t.Fatal(raw)
	}
	if raw := s.do("POST", at+"/reload-tools", "", 200); !strings.Contains(raw, "header_hash") {
		t.Fatal(raw)
	}
	if raw := s.do("GET", at, "", 200); !strings.Contains(raw, `"header_outdated":false`) {
		t.Fatal(raw)
	}
}

func TestOtherEndpoints(t *testing.T) {
	s := newSite(t, "")
	if raw := s.do("GET", "/api/config/models/discover", "", 200); !strings.Contains(raw, `"context_window":9000`) {
		t.Fatal(raw)
	}
	for _, path := range []string{"/api/config/models", "/api/config/tools", "/api/config/system-prompt", "/api/schedules", "/api/push/key", "/api/notices", "/api/mcp", "/api/usage?zone=Europe/Oslo", "/api/usage?zone=Local", "/api/search?q="} {
		s.do("GET", path, "", 200)
	}
	s.do("GET", "/api/backdrop?source=nope", "", 502)
	s.do("GET", "/api/backdrop/nope/image", "", 404)
	s.do("POST", "/api/push/test", "", 200)
	s.do("POST", "/api/notices/read", `{"ids":[1]}`, 200)
	s.do("POST", "/api/notices/read", `nope`, 400)
	s.do("POST", "/api/notices/dismiss", `{"ids":[1]}`, 200)
	s.do("POST", "/api/notices/dismiss", `nope`, 400)
	s.do("POST", "/api/notices/restore", `{"ids":[1]}`, 200)
	s.do("POST", "/api/notices/restore", `nope`, 400)
	s.do("POST", "/api/push/subscriptions", `{"endpoint":"http://insecure","p256dh":"a","auth":"b"}`, 400)
	s.do("POST", "/api/push/subscriptions", `{"endpoint":"https://push.example","p256dh":"a","auth":"b"}`, 200)
	s.do("DELETE", "/api/push/subscriptions", `{"endpoint":"https://push.example"}`, 200)
	s.do("DELETE", "/api/mcp/none", "", 200)

	s.do("PUT", "/api/wiki/home", `{"content":"one"}`, 200)
	s.do("PUT", "/api/wiki/home", `{"content":"two"}`, 200)
	s.do("PUT", "/api/wiki/home", `{"content":"stale","base":"one"}`, 409)
	s.do("PUT", "/api/wiki/home", `{"content":"two","base":"two"}`, 200)
	if raw := s.do("GET", "/api/internal/activity", "", 200); !strings.Contains(raw, `"active_runs":0`) {
		t.Fatal(raw)
	}
	s.do("GET", "/api/wiki/none", "", 404)
	hist := s.do("GET", "/api/wiki/home/history", "", 200)
	hash := strings.Split(strings.Split(hist, `"hash":"`)[1], `"`)[0]
	if raw := s.do("GET", "/api/wiki-diff/"+hash, "", 200); !strings.Contains(raw, "+two") {
		t.Fatal(raw)
	}
	s.do("GET", "/api/wiki-diff/--output=x", "", 400)
	s.do("DELETE", "/api/wiki/home", "", 200)
	if raw := s.do("GET", "/api/wiki", "", 200); strings.Contains(raw, "home") {
		t.Fatal(raw)
	}
}
