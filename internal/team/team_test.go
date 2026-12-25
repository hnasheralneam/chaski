package team

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"chaski/internal/config"
)

func managed(t *testing.T, h http.HandlerFunc) *Client {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	t.Setenv("CHASKI_TEAM_URL", "")
	t.Setenv("LITELLM_BASE_URL", srv.URL+"/internal/llm")
	cfg := &config.Config{}
	cfg.Server.Managed = true
	cfg.LiteLLM.APIKey = "container-token" // no longer in the environment by the time config is loaded
	c := New(cfg)
	if c == nil {
		t.Fatal("no client for a managed container")
	}
	return c
}

func TestUnmanagedSharesNothing(t *testing.T) {
	c := New(&config.Config{})
	if c != nil {
		t.Fatal("client without a relay")
	}
	if pages, err := c.Pages(context.Background(), "x"); err != nil || pages != nil {
		t.Fatalf("pages: %v, %v", pages, err)
	}
	if _, err := c.Read(context.Background(), "team/x"); Status(err) != 404 {
		t.Fatalf("read: %v", err)
	}
	if c.ContextLine() != "" {
		t.Fatal("context line without spaces")
	}
	c.Start(context.Background(), nil)
}

func TestEditRetriesConflicts(t *testing.T) {
	writes := 0
	c := managed(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer container-token" || r.URL.Path != "/internal/team/wiki/team/deploys" {
			t.Errorf("unexpected request: %s %v", r.URL, r.Header)
		}
		if r.Method == "GET" {
			_ = json.NewEncoder(w).Encode(Page{Space: "team", Slug: "deploys", Content: "a b c", Version: writes + 1})
			return
		}
		var body struct {
			Content string
			Version int
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		writes++
		if writes == 1 { // someone else was faster
			w.WriteHeader(http.StatusConflict)
			_, _ = w.Write([]byte(`{"error":"changed"}`))
			return
		}
		if body.Content != "a B c" || body.Version != 2 || r.Header.Get("X-Chaski-Actor") != "agent" {
			t.Errorf("unexpected write: %+v", body)
		}
		_ = json.NewEncoder(w).Encode(Page{Space: "team", Slug: "deploys", Version: 3})
	})
	if p, err := c.Edit(context.Background(), "team/deploys", "b", "B", Agent); err != nil || p.Version != 3 {
		t.Fatalf("edit: %+v, %v", p, err)
	}
	for _, old := range []string{"", "zzz", " "} {
		if _, err := c.Edit(context.Background(), "team/deploys", old, "x", Agent); err == nil {
			t.Errorf("edit of %q succeeded", old)
		}
	}
	for _, bad := range []string{"team/", "/x", "a/b/c", "../x", "team/.."} {
		if _, err := c.Read(context.Background(), bad); Status(err) != 400 {
			t.Errorf("read %q: %v", bad, err)
		}
	}
}

func TestStatusHidesRelayUnauthorized(t *testing.T) {
	if got := Status(&Error{Status: 401}); got != http.StatusBadGateway {
		t.Fatalf("got %d", got)
	}
	if got := Status(errors.New(strings.Repeat("x", 3))); got != http.StatusBadGateway {
		t.Fatalf("got %d", got)
	}
}
