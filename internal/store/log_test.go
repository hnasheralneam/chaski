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
