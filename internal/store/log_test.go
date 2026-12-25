package store_test

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"testing"

	. "chaski/internal/store"
	"chaski/internal/store/storetest"
)

// TestLogCacheAgreesWithTheDatabase reads logs through the cache while they grow, are rewound, and overflow its budget.
func TestLogCacheAgreesWithTheDatabase(t *testing.T) {
	st := storetest.New(t)
	ctx := context.Background()
	big := strings.Repeat("x", 180_000)
	var wg sync.WaitGroup
	for n := range 6 {
		wg.Go(func() {
			sess, err := st.CreateSession(ctx, NewSession{WorkspacePath: "/w"})
			if err != nil {
				t.Error(err)
				return
			}
			var readers sync.WaitGroup
			for i := range 45 {
				in := EventInput{Kind: KindUserMessage, Payload: map[string]string{"content": fmt.Sprintf("%d-%d %s", n, i, big)}}
				if i == 20 {
					in = EventInput{Kind: KindRewind, Payload: map[string]int{"from_seq": 11}}
				}
				if _, err := st.AppendEvent(ctx, sess.ID, in); err != nil {
					t.Error(err)
					return
				}
				readers.Go(func() {
					events, err := st.ListEvents(ctx, sess.ID)
					if err != nil || len(events) <= i {
						t.Errorf("an event that was saved is missing: %d of %d, %v", len(events), i+1, err)
						return
					}
					for k := range events {
						if events[k].Seq != int64(k+1) {
							t.Errorf("event %d has seq %d", k, events[k].Seq)
						}
					}
				})
			}
			readers.Wait()
			got, _ := st.DeriveSurface(ctx, sess.ID)
			again, _ := st.DeriveSurface(ctx, sess.ID)
			direct, err := st.ReadEventsRange(ctx, sess.ID, 1, 0)
			want := BuildSurface(direct)
			if err != nil || !reflect.DeepEqual(got, want) || !reflect.DeepEqual(again, want) || len(want.Messages) != 34 {
				t.Errorf("the cached conversation differs from the saved one: %d and %d messages", len(got.Messages), len(want.Messages))
			}
			if err := st.DeleteSession(ctx, sess.ID); err != nil {
				t.Error(err)
			}
			if left, _ := st.ListEvents(ctx, sess.ID); len(left) != 0 {
				t.Errorf("%d events of a deleted session are still served", len(left))
			}
		})
	}
	wg.Wait()
}

func TestCallersCannotSpoilEachOther(t *testing.T) {
	st := storetest.New(t)
	ctx := context.Background()
	sess, _ := st.CreateSession(ctx, NewSession{WorkspacePath: "/w"})
	for i := range 3 {
		_, _ = st.AppendEvent(ctx, sess.ID, EventInput{Kind: KindUserMessage, Payload: map[string]int{"n": i}})
	}
	a, _ := st.ListEvents(ctx, sess.ID)
	_ = append(a, Event{Seq: 99, Payload: json.RawMessage(`{}`)})
	_, _ = st.AppendEvent(ctx, sess.ID, EventInput{Kind: KindUserMessage, Payload: map[string]int{"n": 3}})
	if b, _ := st.ListEvents(ctx, sess.ID); len(b) != 4 || b[3].Seq != 4 || len(a) != 3 {
		t.Fatalf("%d and %d events", len(a), len(b))
	}
}

// TestLiveEventsGiveTheSameConversation compares the part of the log that is kept in memory with the whole of it.
func TestLiveEventsGiveTheSameConversation(t *testing.T) {
	st := storetest.New(t)
	ctx := context.Background()
	sess, err := st.CreateSession(ctx, NewSession{WorkspacePath: "/w"})
	if err != nil {
		t.Fatal(err)
	}
	add := func(kind string, payload any) int64 {
		t.Helper()
		ev, err := st.AppendEvent(ctx, sess.ID, EventInput{Kind: kind, Payload: payload})
		if err != nil {
			t.Fatal(err)
		}
		return ev.Seq
	}
	check := func(what string, first int64) {
		t.Helper()
		whole, _ := st.ListEvents(ctx, sess.ID)
		live, err := st.LiveEvents(ctx, sess.ID)
		if err != nil || live[0].Seq != first {
			t.Fatalf("%s: starts at %d, want %d (%v)", what, live[0].Seq, first, err)
		}
		if a, b := BuildSurface(whole), BuildSurface(live); !reflect.DeepEqual(a.Messages, b.Messages) || a.LastContextHash != b.LastContextHash {
			t.Fatalf("%s:\n%+v\n%+v", what, a.Messages, b.Messages)
		}
	}
	say := func(n int) (last int64) {
		for i := range n {
			last = add(KindUserMessage, map[string]string{"content": fmt.Sprint("m", i)})
		}
		return last
	}
	fold := func(end int64) int64 {
		return add(KindCompactionSum, Checkpoint{Content: fmt.Sprint("up to ", end), WireContent: "all of it", ContextHash: "h", SurfaceOp: SurfaceOp{Op: "replace", StartSeq: 1, EndSeq: end}})
	}
	say(10)
	check("plain", 1)
	first := fold(6)
	check("fold", 7)
	say(4)
	check("after the fold", 7)
	second := fold(13)
	check("second fold", 14)
	say(2)
	add(KindRewind, map[string]int64{"from_seq": second + 1})
	check("rewind after the fold", 14)
	add(KindRewind, map[string]int64{"from_seq": second})
	check("rewind takes the second fold back", 7)
	add(KindRewind, map[string]int64{"from_seq": first - 1})
	check("and the first", 1)
	say(3)
	check("goes on", 1)
}
