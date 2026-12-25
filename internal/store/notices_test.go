package store_test

import (
	"context"
	"fmt"
	"testing"

	"chaski/internal/store"
	"chaski/internal/store/storetest"
)

func TestNotices(t *testing.T) {
	st, ctx := storetest.New(t), context.Background()
	sess, err := st.CreateSession(ctx, store.NewSession{Title: "Old"})
	if err != nil {
		t.Fatal(err)
	}
	for i := range 103 {
		if err := st.AddNotice(ctx, sess.ID, fmt.Sprintf("n%d\x00", i), i == 102); err != nil {
			t.Fatal(err)
		}
	}
	if err := st.UpdateSessionTitle(ctx, sess.ID, "New"); err != nil {
		t.Fatal(err)
	}
	list, err := st.Notices(ctx)
	if err != nil || len(list) != 100 {
		t.Fatalf("kept %d notices, %v", len(list), err)
	}
	if n := list[0]; n.Body != "n102\uFFFD" || !n.Urgent || n.Title != "New" || n.ReadAt != nil {
		t.Fatalf("newest = %+v", n)
	}
	if err := st.MarkNoticesRead(ctx, []int64{list[0].ID}); err != nil {
		t.Fatal(err)
	}
	if list, _ = st.Notices(ctx); list[0].ReadAt == nil || list[1].ReadAt != nil {
		t.Fatal("only the named notice must be read")
	}
	if err := st.DeleteSession(ctx, sess.ID); err != nil {
		t.Fatal(err)
	}
	if list, err = st.Notices(ctx); err != nil || list == nil || len(list) != 0 {
		t.Fatalf("a deleted session left %v, %v", list, err)
	}
}
