package store_test

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"chaski/internal/config"
	. "chaski/internal/store"
	"chaski/internal/store/storetest"
)

func TestTimesAreUTC(t *testing.T) {
	// pgx would give times in the server's zone, and the web app orders sessions by them.
	saved := time.Local
	time.Local = time.FixedZone("ahead", 6*60*60)
	defer func() { time.Local = saved }()

	st := storetest.New(t)
	sess, err := st.CreateSession(context.Background(), NewSession{Title: "zones", WorkspacePath: "/tmp"})
	if err != nil {
		t.Fatal(err)
	}
	ev, err := st.AppendEvent(context.Background(), sess.ID, EventInput{Kind: KindUserMessage, Source: "web", Payload: map[string]any{"content": "hi"}})
	if err != nil {
		t.Fatal(err)
	}
	after, err := st.GetSession(context.Background(), sess.ID)
	if err != nil {
		t.Fatal(err)
	}
	for name, at := range map[string]time.Time{"created": sess.CreatedAt, "event": ev.CreatedAt, "updated": after.UpdatedAt} {
		if at.Location() != time.UTC {
			t.Errorf("%s time %s is in %s", name, at, at.Location())
		}
	}
}

func TestStoreParallelWritesFTSAndNotify(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	st := storetest.New(t)

	header, err := config.LoadSnapshot("../defaults/files")
	if err != nil {
		t.Fatalf("load snapshot: %v", err)
	}

	notifyCh := make(chan Notification, 256)
	listenCtx, stopListen := context.WithCancel(ctx)
	defer stopListen()
	go st.Listen(listenCtx, func(n Notification) {
		select {
		case notifyCh <- n:
		default:
		}
	})
	time.Sleep(150 * time.Millisecond)

	const workers = 20
	const eventsPerSession = 5
	var wg sync.WaitGroup
	errCh := make(chan error, workers)
	uniqueToken := fmt.Sprintf("chaskitoken%d", time.Now().UnixNano())

	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			sess, err := st.CreateSession(ctx, NewSession{Title: fmt.Sprintf("Session %d", id), WorkspacePath: "/tmp", Header: header})
			if err != nil {
				errCh <- err
				return
			}
			if sess.RequestHeader.HeaderHash != header.HeaderHash {
				errCh <- fmt.Errorf("header hash mismatch")
				return
			}
			for i := 0; i < eventsPerSession; i++ {
				text := fmt.Sprintf("worker %d step %d %s", id, i, uniqueToken)
				ev, err := st.AppendEvent(ctx, sess.ID, EventInput{
					Kind:       KindUserMessage,
					Source:     "web",
					Payload:    map[string]any{"content": text},
					SearchText: text,
				})
				if err != nil {
					errCh <- err
					return
				}
				if ev.Seq != int64(i+1) {
					errCh <- fmt.Errorf("expected seq %d, got %d", i+1, ev.Seq)
					return
				}
			}
			surf, err := st.DeriveSurface(ctx, sess.ID)
			if err != nil {
				errCh <- err
				return
			}
			if len(surf.Messages) != eventsPerSession {
				errCh <- fmt.Errorf("expected %d surface messages, got %d", eventsPerSession, len(surf.Messages))
			}
		}(w)
	}

	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Fatalf("parallel worker failed: %v", err)
	}

	hits, err := st.SearchSessions(ctx, uniqueToken, SearchOptions{Limit: 10})
	if err != nil {
		t.Fatalf("search failed: %v", err)
	}
	if len(hits) == 0 {
		t.Fatalf("expected FTS hits for %s", uniqueToken)
	}

	select {
	case n := <-notifyCh:
		if n.SessionID == "" {
			t.Fatalf("expected session_id in notification")
		}
	case <-time.After(3 * time.Second):
		t.Fatalf("timed out waiting for LISTEN/NOTIFY event")
	}
}

// TestSessionSeenLifecycle checks that a session with events after seen_at is unread,
// that MarkSessionSeen clears it, and that new events make it unread again.
func TestSessionSeenLifecycle(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	st := storetest.New(t)
	header, err := config.LoadSnapshot("../defaults/files")
	if err != nil {
		t.Fatalf("load snapshot: %v", err)
	}

	sess, err := st.CreateSession(ctx, NewSession{Title: "Seen", WorkspacePath: "/tmp", Header: header})
	if err != nil {
		t.Fatalf("create session: %v", err)
	}
	if sess.SeenAt != nil {
		t.Fatal("a fresh session has no seen_at")
	}

	appendMsg := func() {
		_, err := st.AppendEvent(ctx, sess.ID, EventInput{
			Kind: KindUserMessage, Source: "web",
			Payload: map[string]any{"content": "hello"}, SearchText: "hello",
		})
		if err != nil {
			t.Fatalf("append event: %v", err)
		}
	}
	got := func() *Session {
		t.Helper()
		s, err := st.GetSession(ctx, sess.ID)
		if err != nil {
			t.Fatalf("get session: %v", err)
		}
		return s
	}

	appendMsg()
	if s := got(); s.SeenAt != nil {
		t.Fatal("an event on an unopened session must leave seen_at empty")
	}

	if err := st.MarkSessionSeen(ctx, sess.ID); err != nil {
		t.Fatalf("mark seen: %v", err)
	}
	if s := got(); s.SeenAt == nil {
		t.Fatal("MarkSessionSeen must set seen_at")
	}

	appendMsg()
	if s := got(); s.SeenAt != nil {
		t.Fatal("a new event must clear seen_at")
	}
}

func TestFinishSessionTurnRecordsOutcome(t *testing.T) {
	st := storetest.New(t)
	ctx := context.Background()
	sess, err := st.CreateSession(ctx, NewSession{
		WorkspacePath: t.TempDir(),
	})
	if err != nil {
		t.Fatalf("create session: %v", err)
	}
	if err := st.FinishSessionTurn(ctx, sess.ID, "failed"); err != nil {
		t.Fatalf("finish failed: %v", err)
	}
	got, err := st.GetSessionMeta(ctx, sess.ID)
	if err != nil {
		t.Fatalf("get session: %v", err)
	}
	if got.Status != "idle" || got.LastOutcome != "failed" {
		t.Fatalf("got status=%q last_outcome=%q, want idle/failed", got.Status, got.LastOutcome)
	}
	if err := st.FinishSessionTurn(ctx, sess.ID, "ok"); err != nil {
		t.Fatalf("finish ok: %v", err)
	}
	got, err = st.GetSessionMeta(ctx, sess.ID)
	if err != nil {
		t.Fatalf("get session: %v", err)
	}
	if got.Status != "idle" || got.LastOutcome != "ok" {
		t.Fatalf("got status=%q last_outcome=%q, want idle/ok", got.Status, got.LastOutcome)
	}
}
