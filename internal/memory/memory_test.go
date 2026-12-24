package memory

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"chaski/internal/config"
	"chaski/internal/llm"
	"chaski/internal/store"
	"chaski/internal/store/storetest"
	"chaski/internal/wiki"
)

func TestReviewSavesOnlyNewFactsOnce(t *testing.T) {
	st := storetest.New(t)
	ctx := context.Background()
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		raw, _ := json.Marshal("```json\n{\"facts\": [\"Prefers tabs.\", \"Lives in Quito.\"]}\n```")
		fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":%s},\"finish_reason\":\"stop\"}]}\n\n", raw)
	}))
	defer srv.Close()
	w, err := wiki.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	_ = w.Write(page, "# User\n\n- prefers tabs\n")
	cfg := &config.Config{LiteLLM: config.LiteLLMConfig{DefaultAlias: "main", Models: map[string]config.ModelConfig{"main": {Model: "m"}}}}
	s := New(cfg, st, llm.NewClient(srv.URL, ""), w)

	sess, _ := st.CreateSession(ctx, store.NewSession{WorkspacePath: "/w"})
	say := func(source, text string) {
		_, _ = st.AppendEvent(ctx, sess.ID, store.EventInput{Kind: store.KindUserMessage, Source: source, Payload: map[string]string{"content": text}})
	}
	say("job", "[Background job finished]")
	if err := s.reviewQuiet(ctx, time.Now().Add(time.Minute)); err != nil || calls != 0 {
		t.Fatalf("messages nobody typed must not be reviewed: calls=%d err=%v", calls, err)
	}
	say("web", "I live in Quito")
	if err := s.reviewQuiet(ctx, time.Now().Add(-time.Minute)); err != nil || calls != 0 {
		t.Fatalf("an active session must be left alone: calls=%d err=%v", calls, err)
	}
	for range 2 {
		if err := s.reviewQuiet(ctx, time.Now().Add(time.Minute)); err != nil {
			t.Fatal(err)
		}
	}
	if got, _ := w.Read(page); calls != 1 || got != "# User\n\n- prefers tabs\n- Lives in Quito.\n" {
		t.Fatalf("calls=%d page=%q", calls, got)
	}
	if parseFacts("nothing to save") != nil || len(parseFacts(`{"facts":["`+strings.Repeat("x", 300)+`"]}`)) != 0 {
		t.Fatal("unreadable or long replies must save nothing")
	}
}

func TestReviewKeepsEditsAndGoesOnAfterAFailure(t *testing.T) {
	st := storetest.New(t)
	ctx := context.Background()
	w, err := wiki.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if strings.Contains(string(body), "poison") {
			http.Error(rw, `{"error":{"message":"refused"}}`, http.StatusBadRequest)
			return
		}
		_ = w.Write(page, "# User\n\n- written by hand meanwhile\n")
		raw, _ := json.Marshal(`{"facts": ["Lives in Quito."]}`)
		fmt.Fprintf(rw, "data: {\"choices\":[{\"delta\":{\"content\":%s},\"finish_reason\":\"stop\"}]}\n\n", raw)
	}))
	defer srv.Close()
	cfg := &config.Config{LiteLLM: config.LiteLLMConfig{DefaultAlias: "main", Models: map[string]config.ModelConfig{"main": {Model: "m"}}}}
	s := New(cfg, st, llm.NewClient(srv.URL, ""), w)
	for _, text := range []string{"poison", "I live in Quito"} {
		sess, _ := st.CreateSession(ctx, store.NewSession{WorkspacePath: "/w"})
		_, _ = st.AppendEvent(ctx, sess.ID, store.EventInput{Kind: store.KindUserMessage, Source: "web", Payload: map[string]string{"content": text}})
	}
	if err := s.reviewQuiet(ctx, time.Now().Add(time.Minute)); err == nil {
		t.Fatal("the failure must be reported")
	}
	if got, _ := w.Read(page); got != "# User\n\n- written by hand meanwhile\n- Lives in Quito.\n" {
		t.Fatalf("page = %q", got)
	}
}
