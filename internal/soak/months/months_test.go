//go:build soak

package months

import (
	"context"
	"fmt"
	"io"
	"log"
	"math/rand/v2"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"chaski/internal/agent"
	. "chaski/internal/soak/lab"
	"chaski/internal/store"
)

const (
	days     = 180
	window   = 24000
	bigFiles = 24
)

// persona answers like an agent at work: a few tool calls, then an answer. Each session has its own random stream.
func persona(seed uint64, child bool) func(Request) Reply {
	var mu sync.Mutex
	rng := rand.New(rand.NewPCG(seed, 7))
	return func(r Request) Reply {
		mu.Lock()
		defer mu.Unlock()
		if strings.Contains(r.Last().Content, "SUBTASK") {
			return Say("Subtask report: nothing unusual.")
		}
		switch p := rng.IntN(100); {
		case p < 24:
			return Say("Done with this part. " + strings.Repeat("Some explanation. ", rng.IntN(60)))
		case p < 50:
			return Do("read", map[string]any{"path": fmt.Sprintf("src/f%d.txt", rng.IntN(bigFiles))})
		case p < 72: // flips a shared setting back or forth, from whatever it believes the value is
			a, b := "mode = fast", "mode = safe"
			if rng.IntN(2) == 0 {
				a, b = b, a
			}
			return Do("edit", map[string]any{"path": "settings.conf", "old_string": a, "new_string": b})
		case p < 80:
			return Do("grep", map[string]any{"pattern": "mode", "path": "settings.conf"})
		case p < 85:
			return Do("execute", map[string]any{"command": "cat settings.conf; date +%N"})
		case p < 90:
			return Do("todo_write", map[string]any{"todos": []map[string]string{{"content": "step one", "status": "completed"}, {"content": fmt.Sprint("step ", r.N), "status": "in_progress"}}})
		case p < 93:
			return Do("session_search", map[string]any{"query": "setting mode"})
		case p < 94:
			return Do("wiki_write", map[string]any{"slug": fmt.Sprint("page", rng.IntN(8)), "content": fmt.Sprint("# Page\nvalue ", rng.IntN(1000), "\n")})
		case p < 96 && !child:
			return Reply{Calls: []Call{MakeCall("subagent", map[string]any{"description": "look", "task": "SUBTASK a"}), MakeCall("subagent", map[string]any{"description": "look", "task": "SUBTASK b"})}}
		case p < 97:
			return Reply{Calls: []Call{{Name: "edit", Args: `{"path": "settings.conf", "old_`}}} // cut-off arguments
		case p < 98:
			return Do("no_such_tool", nil)
		default:
			return Do("read", map[string]any{"path": "missing/file.txt"})
		}
	}
}

func TestSixMonths(t *testing.T) {
	log.SetOutput(io.Discard)
	l := New(t, window)
	_ = os.MkdirAll(filepath.Join(l.Dir, "src"), 0o755)
	for i := range bigFiles {
		_ = os.WriteFile(filepath.Join(l.Dir, "src", fmt.Sprintf("f%d.txt", i)), []byte(strings.Repeat(fmt.Sprintf("line of file %d with ordinary text\n", i), 40+i*12)), 0o644)
	}
	_ = os.WriteFile(filepath.Join(l.Dir, "settings.conf"), []byte("mode = fast\n"), 0o644)
	l.GW.Latency = time.Millisecond

	var mu sync.Mutex
	problems := map[string]int{}
	var turns, bad atomic.Int64
	note := func(res agent.TurnResult) {
		turns.Add(1)
		if res.Status == agent.TurnOK || res.Status == agent.TurnStopped {
			return
		}
		bad.Add(1)
		mu.Lock()
		problems[res.Status+": "+res.Problem]++
		mu.Unlock()
	}
	var all []*store.Session
	sent := map[string]int{} // text of messages that must be in a log exactly once
	open := func(key string) *store.Session {
		s := l.Session(key, "", persona(uint64(len(key))*7919+uint64(len(all)), false))
		mu.Lock()
		all = append(all, s)
		mu.Unlock()
		return s
	}
	ctx := context.Background()
	marathons := []*store.Session{open("marathon-a"), open("marathon-b"), open("marathon-c")}
	talk := func(s *store.Session, rng *rand.Rand, day, n int) {
		for i := range n {
			text := fmt.Sprintf("day %d %s message %d: switch the mode again", day, s.ID.String()[:8], i)
			mu.Lock()
			sent[s.ID.String()+text]++
			mu.Unlock()
			switch rng.IntN(20) {
			case 0: // stopped by the user a moment later
				done := make(chan struct{})
				go func() { note(l.Mgr.Run(ctx, s.ID, text, agent.SourceWeb)); close(done) }()
				time.Sleep(time.Duration(rng.IntN(15)) * time.Millisecond)
				l.Mgr.Stop(s.ID)
				l.Mgr.Release(s.ID)
				<-done
			case 1: // interrupted by another message
				done := make(chan struct{})
				go func() { note(l.Mgr.Run(ctx, s.ID, text, agent.SourceWeb)); close(done) }()
				time.Sleep(time.Duration(rng.IntN(15)) * time.Millisecond)
				l.Mgr.Interrupt(s.ID, "no, do it the other way", agent.SourceWeb)
				<-done
			case 2:
				note(l.Mgr.Run(ctx, s.ID, text, agent.SourceWeb))
				_ = l.Mgr.Compact(ctx, s.ID)
			case 3: // edits the message and tries again
				note(l.Mgr.Run(ctx, s.ID, text, agent.SourceWeb))
				evs, _ := l.Store.ListEvents(ctx, s.ID)
				evs = store.ActiveEvents(evs)
				for k := len(evs) - 1; k >= 0; k-- {
					if evs[k].Kind == store.KindUserMessage {
						_ = l.Mgr.Rewind(ctx, s.ID, evs[k].Seq)
						break
					}
				}
			default:
				note(l.Mgr.Run(ctx, s.ID, text, agent.SourceWeb))
			}
		}
	}

	begin := time.Now()
	monthStart, monthTurns := begin, int64(0)
	for day := 1; day <= days; day++ {
		var wg sync.WaitGroup
		for _, m := range marathons {
			wg.Go(func() { talk(m, rand.New(rand.NewPCG(uint64(day), 1)), day, 2) })
		}
		for i := range 5 {
			s := open(fmt.Sprintf("d%d-%d", day, i))
			wg.Go(func() { talk(s, rand.New(rand.NewPCG(uint64(day), uint64(i+10))), day, 1+(day+i)%5) })
		}
		wg.Wait()
		if day%45 == 0 { // an upgrade restarts the server
			l.Mgr.Shutdown()
			l.Boot()
		}
		if day%30 == 0 {
			var m runtime.MemStats
			runtime.GC()
			runtime.ReadMemStats(&m)
			n := turns.Load()
			evs, _ := l.Store.GetSession(ctx, marathons[0].ID)
			Report(t, "month %d: %d turns, %.1f ms per turn, heap %d MB, %d goroutines, longest-lived session has %d events", day/30, n,
				float64(time.Since(monthStart).Milliseconds())/float64(n-monthTurns), m.HeapAlloc>>20, runtime.NumGoroutine(), evs.LastSeq)
			monthStart, monthTurns = time.Now(), n
		}
	}

	// Interrupting messages are queued without waiting.
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(100 * time.Millisecond) {
		if ids, _ := l.Store.ActiveSessionIDs(ctx); len(ids) == 0 {
			break
		}
	}
	events, gaps, stuck, missing, twice := 0, 0, 0, 0, 0
	kinds := map[string]int{}
	for _, s := range all {
		evs, _ := l.Store.ListEvents(ctx, s.ID)
		events += len(evs)
		seen := map[string]int{}
		for i, ev := range evs {
			kinds[ev.Kind]++
			if ev.Seq != int64(i+1) {
				gaps++
			}
			if ev.Kind == store.KindUserMessage {
				text := string(ev.Payload)
				if at := strings.Index(text, `"content": "`); at >= 0 {
					text, _, _ = strings.Cut(text[at+12:], `"`)
					seen[text]++
				}
			}
		}
		for key, n := range sent {
			if text, ok := strings.CutPrefix(key, s.ID.String()); ok {
				if seen[text] < n {
					missing++
				} else if seen[text] > n {
					twice++
				}
			}
		}
		if got, _ := l.Store.GetSession(ctx, s.ID); got.Status != "idle" {
			stuck++
		}
	}
	Report(t, "%d sessions, %d turns, %d events in %s", len(all), turns.Load(), events, time.Since(begin).Round(time.Second))
	Report(t, "integrity: malformed requests=%d, gaps in logs=%d, sessions stuck=%d, user messages missing=%d (stopped before their turn began counts here), recorded twice=%d", len(l.GW.Invalid), gaps, stuck, missing, twice)
	for i, bad := range l.GW.Invalid {
		if i < 5 {
			Report(t, "malformed: %s", bad)
		}
	}
	Report(t, "turns that failed or paused=%d: %v", bad.Load(), problems)
	Report(t, "events by kind: %v", kinds)
	for _, m := range marathons {
		st := l.GW.Stats(m.Title)
		Report(t, "%s: %d model calls, folds=%d, cache breaks=%d, cache hit=%.0f%%, overflows=%d, peak request %d of %d tokens", m.Title, st.Requests, st.Summaries, st.Breaks, 100*float64(st.Cached)/float64(max(st.Prompt, 1)), st.Overflows, st.Peak, window)
	}
	var disk int64
	_ = filepath.Walk(filepath.Join(l.Dir, ".chaski"), func(_ string, i os.FileInfo, err error) error {
		if err == nil && !i.IsDir() {
			disk += i.Size()
		}
		return nil
	})
	Report(t, "saved outputs and file versions on disk: %d KB", disk>>10)
}
