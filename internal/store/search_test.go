package store_test

import (
	"context"
	"sync"
	"testing"

	"chaski/internal/config"
	. "chaski/internal/store"
	"chaski/internal/store/storetest"
)

func TestMigrateIsSafeToRunConcurrently(t *testing.T) {
	st := storetest.New(t)
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			if err := st.Migrate(context.Background()); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
}

func TestSearchWidensAndSkipsItself(t *testing.T) {
	st := storetest.New(t)
	ctx := context.Background()
	add := func(sess *Session, kind, text string, payload map[string]any) {
		t.Helper()
		payload["content"] = text
		if _, err := st.AppendEvent(ctx, sess.ID, EventInput{Kind: kind, Payload: payload, SearchText: text}); err != nil {
			t.Fatal(err)
		}
	}
	old, err := st.CreateSession(ctx, NewSession{Title: "Old", WorkspacePath: "/w", Header: &config.RequestHeader{}})
	if err != nil {
		t.Fatal(err)
	}
	current, _ := st.CreateSession(ctx, NewSession{Title: "Current", WorkspacePath: "/w", Header: &config.RequestHeader{}})
	add(old, KindUserMessage, "my favourite color is teal", map[string]any{})
	add(old, KindUserMessage, "who are you", map[string]any{})
	add(old, KindToolCall, "session_search teal", map[string]any{"name": "session_search"})
	add(current, KindUserMessage, "what teal thing", map[string]any{})

	for query, want := range map[string]int{
		"teal":             1,
		"teal zeppelin":    1, // any term
		"who are":          1, // stop words only
		"teal -color":      0, // an exclusion is never widened
		"nothing matching": 0,
		"it's (a & | b":    0,
		"\x00\xff":         0,
	} {
		hits, err := st.SearchSessions(ctx, query, SearchOptions{ExcludeSession: &current.ID})
		if err != nil || len(hits) != want {
			t.Errorf("%q: %d hits, want %d (%v)", query, len(hits), want, err)
		}
	}
}

func TestEventsStoreAnyBytes(t *testing.T) {
	st := storetest.New(t)
	ctx := context.Background()
	sess, err := st.CreateSession(ctx, NewSession{Title: "", WorkspacePath: "/w", Header: &config.RequestHeader{HeaderHash: "h"}})
	if err != nil {
		t.Fatal(err)
	}
	text := "bin \x00 \xff\xfe end"
	if _, err := st.AppendEvent(ctx, sess.ID, EventInput{Kind: KindToolResult, Payload: map[string]any{"content": text}, SearchText: text}); err != nil {
		t.Fatal(err)
	}
	list, err := st.ListSessions(ctx, 10, false)
	if err != nil || len(list) != 1 || list[0].RequestHeader != nil {
		t.Fatalf("list must omit headers: %+v (%v)", list, err)
	}
	if err := st.UpdateSessionTitle(ctx, sess.ID, "Mine"); err != nil {
		t.Fatal(err)
	}
	_ = st.SetGeneratedTitle(ctx, sess.ID, "Generated")
	if got, _ := st.GetSession(ctx, sess.ID); got.Title != "Mine" || got.RequestHeader.HeaderHash != "h" {
		t.Fatalf("a generated title must not replace the user's: %+v", got)
	}
}
