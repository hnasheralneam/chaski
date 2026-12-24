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

func TestSearchLimitsAndHyphens(t *testing.T) {
	st := storetest.New(t)
	ctx := context.Background()
	sess, err := st.CreateSession(ctx, NewSession{WorkspacePath: "/w", Header: &config.RequestHeader{}, DiscordMsgID: "m1", DiscordThreadID: "t1"})
	if err != nil {
		t.Fatal(err)
	}
	for range 30 {
		_, _ = st.AppendEvent(ctx, sess.ID, EventInput{Kind: KindUserMessage, Payload: map[string]any{"content": "x"}, SearchText: "the auto-compaction threshold"})
	}
	if hits, err := st.SearchSessions(ctx, "auto-compaction zeppelin", SearchOptions{Limit: 200}); err != nil || len(hits) != 30 {
		t.Fatalf("a hyphen inside a word is not an exclusion, and a high limit is not a low one: %d hits, %v", len(hits), err)
	}
	if found, err := st.GetSessionByDiscordThread(ctx, "t1"); err != nil || found.ID != sess.ID {
		t.Fatalf("%v %v", found, err)
	}
	// Sessions without a thread do not collide with each other.
	for range 2 {
		if s, err := st.CreateSession(ctx, NewSession{WorkspacePath: "/w"}); err != nil || s.DiscordThreadID != nil {
			t.Fatalf("%+v %v", s, err)
		}
	}
}
