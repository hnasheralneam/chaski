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
	if parseFacts("nothing to save", 0) != nil || len(parseFacts(`{"facts":["`+strings.Repeat("x", 300)+`"]}`, 0)) != 0 {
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

func TestReviewReplacesWhatChanged(t *testing.T) {
	w, err := wiki.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := &Service{cfg: &config.Config{}, wiki: w}
	const start = "# User\n\n- Prefers dark themes.\n- Lives in Quito.\n\n## Work\n- Uses Go.\n"
	known := bullets(start)
	for _, c := range []struct{ name, now, reply, want string }{
		{"replace in place", start, `{"facts":[{"text":"Prefers light themes.","replaces":[1]}]}`, strings.Replace(start, "dark", "light", 1)},
		{"merge two", start, `{"facts":[{"text":"Lives in Loja and uses Rust.","replaces":[2,3]}]}`, "# User\n\n- Prefers dark themes.\n- Lives in Loja and uses Rust.\n\n## Work\n"},
		{"forget", start, `{"facts":[{"text":"","replaces":[2]}]}`, strings.Replace(start, "- Lives in Quito.\n", "", 1)},
		{"add", start, `{"facts":["Lives in Quito","Has a dog."]}`, start + "- Has a dog.\n"},
		{"part of another line is new", start, `{"facts":["Uses Go"  ,"Lives in Q"]}`, start + "- Lives in Q\n"},
		{"numbers that do not exist", start, `{"facts":[{"text":"","replaces":[0,9]}]}`, start},
		{"edited meanwhile", strings.Replace(start, "dark", "blue", 1), `{"facts":[{"text":"Prefers light themes.","replaces":[1]}]}`, strings.Replace(start, "dark", "blue", 1)},
	} {
		_ = w.Write(page, c.now)
		if err := s.save(parseFacts(c.reply, len(known)), known); err != nil {
			t.Fatal(err)
		}
		if got, _ := w.Read(page); got != c.want {
			t.Fatalf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

func TestLongSessionsAreReadToTheEndAndFailuresWait(t *testing.T) {
	st := storetest.New(t)
	ctx := context.Background()
	w, err := wiki.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	var seen strings.Builder
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		calls++
		body, _ := io.ReadAll(r.Body)
		if strings.Contains(string(body), "poison") {
			http.Error(rw, `{"error":{"message":"refused"}}`, http.StatusBadRequest)
			return
		}
		seen.Write(body)
		fmt.Fprint(rw, "data: {\"choices\":[{\"delta\":{\"content\":\"{}\"},\"finish_reason\":\"stop\"}]}\n\n")
	}))
	defer srv.Close()
	cfg := &config.Config{LiteLLM: config.LiteLLMConfig{DefaultAlias: "main", Models: map[string]config.ModelConfig{"main": {Model: "m"}}}}
	s := New(cfg, st, llm.NewClient(srv.URL, ""), w)
	say := func(texts ...string) {
		sess, _ := st.CreateSession(ctx, store.NewSession{WorkspacePath: "/w"})
		for _, text := range texts {
			_, _ = st.AppendEvent(ctx, sess.ID, store.EventInput{Kind: store.KindUserMessage, Source: "web", Payload: map[string]string{"content": text}})
		}
	}
	for range 5 {
		say("poison")
	}
	var long []string
	for i := range 40 {
		long = append(long, fmt.Sprintf("START%02d %s END%02d", i, strings.Repeat("words ", 400), i))
	}
	say(long...)
	for range 10 {
		_ = s.reviewQuiet(ctx, time.Now().Add(time.Minute))
	}
	for i := range 40 {
		if !strings.Contains(seen.String(), fmt.Sprintf("START%02d", i)) || !strings.Contains(seen.String(), fmt.Sprintf("END%02d", i)) {
			t.Fatalf("message %d was not read whole", i)
		}
	}
	if calls > 5+7 {
		t.Fatalf("%d calls", calls)
	}
}
