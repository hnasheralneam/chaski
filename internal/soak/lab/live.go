//go:build soak

package lab

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"

	"chaski/internal/config"
	"chaski/internal/store"
	"chaski/internal/store/storetest"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// slots bounds requests at a time for the whole process, since the gateway serves other people too.
var slots = make(chan struct{}, 1)

// Proxy passes requests to a real gateway, a few at a time, and can replace the instruction that asks for a summary.
type Proxy struct {
	URL, Key      string
	SummaryPrompt string

	mu        sync.Mutex
	Calls     int
	Summaries []string // the requests' last messages are replaced; these are the answers
}

func (p *Proxy) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	slots <- struct{}{}
	defer func() { <-slots }()
	raw, _ := io.ReadAll(r.Body)
	var body map[string]any
	_ = json.Unmarshal(raw, &body)
	if msgs, ok := body["messages"].([]any); ok && len(msgs) > 0 && p.SummaryPrompt != "" {
		last := msgs[len(msgs)-1].(map[string]any)
		if text, _ := last["content"].(string); strings.HasPrefix(text, "Summarize the conversation above") {
			last["content"] = p.SummaryPrompt
			raw, _ = json.Marshal(body)
		}
	}
	req, _ := http.NewRequestWithContext(r.Context(), http.MethodPost, p.URL+r.URL.Path, bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+p.Key)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()
	p.mu.Lock()
	p.Calls++
	p.mu.Unlock()
	w.Header().Set("Content-Type", resp.Header.Get("Content-Type"))
	w.WriteHeader(resp.StatusCode)
	buf := make([]byte, 16<<10)
	for {
		n, err := resp.Body.Read(buf)
		_, _ = w.Write(buf[:n])
		w.(http.Flusher).Flush()
		if err != nil {
			return
		}
	}
}

// NewLive is New with a real model. window only tells the compactor when to act.
func NewLive(t testing.TB, window int) (*Lab, *Proxy) {
	url, model := os.Getenv("LIVE_URL"), os.Getenv("LIVE_MODEL")
	if url == "" {
		t.Skip("LIVE_URL is not set")
	}
	p := &Proxy{URL: url, Key: os.Getenv("LIVE_KEY")}
	l := New(t, window)
	srv := httptest.NewServer(p)
	t.Cleanup(srv.Close)
	l.Mgr.Shutdown()
	l.url = srv.URL
	l.Cfg.LiteLLM.BaseURL = srv.URL
	l.Cfg.LiteLLM.Models["main"] = config.ModelConfig{Model: model, ContextWindow: window}
	l.Boot()
	return l, p
}

// URL is the address of the gateway this lab uses.
func (l *Lab) URL() string { return l.url }

// LiveSession has the shipped prompt, and the tools that cannot leave the test's folders.
func (l *Lab) LiveSession(workspace string) *store.Session {
	header, err := config.LoadSnapshot(Files)
	if err != nil {
		l.T.Fatal(err)
	}
	var drop []string
	for _, tool := range header.Tools {
		if !slices.Contains([]string{"read", "write", "edit", "glob", "grep", "todo_write", "session_search", "session_read", "wiki_list", "wiki_read", "wiki_write", "wiki_edit"}, tool.Name) {
			drop = append(drop, tool.Name)
		}
	}
	if header, err = header.StripTools(drop...); err != nil {
		l.T.Fatal(err)
	}
	if workspace == "" {
		workspace = l.Dir
	}
	sess, err := l.Store.CreateSession(context.Background(), store.NewSession{Title: "live", WorkspacePath: workspace, Header: header, Approval: store.ApprovalFull})
	if err != nil {
		l.T.Fatal(err)
	}
	return sess
}

// Seeded opens a store together with a raw connection to its database, for writing and dating history.
func Seeded(t testing.TB) (*store.Store, *pgx.Conn) {
	st := storetest.New(t)
	return st, Raw(t, st)
}

// Raw finds a store's database by a private marker, since other probes create databases at the same time.
func Raw(t testing.TB, st *store.Store) *pgx.Conn {
	ctx := context.Background()
	marker := uuid.NewString()
	if _, err := store.InitState(ctx, st, marker, func() (string, error) { return "x", nil }); err != nil {
		t.Fatal(err)
	}
	base := os.Getenv("TEST_DATABASE_URL")
	admin, err := pgx.Connect(ctx, base)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close(ctx)
	rows, err := admin.Query(ctx, `SELECT datname FROM pg_database WHERE datname LIKE 'chaski_test_%'`)
	if err != nil {
		t.Fatal(err)
	}
	names, _ := pgx.CollectRows(rows, pgx.RowTo[string])
	for _, name := range names {
		c, err := pgx.Connect(ctx, strings.Replace(base, "/postgres?", "/"+name+"?", 1))
		if err != nil {
			continue
		}
		n := 0
		if c.QueryRow(ctx, `SELECT count(*) FROM app_state WHERE key = $1`, marker).Scan(&n) == nil && n == 1 {
			t.Cleanup(func() { _ = c.Close(ctx) })
			return c
		}
		_ = c.Close(ctx)
	}
	t.Fatal("database not found")
	return nil
}
