//go:build soak

package shared

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	. "chaski/internal/soak/lab"
	"chaski/internal/store"
)

// Agents edit different lines of one file at the same time. Every edit that reported success must be in the file.
func TestLostEdits(t *testing.T) { lostEdits(t, 0) }

// The same with models that take up to half a second per step.
func TestLostEditsWithThinking(t *testing.T) { lostEdits(t, 500*time.Millisecond) }

func lostEdits(t *testing.T, jitter time.Duration) {
	for _, agents := range []int{2, 4, 8, 16} {
		t.Run(fmt.Sprint("agents", agents), func(t *testing.T) {
			if jitter > 0 {
				t.Parallel()
			}
			l := New(t, 0)
			l.GW.Jitter = jitter
			const rounds = 25
			path := filepath.Join(l.Dir, "shared.txt")
			var b strings.Builder
			for a := range agents {
				fmt.Fprintf(&b, "agent%d=0;\n", a)
			}
			_ = os.WriteFile(path, []byte(b.String()), 0o644)
			ok, stale, notFound := 0, 0, 0
			var mu sync.Mutex
			var wg sync.WaitGroup
			for a := range agents {
				value := 0 // what this agent believes its line says
				key := fmt.Sprint("a", a)
				s := l.Session(key, "", func(r Request) Reply {
					if last := r.Last(); last.Role == "tool" && last.Name == "edit" {
						mu.Lock()
						switch {
						case strings.HasPrefix(last.Content, "replaced"):
							ok++
							value++
						case strings.Contains(last.Content, "FS_STALE"):
							stale++
						default:
							notFound++
						}
						mu.Unlock()
						if !strings.HasPrefix(last.Content, "replaced") {
							return Do("read", map[string]any{"path": "shared.txt"})
						}
					} else if last.Name == "read" {
						for line := range strings.Lines(last.Content) {
							if _, v, found := strings.Cut(line, fmt.Sprintf("agent%d=", a)); found {
								fmt.Sscanf(v, "%d;", &value)
							}
						}
					}
					if r.N >= rounds*3 {
						return Say("done")
					}
					return Do("edit", map[string]any{"path": "shared.txt", "old_string": fmt.Sprintf("agent%d=%d;", a, value), "new_string": fmt.Sprintf("agent%d=%d;", a, value+1)})
				})
				wg.Go(func() { l.Run(s, "count up") })
			}
			wg.Wait()
			raw, _ := os.ReadFile(path)
			final := 0
			for line := range strings.Lines(string(raw)) {
				v := 0
				if _, after, found := strings.Cut(line, "="); found {
					fmt.Sscanf(after, "%d;", &v)
				}
				final += v
			}
			Report(t, "edits reported ok=%d, still in the file=%d, silently lost=%d (%.0f%%), refused as stale=%d, text not found=%d",
				ok, final, ok-final, 100*float64(ok-final)/float64(max(ok, 1)), stale, notFound)
		})
	}
}

// Agents add a line each to one wiki page the way the tools allow: read it, then rewrite it.
func TestLostWikiWrites(t *testing.T) {
	for _, agents := range []int{2, 4, 8} {
		l := New(t, 0)
		l.GW.Latency = 5 * time.Millisecond
		_ = l.Wiki.Write("team", "# Team\n")
		var wg sync.WaitGroup
		const each = 10
		var failures sync.Map
		for a := range agents {
			line := 0
			s := l.Session(fmt.Sprint("a", a), "", func(r Request) Reply {
				last := r.Last()
				if last.Name == "wiki_read" {
					line++
					return Do("wiki_write", map[string]any{"slug": "team", "content": strings.TrimSpace(last.Content) + fmt.Sprintf("\n- fact %d-%d\n", a, line)})
				}
				if strings.Contains(last.Content, "Error") {
					failures.Store(last.Content, true)
					if _, now, shown := strings.Cut(last.Content, "\n\n"); shown { // merge into the text the refusal shows
						return Do("wiki_write", map[string]any{"slug": "team", "content": strings.TrimSpace(now) + fmt.Sprintf("\n- fact %d-%d\n", a, line)})
					}
				}
				if line >= each {
					return Say("done")
				}
				return Do("wiki_read", map[string]any{"slug": "team"})
			})
			wg.Go(func() { l.Run(s, "add facts") })
		}
		wg.Wait()
		page, _ := l.Wiki.Read("team")
		kept := strings.Count(page, "- fact")
		n := 0
		failures.Range(func(k, _ any) bool { n++; return true })
		Report(t, "%d agents: facts written=%d, still on the page=%d, lost=%d%%, errors shown to agents=%d", agents, agents*each, kept, 100-100*kept/(agents*each), n)
	}
}

// Forty subagents at once against a gateway that serves four requests at a time.
func TestSubagentStorm(t *testing.T) {
	l := New(t, 0)
	l.GW.Slots, l.GW.Latency = 4, 300*time.Millisecond
	const n = 40
	s := l.Session("p", "", func(r Request) Reply {
		if strings.Contains(r.Text(), "SUBTASK") && !strings.Contains(r.Text(), "fan out") {
			if r.Last().Role == "tool" {
				return Say("report")
			}
			return Do("wiki_list", nil)
		}
		if r.Last().Role == "tool" {
			return Say("all done")
		}
		var out Reply
		for i := range n {
			out.Calls = append(out.Calls, MakeCall("subagent", map[string]any{"description": fmt.Sprint("job ", i), "task": fmt.Sprint("SUBTASK ", i)}))
		}
		return out
	})
	start := time.Now()
	res := l.Run(s, "fan out")
	Report(t, "%d subagents on 4 slots: result=%s %s, took %s (ideal %s), 429s=%d, failed subagents=%d", n, res.Status, res.Problem,
		time.Since(start).Round(time.Second), (time.Duration(n*2/4) * l.GW.Latency).Round(time.Second), l.GW.Rejected429.Load(), l.Count(s, store.KindToolResult, `"is_error": true`))
}

// Slow readers of the event stream while many agents talk.
func TestEventStreamUnderLoad(t *testing.T) {
	l := New(t, 0)
	ch, stop := l.Mgr.Subscribe()
	defer stop()
	const agents, steps = 24, 40
	var wg sync.WaitGroup
	for a := range agents {
		s := l.Session(fmt.Sprint("a", a), "", func(r Request) Reply {
			if r.N >= steps {
				return Say("done")
			}
			return Do("execute", map[string]any{"command": fmt.Sprintf("for i in $(seq 10); do echo %d $i; sleep 0.001; done", r.N)})
		})
		wg.Go(func() { l.Run(s, "go") })
	}
	wg.Wait()
	got, ends := 0, 0
	for len(ch) > 0 {
		if ev := <-ch; ev.Type == "assistant_end" {
			ends++
		}
		got++
	}
	Report(t, "a reader that fell behind got %d events; model answers announced %d of %d, and it was not told about the gap", got, ends, agents*(steps+1))
	_ = context.Background()
}
