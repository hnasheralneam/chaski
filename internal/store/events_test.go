package store_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	. "chaski/internal/store"
	"chaski/internal/store/storetest"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// TestAppendsToOneSessionGetContiguousSeqs checks that appends racing on one session take the seqs 1..N, each once.
// The row lock of the statement's UPDATE puts them in order.
func TestAppendsToOneSessionGetContiguousSeqs(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	st := storetest.New(t)
	sess, err := st.CreateSession(ctx, NewSession{WorkspacePath: "/w"})
	if err != nil {
		t.Fatal(err)
	}

	const writers, each = 16, 8
	type appended struct{ id, seq int64 }
	var (
		wg       sync.WaitGroup
		start    = make(chan struct{})
		events   = make(chan appended, writers*each)
		failures = make(chan error, writers)
	)
	for range writers {
		wg.Go(func() {
			<-start
			for i := range each {
				ev, err := st.AppendEvent(ctx, sess.ID, EventInput{Kind: KindUserMessage, Payload: map[string]int{"n": i}})
				if err != nil {
					failures <- err
					return
				}
				events <- appended{ev.ID, ev.Seq}
			}
		})
	}
	close(start)
	wg.Wait()
	close(failures)
	for err := range failures {
		t.Fatal(err)
	}

	seqs, ids := map[int64]bool{}, map[int64]bool{}
	close(events)
	for ev := range events {
		if ev.seq < 1 || ev.seq > writers*each || seqs[ev.seq] || ids[ev.id] {
			t.Errorf("event %d got seq %d, which is outside 1..%d or taken already", ev.id, ev.seq, writers*each)
		}
		seqs[ev.seq], ids[ev.id] = true, true
	}

	saved, err := st.ReadEventsRange(ctx, sess.ID, 1, 0)
	if err != nil || len(saved) != writers*each {
		t.Fatalf("%d events are saved, want %d (%v)", len(saved), writers*each, err)
	}
	for i, ev := range saved {
		if ev.Seq != int64(i+1) {
			t.Errorf("the %dth event has seq %d", i+1, ev.Seq)
		}
	}
	if meta, err := st.GetSessionMeta(ctx, sess.ID); err != nil || meta.LastSeq != writers*each {
		t.Errorf("the session ends at seq %d, want %d (%v)", meta.LastSeq, writers*each, err)
	}
}

func TestAppendToAMissingSessionIsNoRows(t *testing.T) {
	st := storetest.New(t)
	id := uuid.New()
	_, err := st.AppendEvent(context.Background(), id, EventInput{Kind: KindUserMessage, Payload: map[string]string{"content": "hi"}})
	if !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("err = %v, want one that wraps pgx.ErrNoRows", err)
	}
	if !strings.Contains(err.Error(), "lock session "+id.String()) {
		t.Errorf("err = %v, want it to name the session", err)
	}
}

// TestAppendWaitsForTheSessionRow checks that an append queues on the session row's lock, and counts from the last_seq
// it finds once the lock is free rather than from one read before it.
func TestAppendWaitsForTheSessionRow(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	st, dsn := ownDatabase(t)
	sess, err := st.CreateSession(ctx, NewSession{WorkspacePath: "/w"})
	if err != nil {
		t.Fatal(err)
	}
	other, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close(ctx)
	tx, err := other.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `SELECT last_seq FROM sessions WHERE id = $1 FOR UPDATE`, sess.ID); err != nil {
		t.Fatal(err)
	}

	type outcome struct {
		seq int64
		err error
	}
	done := make(chan outcome, 1)
	go func() {
		ev, err := st.AppendEvent(ctx, sess.ID, EventInput{Kind: KindUserMessage, Payload: map[string]string{"content": "hi"}})
		var seq int64
		if ev != nil {
			seq = ev.Seq
		}
		done <- outcome{seq, err}
	}()
	select {
	case o := <-done:
		t.Fatalf("the append finished with seq %d and %v without waiting for the row", o.seq, o.err)
	case <-time.After(200 * time.Millisecond):
	}

	// What the writer that holds the row leaves behind is where the append must continue.
	if _, err := tx.Exec(ctx, `UPDATE sessions SET last_seq = last_seq + 5 WHERE id = $1`, sess.ID); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	select {
	case o := <-done:
		if o.err != nil {
			t.Fatal(o.err)
		}
		if o.seq != 6 {
			t.Errorf("the append took seq %d, want 6", o.seq)
		}
	case <-ctx.Done():
		t.Fatal("the append did not finish once the row was free")
	}
}

// TestEventNotificationCarriesTheEvent checks the note that listeners get for an appended event, to the byte.
func TestEventNotificationCarriesTheEvent(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	st, dsn := ownDatabase(t)
	listener, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close(ctx)
	if _, err := listener.Exec(ctx, "LISTEN "+NotifyChannel); err != nil {
		t.Fatal(err)
	}
	next := func() string {
		t.Helper()
		n, err := listener.WaitForNotification(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return n.Payload
	}

	sess, err := st.CreateSession(ctx, NewSession{WorkspacePath: "/w"})
	if err != nil {
		t.Fatal(err)
	}
	if got := next(); got != fmt.Sprintf(`{"type":"session_created","session_id":"%s"}`, sess.ID) {
		t.Fatalf("first notification is %s", got)
	}
	ev, err := st.AppendEvent(ctx, sess.ID, EventInput{Kind: KindToolCall, Source: "web", Payload: map[string]string{"id": "call_1"}})
	if err != nil {
		t.Fatal(err)
	}
	want, _ := json.Marshal(map[string]any{"type": "event", "session_id": sess.ID.String(), "seq": ev.Seq, "kind": ev.Kind})
	if got := next(); got != string(want) {
		t.Errorf("notification is %s, want %s", got, want)
	}
}

// ownDatabase gives a database like storetest.New does, and its URL for connections of the test's own.
func ownDatabase(t *testing.T) (*Store, string) {
	t.Helper()
	base := os.Getenv("TEST_DATABASE_URL")
	if base == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	ctx := context.Background()
	admin, err := pgx.Connect(ctx, base)
	if err != nil {
		t.Fatal(err)
	}
	name := "chaski_test_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+name); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = admin.Exec(ctx, "DROP DATABASE "+name+" WITH (FORCE)")
		_ = admin.Close(ctx)
	})
	u, err := url.Parse(base)
	if err != nil {
		t.Fatal(err)
	}
	u.Path = "/" + name
	st, err := New(ctx, u.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)
	return st, u.String()
}
