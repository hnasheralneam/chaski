package store

import (
	"context"
	"fmt"
	"os"
	"sync"
	"testing"
	"time"

	"chaski/internal/config"
)

func testDSN() string {
	if dsn := os.Getenv("DATABASE_URL"); dsn != "" {
		return dsn
	}
	return "postgres://chaski:chaski@localhost:5432/chaski?sslmode=disable"
}

func TestStoreParallelWritesFTSAndNotify(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	st, err := New(ctx, testDSN())
	if err != nil {
		t.Fatalf("connect store: %v", err)
	}
	defer st.Close()

	header, err := config.LoadSnapshot("../../data")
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
			sess, err := st.CreateSession(ctx, fmt.Sprintf("Session %d", id), "main", "/tmp", header)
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
