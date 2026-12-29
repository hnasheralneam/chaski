package agent

import (
	"context"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"chaski/internal/config"
	"chaski/internal/store"

	"github.com/google/uuid"
)

func TestHelperSlots(t *testing.T) {
	var h helperSlots
	var busy, most atomic.Int64
	limit := func() int { return 3 }
	var wg sync.WaitGroup
	for i := range 60 {
		wg.Go(func() {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if i%5 == 0 {
				time.AfterFunc(time.Duration(i)*100*time.Microsecond, cancel)
			}
			free, ok := h.take(ctx, limit)
			if !ok {
				return
			}
			n := busy.Add(1)
			for m := most.Load(); n > m && !most.CompareAndSwap(m, n); m = most.Load() {
			}
			time.Sleep(time.Millisecond)
			busy.Add(-1)
			free()
		})
	}
	wg.Wait()
	if h.busy != 0 || len(h.queue) != 0 || most.Load() != 3 {
		t.Fatalf("busy=%d queue=%d most=%d", h.busy, len(h.queue), most.Load())
	}

	one := func() int { return 1 }
	free, _ := h.take(t.Context(), one)
	stopped, closed := uuid.New(), uuid.New()
	results := make(chan bool, 2)
	for _, id := range []uuid.UUID{stopped, closed} {
		go func() {
			ctx, done := h.start(context.Background(), id)
			defer done()
			_, ok := h.take(ctx, one)
			results <- ok
		}()
	}
	for queued := 0; queued < 2; time.Sleep(time.Millisecond) {
		h.mu.Lock()
		queued = len(h.queue)
		h.mu.Unlock()
	}
	h.stop(stopped)
	first := <-results
	h.close()
	if first || <-results {
		t.Fatal("neither may start")
	}
	free()
	ctx, done := h.start(context.Background(), uuid.New())
	defer done()
	if _, ok := h.take(ctx, one); ok {
		t.Fatal("nothing starts after closing")
	}
}

func TestWaitingSubagentCanBeStopped(t *testing.T) {
	h := newHarness(t, &config.Config{Agent: config.AgentConfig{MaxSubagents: 1}}, func(n int, r wireReq) string {
		switch {
		case n == 1:
			return call("subagent", `{"description":"first job","task":"job A","run_in_background":true}`, "subagent", `{"description":"second job","task":"job B","run_in_background":true}`)
		case strings.HasSuffix(r.last().Content, "job A"), strings.HasSuffix(r.last().Content, "job B"):
			return "HANG"
		}
		return text("ok")
	})
	h.mgr.Queue(h.sess.ID, "go", "web")
	h.waitFor(store.KindAssistantMessage, "ok")
	children, _ := h.st.ChildSessions(t.Context(), h.sess.ID)
	if len(children) != 2 || !h.mgr.Actor(h.sess.ID).hasBackgroundWork() {
		t.Fatalf("children = %+v", children)
	}
	working := func() bool {
		list, err := h.st.ListSessions(t.Context(), 10)
		if err != nil || len(list) != 1 {
			t.Fatalf("sessions = %+v (%v)", list, err)
		}
		h.mgr.MarkSubagentsWorking(list)
		return list[0].SubagentsWorking
	}
	if !working() {
		t.Fatal("a session with background subagents must be listed as having them at work")
	}
	for _, c := range children { // whichever waits, and the one that runs
		h.mgr.Stop(c.ID)
	}
	h.wait("both reports", func(evs []store.Event) bool { return count(evs, store.KindUserMessage, "The user stopped") == 2 })
	for end := time.Now().Add(5 * time.Second); h.mgr.helpers.inBackground(h.sess.ID); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("background work must end")
		}
	}
	if working() {
		t.Fatal("the subagents have ended")
	}
}
