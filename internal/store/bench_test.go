package store_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	. "chaski/internal/store"
	"chaski/internal/store/storetest"
)

func BenchmarkSurfaceOfALongSession(b *testing.B) {
	st := storetest.New(b)
	ctx := context.Background()
	sess, _ := st.CreateSession(ctx, NewSession{WorkspacePath: "/w"})
	out := strings.Repeat("some output of a tool\n", 180)
	for i := range 1500 {
		_, _ = st.AppendEvent(ctx, sess.ID, EventInput{Kind: KindUserMessage, Payload: map[string]string{"content": fmt.Sprint(i)}})
		_, _ = st.AppendEvent(ctx, sess.ID, EventInput{Kind: KindToolResult, Payload: map[string]string{"tool_call_id": fmt.Sprint(i), "content": out}})
	}
	b.ReportAllocs()
	for b.Loop() {
		if _, err := st.DeriveSurface(ctx, sess.ID); err != nil {
			b.Fatal(err)
		}
	}
}
