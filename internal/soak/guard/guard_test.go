//go:build soak

package guard

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	. "chaski/internal/soak/lab"
	"chaski/internal/store"
)

// A model that goes around in circles of 1 to 6 different calls. How long until Chaski stops it?
func TestCyclesOfReads(t *testing.T) {
	for period := 1; period <= 6; period++ {
		t.Run(fmt.Sprint("period", period), func(t *testing.T) {
			t.Parallel()
			l := New(t, 0)
			for i := range period {
				_ = os.WriteFile(filepath.Join(l.Dir, fmt.Sprintf("f%d.txt", i)), []byte(fmt.Sprint("same ", i)), 0o644)
			}
			s := l.Session("k", "", func(r Request) Reply {
				return Do("read", map[string]any{"path": fmt.Sprintf("f%d.txt", r.N%period)})
			})
			res := l.Run(s, "go")
			Report(t, "stopped by loop guard=%v after %d calls (%s)", res.Looped, l.Count(s, store.KindToolCall, ""), res.Problem)
		})
	}
}

// The same command whose output differs only by a clock or a duration, as every test runner prints.
func TestCycleWithClockInOutput(t *testing.T) {
	l := New(t, 0)
	s := l.Session("k", "", func(r Request) Reply {
		return Do("execute", map[string]any{"command": "echo '1 failed in' $(date +%N)ns"})
	})
	res := l.Run(s, "go")
	Report(t, "stopped by loop guard=%v after %d calls (%s)", res.Looped, l.Count(s, store.KindToolCall, ""), res.Problem)
}

// A value flipped back and forth in a file, with a check after each edit.
func TestToggleEdits(t *testing.T) {
	flip := func(r Request, check bool) Reply {
		a, b := "timeout = 30", "timeout = 60"
		i := r.N
		if check {
			if i%2 == 1 {
				return Do("execute", map[string]any{"command": "grep timeout conf"})
			}
			i /= 2
		}
		if i%2 == 1 {
			a, b = b, a
		}
		return Do("edit", map[string]any{"path": "conf", "old_string": a, "new_string": b})
	}
	for _, check := range []bool{false, true} {
		l := New(t, 0)
		_ = os.WriteFile(filepath.Join(l.Dir, "conf"), []byte("timeout = 30\n"), 0o644)
		s := l.Session("k", "", func(r Request) Reply { return flip(r, check) })
		res := l.Run(s, "go")
		Report(t, "one turn, check between edits=%v: stopped=%v after %d flips", check, res.Looped, l.Count(s, store.KindToolCall, `"edit"`))
	}
	// One flip per turn: the user, a goal, or a schedule asks again and again.
	l := New(t, 0)
	_ = os.WriteFile(filepath.Join(l.Dir, "conf"), []byte("timeout = 30\n"), 0o644)
	flips := 0
	s := l.Session("k", "", func(r Request) Reply {
		if r.N%2 == 1 {
			return Say("Changed the timeout.")
		}
		flips++
		return flip(Request{N: flips - 1}, false)
	})
	if _, err := l.Mgr.Goal(context.Background(), s.ID, "Make the timeout right"); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(40 * time.Second); time.Now().Before(deadline); time.Sleep(100 * time.Millisecond) {
		if g, _ := l.Store.GetSession(context.Background(), s.ID); g.Goal.Status != store.GoalActive {
			Report(t, "goal: %s after %d rounds and %d flips of one line (note: %s)", g.Goal.Status, g.Goal.Rounds, l.Count(s, store.KindToolCall, `"edit"`), g.Goal.Note)
			return
		}
	}
	t.Fatal("goal still running")
}
