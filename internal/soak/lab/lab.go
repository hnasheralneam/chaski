//go:build soak

// Package lab runs the real agent, store, tools, and compactor against a scripted model gateway that enforces a
// context limit, rejects malformed histories, and measures how much of each request a prefix cache could reuse.
package lab

import (
	"context"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"chaski/internal/agent"
	"chaski/internal/blobs"
	"chaski/internal/compaction"
	"chaski/internal/config"
	"chaski/internal/llm"
	"chaski/internal/store"
	"chaski/internal/store/storetest"
	"chaski/internal/tools"
	"chaski/internal/wiki"
)

const Files = "../../defaults/files"

// Call is one tool call of a reply.
type Call struct{ Name, Args string }

// Reply is what the scripted model answers.
type Reply struct {
	Text  string
	Calls []Call
}

func Say(s string) Reply { return Reply{Text: s} }

func Do(name string, args map[string]any) Reply { return Reply{Calls: []Call{MakeCall(name, args)}} }

func MakeCall(name string, args map[string]any) Call {
	raw, _ := json.Marshal(args)
	return Call{Name: name, Args: string(raw)}
}

type Request struct {
	Model    string              `json:"model"`
	Messages []store.WireMessage `json:"messages"`
	Key      string              `json:"-"`
	N        int                 `json:"-"` // how many answers this session asked for before, summaries not counted
	Tokens   int                 `json:"-"`
}

// Text joins all messages after the system prompt.
func (r Request) Text() string {
	var b strings.Builder
	for _, m := range r.Messages[1:] {
		b.WriteString(m.Content + "\n")
	}
	return b.String()
}

func (r Request) Last() store.WireMessage { return r.Messages[len(r.Messages)-1] }

// Stats is what the gateway saw of one session.
type Stats struct {
	Requests, Summaries, Overflows int
	Prompt, Cached                 int // tokens over all answers
	SummaryPrompt                  int
	Breaks                         int // requests that did not extend the previous one
	Peak                           int
}

type peer struct {
	script func(Request) Reply
	n      int
	prev   []string
	Stats
}

type Gateway struct {
	Window  int
	Latency time.Duration
	// Jitter adds a random wait of up to this long, as models take different times to answer.
	Jitter time.Duration
	// Slots limits requests at a time; the rest get 429. 0 means no limit.
	Slots int64
	// Summarize overrides the summary; returning an empty string makes compaction fail.
	Summarize func(Request) string

	Rejected429 atomic.Int64
	active      atomic.Int64
	callID      atomic.Int64
	mu          sync.Mutex
	peers       map[string]*peer
	Invalid     []string // malformed histories
}

var keyPattern = regexp.MustCompile(`session-key:(\S+)`)

func (g *Gateway) peer(key string) *peer {
	if g.peers[key] == nil {
		g.peers[key] = &peer{}
	}
	return g.peers[key]
}

func (g *Gateway) Stats(key string) Stats {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.peer(key).Stats
}

func (g *Gateway) Script(key string, f func(Request) Reply) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.peer(key).script = f
}

// check enforces what chat APIs enforce: each tool call is followed by exactly its results.
func check(msgs []store.WireMessage) string {
	open := map[string]bool{}
	for i, m := range msgs {
		if m.Role == "tool" {
			if !open[m.ToolCallID] {
				return fmt.Sprintf("message %d: result without call %s", i, m.ToolCallID)
			}
			delete(open, m.ToolCallID)
			continue
		}
		if len(open) > 0 {
			return fmt.Sprintf("message %d (%s) follows %d unanswered calls", i, m.Role, len(open))
		}
		for _, tc := range m.ToolCalls {
			open[tc.ID] = true
		}
	}
	if len(open) > 0 {
		return "ends with unanswered calls"
	}
	return ""
}

func (g *Gateway) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if g.Slots > 0 {
		if g.active.Add(1) > g.Slots {
			g.active.Add(-1)
			g.Rejected429.Add(1)
			http.Error(w, `{"error":{"message":"rate limited"}}`, http.StatusTooManyRequests)
			return
		}
		defer g.active.Add(-1)
	}
	var req Request
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || len(req.Messages) == 0 {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	if g.Latency > 0 {
		time.Sleep(g.Latency)
	}
	if g.Jitter > 0 {
		time.Sleep(rand.N(g.Jitter))
	}
	req.Key = "none"
	if m := keyPattern.FindStringSubmatch(req.Messages[0].Content); m != nil {
		req.Key = m[1]
	}
	parts := make([]string, len(req.Messages))
	for i, m := range req.Messages {
		raw, _ := json.Marshal(m)
		parts[i] = string(raw)
		req.Tokens += len(raw) / 4
	}
	summary := strings.HasPrefix(req.Last().Content, "Summarize the conversation above")

	g.mu.Lock()
	p := g.peer(req.Key)
	if bad := check(req.Messages); bad != "" {
		g.Invalid = append(g.Invalid, req.Key+": "+bad)
	}
	if g.Window > 0 && req.Tokens > g.Window {
		p.Overflows++
		g.mu.Unlock()
		http.Error(w, `{"error":{"message":"context_length_exceeded"}}`, http.StatusBadRequest)
		return
	}
	cached := 0
	same := 0
	for same < len(parts) && same < len(p.prev) && parts[same] == p.prev[same] {
		cached += len(parts[same]) / 4
		same++
	}
	var reply Reply
	if summary {
		p.Summaries++
		p.SummaryPrompt += req.Tokens
		g.mu.Unlock()
		if g.Summarize != nil {
			reply.Text = g.Summarize(req)
		} else {
			reply.Text = "Summary. " + strings.Repeat("The work went on as planned. ", 40)
		}
	} else {
		if same < len(p.prev) {
			p.Breaks++
		}
		p.prev = parts
		p.Prompt += req.Tokens
		p.Cached += cached
		p.Peak = max(p.Peak, req.Tokens)
		p.Requests++
		req.N = p.n
		p.n++
		script := p.script
		g.mu.Unlock()
		reply = Say("ok")
		if script != nil {
			reply = script(req)
		}
	}
	delta := map[string]any{}
	if reply.Text != "" {
		delta["content"] = reply.Text
	}
	var calls []map[string]any
	for i, c := range reply.Calls {
		calls = append(calls, map[string]any{"index": i, "id": fmt.Sprintf("c%d", g.callID.Add(1)), "type": "function",
			"function": map[string]string{"name": c.Name, "arguments": c.Args}})
	}
	if calls != nil {
		delta["tool_calls"] = calls
	}
	raw, _ := json.Marshal(map[string]any{
		"choices": []any{map[string]any{"delta": delta, "finish_reason": "stop"}},
		"usage": map[string]any{"prompt_tokens": req.Tokens, "completion_tokens": len(reply.Text)/4 + 20*len(calls),
			"prompt_tokens_details": map[string]int{"cached_tokens": cached}},
	})
	fmt.Fprintf(w, "data: %s\n\ndata: [DONE]\n\n", raw)
}

// Lab is a whole server without its web interface.
type Lab struct {
	T     testing.TB
	Dir   string
	Cfg   *config.Config
	Store *store.Store
	Wiki  *wiki.Manager
	Mgr   *agent.Manager
	Tools *tools.Registry
	GW    *Gateway
	url   string
}

func New(t testing.TB, window int) *Lab {
	l := &Lab{T: t, Dir: t.TempDir(), Store: storetest.New(t), GW: &Gateway{Window: window, peers: map[string]*peer{}}}
	srv := httptest.NewServer(l.GW)
	t.Cleanup(srv.Close)
	l.url = srv.URL
	files, _ := filepath.Abs(Files)
	l.Cfg = &config.Config{
		Workspace:  config.WorkspaceConfig{Path: l.Dir, ConfigDir: files},
		LiteLLM:    config.LiteLLMConfig{BaseURL: srv.URL, DefaultAlias: "main", Models: map[string]config.ModelConfig{"main": {Model: "m", ContextWindow: window}}},
		Compaction: config.CompactionConfig{Threshold: 0.75, KeepRecent: 0.16, PruneMinBytes: 2048},
		Sessions:   config.SessionsConfig{AutoTitleMode: "off"},
	}
	var err error
	if l.Wiki, err = wiki.New(l.Dir); err != nil {
		t.Fatal(err)
	}
	l.Boot()
	t.Cleanup(func() { l.Mgr.Shutdown() })
	return l
}

// Boot starts a manager, as a server start does. Shut the previous one down first.
func (l *Lab) Boot() {
	client := llm.NewClient(l.url, "")
	l.Tools = tools.NewRegistry(l.Cfg, l.Store, l.Wiki, blobs.New(filepath.Join(l.Dir, ".chaski", "blobs"), l.Store))
	l.Mgr = agent.NewManager(l.Cfg, l.Store, client, l.Tools, l.Wiki)
	l.Mgr.SetCompactor(compaction.New(l.Cfg, l.Store, client))
	if err := l.Mgr.Recover(context.Background()); err != nil {
		l.T.Fatal(err)
	}
}

// Session creates a session whose requests the gateway answers with script.
func (l *Lab) Session(key, workspace string, script func(Request) Reply) *store.Session {
	header, err := config.LoadSnapshot(Files)
	if err != nil {
		l.T.Fatal(err)
	}
	header.SystemPrompt += "\nsession-key:" + key
	if workspace == "" {
		workspace = l.Dir
	}
	sess, err := l.Store.CreateSession(context.Background(), store.NewSession{Title: key, WorkspacePath: workspace, Header: header, Approval: store.ApprovalFull})
	if err != nil {
		l.T.Fatal(err)
	}
	l.GW.Script(key, script)
	return sess
}

func (l *Lab) Run(s *store.Session, text string) agent.TurnResult {
	return l.Mgr.Run(context.Background(), s.ID, text, agent.SourceWeb)
}

func (l *Lab) Events(s *store.Session) []store.Event {
	evs, err := l.Store.ListEvents(context.Background(), s.ID)
	if err != nil {
		l.T.Fatal(err)
	}
	return evs
}

func (l *Lab) Count(s *store.Session, kind, contains string) (n int) {
	for _, ev := range l.Events(s) {
		if ev.Kind == kind && strings.Contains(string(ev.Payload), contains) {
			n++
		}
	}
	return n
}

// Report prints one line of the final report.
func Report(t testing.TB, format string, args ...any) {
	t.Helper()
	fmt.Printf("SOAK %s | %s\n", t.Name(), fmt.Sprintf(format, args...))
}
