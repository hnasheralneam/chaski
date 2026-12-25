//go:build soak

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

// lab answers memory reviews with reply, which sees the prompt.
func lab(t *testing.T, reply func(prompt string) (string, int)) (*Service, *store.Store, *wiki.Manager) {
	st := storetest.New(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var body struct{ Messages []store.WireMessage }
		_ = json.Unmarshal(raw, &body)
		text, status := reply(body.Messages[0].Content)
		if status != 200 {
			http.Error(w, `{"error":{"message":"no"}}`, status)
			return
		}
		out, _ := json.Marshal(text)
		fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":%s},\"finish_reason\":\"stop\"}]}\n\n", out)
	}))
	t.Cleanup(srv.Close)
	w, err := wiki.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	cfg := &config.Config{LiteLLM: config.LiteLLMConfig{DefaultAlias: "main", Models: map[string]config.ModelConfig{"main": {Model: "m"}}}}
	return New(cfg, st, llm.NewClient(srv.URL, ""), w), st, w
}

func say(st *store.Store, text string) {
	ctx := context.Background()
	sess, _ := st.CreateSession(ctx, store.NewSession{WorkspacePath: "/w"})
	_, _ = st.AppendEvent(ctx, sess.ID, store.EventInput{Kind: store.KindUserMessage, Source: "web", Payload: map[string]string{"content": text}})
}

// The user changes their mind every few weeks. The model extracts each statement perfectly.
func TestSoakPreferenceFlips(t *testing.T) {
	current := ""
	s, st, w := lab(t, func(p string) (string, int) {
		if strings.Contains(p, "\n1. ") { // as the instructions say
			return fmt.Sprintf(`{"facts": [{"text": %q, "replaces": [1]}]}`, current), 200
		}
		return fmt.Sprintf(`{"facts": [%q]}`, current), 200
	})
	for i := range 12 {
		current = []string{"Prefers dark themes.", "Prefers light themes."}[i%2]
		say(st, current)
		if err := s.reviewQuiet(context.Background(), time.Now().Add(time.Minute)); err != nil {
			t.Fatal(err)
		}
		page, _ := w.Read(page)
		if i < 3 || i == 11 {
			fmt.Printf("SOAK memory-flips | after change %d the truth is %q; page: %q\n", i+1, current, strings.ReplaceAll(page, "\n", " / "))
		}
	}
}

// One busy session says more than the review reads.
func TestSoakLongSession(t *testing.T) {
	seen := ""
	s, st, _ := lab(t, func(p string) (string, int) { seen += p; return `{"facts": []}`, 200 })
	ctx := context.Background()
	sess, _ := st.CreateSession(ctx, store.NewSession{WorkspacePath: "/w"})
	for i := range 40 {
		_, _ = st.AppendEvent(ctx, sess.ID, store.EventInput{Kind: store.KindUserMessage, Source: "web",
			Payload: map[string]string{"content": fmt.Sprintf("MSG%02d %s", i, strings.Repeat("ordinary words here ", 30))}})
	}
	_ = s.reviewQuiet(ctx, time.Now().Add(time.Minute))
	n := 0
	for i := range 40 {
		if strings.Contains(seen, fmt.Sprintf("MSG%02d", i)) {
			n++
		}
	}
	got, _ := st.GetSession(ctx, sess.ID)
	fmt.Printf("SOAK memory-long | of 40 messages the review read the first %d; the rest is marked as reviewed=%v\n", n, got.MemorySeq == got.LastSeq)
}

// Five sessions whose review always fails, for example over a content filter, sit in front of healthy ones.
func TestSoakPoisonedQueue(t *testing.T) {
	calls := 0
	s, st, w := lab(t, func(p string) (string, int) {
		calls++
		if strings.Contains(p, "POISON") {
			return "", 400
		}
		return `{"facts": ["Lives in Quito."]}`, 200
	})
	for range 5 {
		say(st, "POISON")
	}
	say(st, "I live in Quito")
	for range 50 { // more than four hours of ticks
		_ = s.reviewQuiet(context.Background(), time.Now().Add(time.Minute))
	}
	text, _ := w.Read(page)
	fmt.Printf("SOAK memory-poison | after 50 review rounds and %d model calls the healthy session was reviewed=%v\n", calls, strings.Contains(text, "Quito"))
}
