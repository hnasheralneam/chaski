package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"chaski/internal/agent"
	"chaski/internal/blobs"
	"chaski/internal/config"
	"chaski/internal/llm"
	"chaski/internal/store"
	"chaski/internal/store/storetest"
	"chaski/internal/tools"
	"chaski/internal/wiki"
)

func TestAPIAuthAndSessionLifecycle(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	st := storetest.New(t)

	ws := t.TempDir()
	w, err := wiki.New(ws)
	if err != nil {
		t.Fatal(err)
	}
	cfg := &config.Config{
		Server:    config.ServerConfig{AuthToken: "secret123"},
		Workspace: config.WorkspaceConfig{Path: ws, ConfigDir: "../defaults/files"},
		LiteLLM: config.LiteLLMConfig{
			DefaultAlias: "main",
			Models:       map[string]config.ModelConfig{"main": {Model: "mock", ContextWindow: 32000}},
		},
	}
	mgr := agent.NewManager(cfg, st, llm.NewClient("http://127.0.0.1:1", ""), tools.NewRegistry(cfg, st, w, blobs.New(t.TempDir(), st)), w)
	srv := NewServer(ctx, Deps{Config: cfg, Store: st, Agent: mgr, Wiki: w, Blobs: blobs.New(t.TempDir(), st)})
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	// Unauthenticated request returns 401
	resp, err := http.Get(ts.URL + "/api/sessions")
	if err != nil || resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %v (%v)", resp, err)
	}

	// Authenticated create session succeeds
	req, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/sessions", bytes.NewBufferString(`{"title":"API Test"}`))
	req.Header.Set("Authorization", "Bearer secret123")
	resp, err = http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != http.StatusCreated {
		t.Fatalf("expected 201, got %v (%v)", resp, err)
	}
	var created struct {
		ID string `json:"id"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&created)
	resp.Body.Close()
	if created.ID == "" {
		t.Fatalf("expected created session id")
	}

	// Wiki write + read works
	req, _ = http.NewRequest(http.MethodPut, ts.URL+"/api/wiki/home", bytes.NewBufferString(`{"content":"# Home\nPresent state."}`))
	req.Header.Set("Authorization", "Bearer secret123")
	resp, err = http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("expected wiki write 200, got %v (%v)", resp, err)
	}
	resp.Body.Close()
}

func TestSessionArchiveAndDelete(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	st := storetest.New(t)

	ws := t.TempDir()
	w, err := wiki.New(ws)
	if err != nil {
		t.Fatal(err)
	}
	cfg := &config.Config{
		Server:    config.ServerConfig{AuthToken: "secret123"},
		Workspace: config.WorkspaceConfig{Path: ws, ConfigDir: "../defaults/files"},
		LiteLLM: config.LiteLLMConfig{
			DefaultAlias: "main",
			Models:       map[string]config.ModelConfig{"main": {Model: "mock", ContextWindow: 32000}},
		},
	}
	mgr := agent.NewManager(cfg, st, llm.NewClient("http://127.0.0.1:1", ""), tools.NewRegistry(cfg, st, w, blobs.New(t.TempDir(), st)), w)
	srv := NewServer(ctx, Deps{Config: cfg, Store: st, Agent: mgr, Wiki: w, Blobs: blobs.New(t.TempDir(), st)})
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	doAuth := func(method, path, body string) *http.Response {
		req, _ := http.NewRequest(method, ts.URL+path, bytes.NewBufferString(body))
		req.Header.Set("Authorization", "Bearer secret123")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("%s %s: %v", method, path, err)
		}
		return resp
	}

	// Create session and append searchable event.
	resp := doAuth(http.MethodPost, "/api/sessions", `{"title":"Archive Me"}`)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create status: %d", resp.StatusCode)
	}
	var created store.Session
	_ = json.NewDecoder(resp.Body).Decode(&created)
	resp.Body.Close()

	needle := "uniquearchiveneedle" + created.ID.String()[:8]
	if _, err := st.AppendEvent(ctx, created.ID, store.EventInput{
		Kind:       store.KindUserMessage,
		Source:     "web",
		Payload:    map[string]any{"content": needle},
		SearchText: needle,
	}); err != nil {
		t.Fatal(err)
	}

	// Archive session.
	resp = doAuth(http.MethodPatch, "/api/sessions/"+created.ID.String(), `{"archived":true}`)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("archive status: %d", resp.StatusCode)
	}
	var archivedSess store.Session
	_ = json.NewDecoder(resp.Body).Decode(&archivedSess)
	resp.Body.Close()
	if archivedSess.ArchivedAt == nil {
		t.Fatalf("expected archived_at to be set")
	}

	// Hidden from default list.
	resp = doAuth(http.MethodGet, "/api/sessions", "")
	var listRes struct {
		Sessions []store.Session `json:"sessions"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&listRes)
	resp.Body.Close()
	for _, s := range listRes.Sessions {
		if s.ID == created.ID {
			t.Fatalf("expected archived session to be hidden from default list")
		}
	}

	// Still returned in search with archived=true.
	resp = doAuth(http.MethodGet, "/api/search?q="+needle, "")
	var searchRes struct {
		Hits []store.SearchHit `json:"hits"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&searchRes)
	resp.Body.Close()
	if len(searchRes.Hits) != 1 || searchRes.Hits[0].SessionID != created.ID || !searchRes.Hits[0].Archived {
		t.Fatalf("expected 1 archived search hit, got %+v", searchRes.Hits)
	}

	// Unarchive restores it to default list.
	resp = doAuth(http.MethodPatch, "/api/sessions/"+created.ID.String(), `{"archived":false}`)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("unarchive status: %d", resp.StatusCode)
	}
	resp = doAuth(http.MethodGet, "/api/sessions", "")
	_ = json.NewDecoder(resp.Body).Decode(&listRes)
	resp.Body.Close()
	found := false
	for _, s := range listRes.Sessions {
		if s.ID == created.ID {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected unarchived session to appear in default list")
	}

	// Delete removes session and its events from both GET and search.
	resp = doAuth(http.MethodDelete, "/api/sessions/"+created.ID.String(), "")
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("delete status: %d", resp.StatusCode)
	}
	resp = doAuth(http.MethodGet, "/api/sessions/"+created.ID.String(), "")
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("expected 404 after delete, got %d", resp.StatusCode)
	}
	resp = doAuth(http.MethodGet, "/api/search?q="+needle, "")
	_ = json.NewDecoder(resp.Body).Decode(&searchRes)
	resp.Body.Close()
	if len(searchRes.Hits) != 0 {
		t.Fatalf("expected 0 search hits after delete, got %+v", searchRes.Hits)
	}
}
