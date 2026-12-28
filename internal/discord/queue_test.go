package discord

import (
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestStreamQueueKeepsAllTextInOrder(t *testing.T) {
	q := newStreamQueue()
	a, b := uuid.New(), uuid.New()
	var want strings.Builder
	for i := range 5000 { // more than any fixed queue held
		s := string(rune('a' + i%26))
		want.WriteString(s)
		q.add(a, s, false)
		q.add(b, "x", false)
	}
	q.add(a, "", true)
	q.add(a, "next", false)

	steps := q.take()
	if len(steps) != 3 {
		t.Fatalf("got %d steps, want 3", len(steps))
	}
	if steps[0].session != a || steps[0].delta.String() != want.String() || !steps[0].end {
		t.Error("the first step of a is not whole")
	}
	if steps[1].session != b || steps[1].delta.Len() != 5000 || steps[1].end {
		t.Error("the text of b is not whole")
	}
	if steps[2].session != a || steps[2].delta.String() != "next" || steps[2].end {
		t.Error("the text after the end of a step does not start a new one")
	}
	if len(q.take()) != 0 {
		t.Error("steps were left behind")
	}
}
