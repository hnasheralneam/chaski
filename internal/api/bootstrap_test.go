package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/fstest"

	"chaski/internal/agent"
	"chaski/internal/blobs"
	"chaski/internal/config"
	"chaski/internal/llm"
	"chaski/internal/store"
	"chaski/internal/store/storetest"
	"chaski/internal/tools"
	"chaski/internal/wiki"
)

func TestBootstrapAndStaticETag(t *testing.T) {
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
	bl := blobs.New(t.TempDir(), st)
	mgr := agent.NewManager(cfg, st, llm.NewClient("http://127.0.0.1:1", ""), tools.NewRegistry(cfg, st, w, bl), w)
	webFS := fstest.MapFS{
		"index.html": {Data: []byte("<!doctype html><html><body>Chaski</body></html>")},
	}
	srv := NewServer(ctx, Deps{Config: cfg, Store: st, Agent: mgr, Wiki: w, Blobs: bl, Web: webFS})
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	// Unauthenticated bootstrap returns 200 with only auth status (no 401 noise, no leaked data).
	resp, err := http.Get(ts.URL + "/api/bootstrap")
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %v (%v)", resp, err)
	}
	var locked bootstrapResponse
	if err := json.NewDecoder(resp.Body).Decode(&locked); err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if !locked.Auth.Required || locked.Auth.Authorized || locked.Settings != nil || locked.Sessions != nil {
		t.Fatalf("unexpected locked bootstrap response: %+v", locked)
	}

	// Authenticated bootstrap returns full initial state in one request.
	req, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/bootstrap", nil)
	req.Header.Set("Authorization", "Bearer secret123")
	resp, err = http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %v (%v)", resp, err)
	}
	var ready bootstrapResponse
	if err := json.NewDecoder(resp.Body).Decode(&ready); err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if !ready.Auth.Required || !ready.Auth.Authorized || ready.Settings == nil || ready.Sessions == nil || ready.Notices == nil {
		t.Fatalf("expected full bootstrap payload, got: %+v", ready)
	}

	// Static index.html serves an ETag and honors If-None-Match with 304.
	resp, err = http.Get(ts.URL + "/")
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 for /, got %v (%v)", resp, err)
	}
	etag := resp.Header.Get("ETag")
	resp.Body.Close()
	if etag == "" {
		t.Fatalf("expected ETag header on /")
	}

	req, _ = http.NewRequest(http.MethodGet, ts.URL+"/", nil)
	req.Header.Set("If-None-Match", etag)
	resp, err = http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != http.StatusNotModified {
		t.Fatalf("expected 304 on matching ETag, got %v (%v)", resp, err)
	}
	resp.Body.Close()
}

func TestSliceEventsPagination(t *testing.T) {
	// Build 10 turns (each: user/message + assistant/message = 20 events, seq 1..20).
	var events []store.Event
	for i := 0; i < 10; i++ {
		events = append(events,
			store.Event{Seq: int64(i*2 + 1), Kind: store.KindUserMessage},
			store.Event{Seq: int64(i*2 + 2), Kind: store.KindAssistantMessage},
		)
	}

	// Tail page of 5 events aligns to user/message boundary (seq 15..20 -> 6 events).
	page1, hasMore := sliceEvents(events, 5, 0, 0)
	if !hasMore || len(page1) != 6 || page1[0].Seq != 15 || page1[len(page1)-1].Seq != 20 {
		t.Fatalf("unexpected page1: hasMore=%v len=%d first=%d last=%d", hasMore, len(page1), page1[0].Seq, page1[len(page1)-1].Seq)
	}

	// Older page before seq 15 returns seq 9..14 (aligned to user/message).
	page2, hasMore := sliceEvents(events, 5, page1[0].Seq, 0)
	if !hasMore || len(page2) != 6 || page2[0].Seq != 9 || page2[len(page2)-1].Seq != 14 {
		t.Fatalf("unexpected page2: hasMore=%v len=%d first=%d last=%d", hasMore, len(page2), page2[0].Seq, page2[len(page2)-1].Seq)
	}

	// Final older page reaches the start (hasMore == false).
	page3, hasMore := sliceEvents(events, 10, page2[0].Seq, 0)
	if hasMore || len(page3) != 8 || page3[0].Seq != 1 || page3[len(page3)-1].Seq != 8 {
		t.Fatalf("unexpected page3: hasMore=%v len=%d first=%d last=%d", hasMore, len(page3), page3[0].Seq, page3[len(page3)-1].Seq)
	}

	// around=4 includes turn containing seq 4 even when limit=4.
	aroundPage, _ := sliceEvents(events, 4, 0, 4)
	if aroundPage[0].Seq > 3 || aroundPage[len(aroundPage)-1].Seq != 20 {
		t.Fatalf("expected around=4 to include seq 3..20, got %d..%d", aroundPage[0].Seq, aroundPage[len(aroundPage)-1].Seq)
	}
}

func TestSliceEventsCapsHugeSingleTurn(t *testing.T) {
	// One user message followed by 350 (assistant/message + tool/call + tool/result) triples = 1051 events.
	events := []store.Event{{Seq: 1, Kind: store.KindUserMessage}}
	seq := int64(2)
	for i := 0; i < 350; i++ {
		events = append(events,
			store.Event{Seq: seq, Kind: store.KindAssistantMessage},
			store.Event{Seq: seq + 1, Kind: store.KindToolCall},
			store.Event{Seq: seq + 2, Kind: store.KindToolResult},
		)
		seq += 3
	}

	page, hasMore := sliceEvents(events, 150, 0, 0)
	if !hasMore {
		t.Fatal("expected hasMore=true for giant single turn")
	}
	if len(page) > 150 {
		t.Fatalf("expected page <= 150 events for giant single turn, got %d", len(page))
	}
	if page[0].Kind != store.KindAssistantMessage && page[0].Kind != store.KindUserMessage {
		t.Fatalf("expected safe boundary kind, got %s", page[0].Kind)
	}
	if page[len(page)-1].Seq != events[len(events)-1].Seq {
		t.Fatalf("expected tail page to end at seq %d, got %d", events[len(events)-1].Seq, page[len(page)-1].Seq)
	}

	// Paging backwards from page[0].Seq reaches seq 1 cleanly without duplicating or skipping events.
	seen := len(page)
	before := page[0].Seq
	for hasMore {
		older, more := sliceEvents(events, 150, before, 0)
		if len(older) == 0 || older[len(older)-1].Seq >= before {
			t.Fatalf("invalid older page before=%d len=%d", before, len(older))
		}
		seen += len(older)
		before = older[0].Seq
		hasMore = more
	}
	if seen != len(events) {
		t.Fatalf("expected %d total events across pages, got %d", len(events), seen)
	}
}

func TestSpaHandlerManifestContentType(t *testing.T) {
	webFS := fstest.MapFS{
		"index.html":           {Data: []byte("<!doctype html><html></html>")},
		"manifest.webmanifest": {Data: []byte(`{"name":"Chaski"}`)},
	}
	h := spaHandler(webFS)

	req := httptest.NewRequest(http.MethodGet, "/manifest.webmanifest", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/manifest+json" {
		t.Fatalf("expected Content-Type application/manifest+json, got %q", ct)
	}

	req = httptest.NewRequest(http.MethodGet, "/missing.webmanifest", nil)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if ct := rec.Header().Get("Content-Type"); ct != "text/html; charset=utf-8" {
		t.Fatalf("expected fallback text/html; charset=utf-8, got %q", ct)
	}
}
