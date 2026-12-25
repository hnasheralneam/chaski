package agent

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"chaski/internal/compaction"
	"chaski/internal/config"
	"chaski/internal/store"
)

func (h *harness) idle() {
	h.t.Helper()
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		if sess, err := h.st.GetSession(context.Background(), h.sess.ID); err == nil && sess.Status == "idle" && !h.mgr.Actor(h.sess.ID).IsBusy() {
			return
		}
	}
	h.t.Fatal("the session never became idle")
}

// asked waits until the model has received n requests.
func (h *harness) asked(n int) {
	h.t.Helper()
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(time.Millisecond) {
		h.mu.Lock()
		got := len(h.reqs)
		h.mu.Unlock()
		if got >= n {
			return
		}
	}
	h.t.Fatalf("request %d never reached the model", n)
}

func TestQueueUpdatesArriveInOrder(t *testing.T) {
	h := newHarness(t, &config.Config{}, func(n int, _ wireReq) string {
		if n%2 == 1 {
			return "HANG"
		}
		return text("ok")
	})
	events, unsub := h.mgr.Subscribe()
	defer unsub()
	for round := range 15 {
		h.mgr.Queue(h.sess.ID, "first", "web")
		h.asked(2*round + 1)
		h.mgr.Interrupt(h.sess.ID, "instead", "web")
		h.wait("the second answer", func(evs []store.Event) bool { return count(evs, store.KindAssistantMessage, "ok") == round+1 })
		h.idle()
		last := -1
		for len(events) > 0 {
			if ev := <-events; ev.Type == "queue_updated" {
				last = len(ev.Queue)
			}
		}
		if last != 0 {
			t.Fatalf("round %d: clients still see %d queued messages", round, last)
		}
	}
}

func TestQueueEditAndCancel(t *testing.T) {
	h := newHarness(t, &config.Config{}, func(n int, _ wireReq) string {
		if n == 1 {
			return "HANG"
		}
		return text("ok")
	})
	h.mgr.Queue(h.sess.ID, "first", "web")
	h.asked(1)
	keep := h.mgr.Queue(h.sess.ID, "typo", "web")
	drop := h.mgr.Queue(h.sess.ID, "never mind", "web")
	a := h.mgr.Actor(h.sess.ID)
	if !a.EditQueued(keep.ID, "fixed") || !a.CancelQueued(drop.ID) || a.EditQueued("nope", "x") || a.CancelQueued(drop.ID) {
		t.Fatal("queue edits were not applied exactly once")
	}
	h.mgr.Stop(h.sess.ID)
	h.mgr.Release(h.sess.ID)
	evs := h.wait("the edited message", func(evs []store.Event) bool { return count(evs, store.KindAssistantMessage, "ok") == 1 })
	if count(evs, store.KindUserMessage, "fixed") != 1 || count(evs, store.KindUserMessage, "typo") != 0 || count(evs, store.KindUserMessage, "never mind") != 0 {
		t.Fatal("the queue was not sent as edited")
	}
}

func TestStopOnlyEndsTheTurnItWasMeantFor(t *testing.T) {
	h := newHarness(t, &config.Config{}, func(int, wireReq) string { return "HANG" })
	h.mgr.Queue(h.sess.ID, "later turn", "web")
	h.waitFor(store.KindUserMessage, "later turn")
	a := h.mgr.Actor(h.sess.ID)
	a.stop("an-earlier-message")
	if !a.IsBusy() {
		t.Fatal("a stale stop ended someone else's turn")
	}
}

func TestDeleteEndsEverything(t *testing.T) {
	h := newHarness(t, &config.Config{}, func(n int, _ wireReq) string {
		if n == 1 {
			return call("execute", `{"command":"sleep 60","run_in_background":true}`)
		}
		return "HANG"
	})
	h.mgr.Queue(h.sess.ID, "go", "web")
	h.waitFor(store.KindToolResult, "background")
	jobs := h.mgr.Jobs(h.sess.ID)
	if len(jobs) != 1 {
		t.Fatalf("jobs = %+v", jobs)
	}
	h.mgr.grant(h.sess.ID, "execute", "why")
	h.mgr.Delete(h.sess.ID)
	if err := h.st.DeleteSession(context.Background(), h.sess.ID); err != nil {
		t.Fatal(err)
	}
	// A report that arrives late must not bring the session back.
	h.mgr.wake(h.sess.ID, newMessage("late", SourceJob, nil))
	time.Sleep(100 * time.Millisecond)
	h.mgr.mu.Lock()
	_, alive := h.mgr.actors[h.sess.ID]
	h.mgr.mu.Unlock()
	if alive || len(h.mgr.Jobs(h.sess.ID)) != 0 || h.mgr.isGranted(h.sess.ID, "execute", "why") {
		t.Fatalf("left behind: actor=%v jobs=%d", alive, len(h.mgr.Jobs(h.sess.ID)))
	}
}

func TestDeleteStopsATurnBeforeItStartsMore(t *testing.T) {
	h := newHarness(t, &config.Config{}, func(n int, _ wireReq) string {
		return call("execute", `{"command":"sleep 60","run_in_background":true}`)
	})
	h.mgr.Queue(h.sess.ID, "go", "web")
	h.waitFor(store.KindToolResult, "background")
	h.mgr.Delete(h.sess.ID)
	if left := h.mgr.Jobs(h.sess.ID); len(left) != 0 {
		t.Fatalf("%d commands outlived their session", len(left))
	}
}

// slowCompactor waits until it is canceled.
type slowCompactor struct{ started chan struct{} }

func (slowCompactor) MaybeCompact(context.Context, *store.Session, func() compaction.Context) (bool, error) {
	return false, nil
}
func (slowCompactor) RepairOverflow(context.Context, *store.Session, func() compaction.Context) (bool, error) {
	return false, nil
}
func (c slowCompactor) CompactManual(ctx context.Context, _ *store.Session, _ func() compaction.Context) (bool, error) {
	close(c.started)
	<-ctx.Done()
	return false, ctx.Err()
}

func TestCompactionCanBeStopped(t *testing.T) {
	h := newHarness(t, &config.Config{}, func(int, wireReq) string { return text("ok") })
	c := slowCompactor{make(chan struct{})}
	h.mgr.SetCompactor(c)
	result := make(chan error, 1)
	go func() { result <- h.mgr.Compact(context.Background(), h.sess.ID) }()
	<-c.started
	if err := h.mgr.Compact(context.Background(), h.sess.ID); !errors.Is(err, ErrBusy) {
		t.Fatalf("a second compaction: %v", err)
	}
	if !h.mgr.Actor(h.sess.ID).IsBusy() {
		t.Fatal("compacting counts as busy")
	}
	h.mgr.Stop(h.sess.ID)
	select {
	case err := <-result:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Stop did not end the compaction")
	}
	h.mgr.Queue(h.sess.ID, "still there?", "web")
	h.waitFor(store.KindAssistantMessage, "ok")
	h.idle()
}

func TestRestartWhileCompactingIsNotAnInterruptedTurn(t *testing.T) {
	h := newHarness(t, &config.Config{}, func(int, wireReq) string { return text("ok") })
	ctx := context.Background()
	h.mgr.Queue(h.sess.ID, "hi", "web")
	h.waitFor(store.KindAssistantMessage, "ok")
	h.idle()
	_ = h.st.UpdateSessionStatus(ctx, h.sess.ID, "compacting")
	if err := h.mgr.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	evs, _ := h.st.ListEvents(ctx, h.sess.ID)
	sess, _ := h.st.GetSession(ctx, h.sess.ID)
	if count(evs, store.KindRunInterrupted, "") != 0 || sess.Status != "idle" {
		t.Fatalf("status = %s, events = %d", sess.Status, len(evs))
	}
}

func TestReloadToolsReplacesTheHeader(t *testing.T) {
	h := newHarness(t, &config.Config{}, func(int, wireReq) string { return text("ok") })
	ctx := context.Background()
	_ = h.st.UpdateSessionHeader(ctx, h.sess.ID, &config.RequestHeader{SystemPrompt: "old"})
	header, err := h.mgr.ReloadTools(ctx, h.sess.ID)
	if err != nil {
		t.Fatal(err)
	}
	sess, _ := h.st.GetSession(ctx, h.sess.ID)
	if sess.RequestHeader.HeaderHash != header.HeaderHash || strings.HasPrefix(sess.RequestHeader.SystemPrompt, "old") {
		t.Fatal("the session kept its old header")
	}
}
