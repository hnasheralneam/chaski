//go:build soak

package compact

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	. "chaski/internal/soak/lab"
	"chaski/internal/store"
)

func bigFile(l *Lab, name string, kb int) {
	_ = os.WriteFile(filepath.Join(l.Dir, name), []byte(strings.Repeat(name+" some ordinary line of source code here\n", kb*1024/50)), 0o644)
}

// One long turn, as a goal round or a big task is. What is left of the request and the project rules after compaction?
func TestLongTurnKeepsRequestAndRules(t *testing.T) {
	l := New(t, 16000)
	_ = os.WriteFile(filepath.Join(l.Dir, "AGENTS.md"), []byte("RULE-7: never touch the migrations folder.\n"), 0o644)
	for i := range 40 {
		bigFile(l, fmt.Sprintf("f%d.txt", i), 5)
	}
	lostRules, lostRequest, lostDate, after := 0, 0, 0, 0
	s := l.Session("k", "", func(r Request) Reply {
		text := r.Text()
		if strings.Contains(text, "[Compaction checkpoint") {
			after++
			if !strings.Contains(text, "RULE-7") {
				lostRules++
			}
			if !strings.Contains(text, "REQUEST-9") {
				lostRequest++
			}
			if !strings.Contains(text, "[Context: date=") {
				lostDate++
			}
		}
		if r.N >= 40 {
			return Say("done")
		}
		return Do("read", map[string]any{"path": fmt.Sprintf("f%d.txt", r.N)})
	})
	res := l.Run(s, "REQUEST-9: read all files, but do not change f3.txt")
	st := l.GW.Stats("k")
	Report(t, "turn %s; %d summaries; of %d model calls after the first fold: without AGENTS.md=%d, without the user's request=%d, without date and workspace=%d",
		res.Status, st.Summaries, after, lostRules, lostRequest, lostDate)
}

// Few turns that are each large. Can the session still answer?
func TestLargeRecentTurns(t *testing.T) {
	for _, kb := range []int{8, 16, 24, 40} {
		t.Run(fmt.Sprintf("paste%dKB", kb), func(t *testing.T) {
			l := New(t, 16000) // 64 KB
			s := l.Session("k", "", func(r Request) Reply { return Say("Noted.") })
			failed, firstFail, recovered := 0, 0, 0
			for i := range 12 {
				res := l.Run(s, fmt.Sprintf("log %d:\n%s", i, strings.Repeat("a pasted log line of text\n", kb*1024/26)))
				if res.Status != "ok" {
					failed++
					if firstFail == 0 {
						firstFail = i + 1
					}
				}
			}
			for range 3 {
				if l.Run(s, "short question").Status == "ok" {
					recovered++
				}
			}
			manual := l.Mgr.Compact(context.Background(), s.ID)
			after := l.Run(s, "short question")
			st := l.GW.Stats("k")
			Report(t, "failed turns=%d of 12 (first at %d), then short questions answered=%d of 3, after manual compact (%v): %s; overflows=%d summaries=%d", failed, firstFail, recovered, manual, after.Status, st.Overflows, st.Summaries)
		})
	}
}

// A long session of ordinary turns near its limit: how often is the cached prefix thrown away?
func TestCacheChurn(t *testing.T) {
	for _, c := range []struct{ window, keep int }{{16000, 16}, {32000, 16}, {64000, 16}, {32000, 8}, {32000, 30}} {
		window := c.window
		t.Run(fmt.Sprintf("window%d-keep%d", window, c.keep), func(t *testing.T) {
			t.Parallel()
			l := New(t, window)
			l.Cfg.Compaction.KeepRecent = float64(c.keep) / 100
			for i := range 30 {
				bigFile(l, fmt.Sprintf("f%d.txt", i), 3+i%5)
			}
			step := 0
			s := l.Session("k", "", func(r Request) Reply {
				step++
				if step%5 == 0 {
					return Say("Finished this part. " + strings.Repeat("Details follow. ", 20))
				}
				return Do("read", map[string]any{"path": fmt.Sprintf("f%d.txt", step%30)})
			})
			const turns = 150
			bad := 0
			for i := range turns {
				if r := l.Run(s, fmt.Sprintf("part %d", i)); r.Status != "ok" {
					bad++
				}
			}
			st := l.GW.Stats("k")
			prunes := l.Count(s, store.KindCompactionPrune, "")
			var gaps []int
			last := int64(0)
			for _, ev := range l.Events(s) {
				if ev.Kind == store.KindCompactionPrune || ev.Kind == store.KindCompactionSum {
					if last > 0 && ev.Seq-last > 1 {
						gaps = append(gaps, int(ev.Seq-last))
					}
					last = ev.Seq
				}
			}
			sum := 0
			for _, g := range gaps {
				sum += g
			}
			Report(t, "%d turns, failed=%d, %d model calls, prunes=%d folds=%d, cache breaks=%d (every %.1f calls), cache hit=%.0f%%, prefilled tokens=%dk of %dk, events between compactions=%d, overflows=%d",
				turns, bad, st.Requests, prunes, st.Summaries, st.Breaks, float64(st.Requests)/float64(max(st.Breaks, 1)), 100*float64(st.Cached)/float64(st.Prompt), (st.Prompt-st.Cached+st.SummaryPrompt)/1000, (st.Prompt+st.SummaryPrompt)/1000, sum/max(len(gaps), 1), st.Overflows)
		})
	}
}

// The model that writes summaries returns nothing, for example because it only thinks.
func TestFailingSummaries(t *testing.T) {
	l := New(t, 16000)
	l.GW.Summarize = func(Request) string { return "" }
	s := l.Session("k", "", func(r Request) Reply {
		if r.N%6 == 5 {
			return Say(strings.Repeat("A long explanation of the results. ", 60))
		}
		return Do("wiki_list", nil)
	})
	failed := 0
	for i := range 40 {
		if l.Run(s, fmt.Sprintf("part %d %s", i, strings.Repeat("context ", 60))).Status != "ok" {
			failed++
		}
	}
	st := l.GW.Stats("k")
	Report(t, "answers=%d, summary attempts=%d costing %dk tokens, warnings written to the chat=%d, failed turns=%d", st.Requests, st.Summaries, st.SummaryPrompt/1000, l.Count(s, store.KindSystemNotice, "Compaction warning"), failed)
}

// Output that was pruned stays in the log. Can the agent get it back with what it is told?
func TestPrunedOutputIsReachable(t *testing.T) {
	l := New(t, 16000)
	_ = os.WriteFile(filepath.Join(l.Dir, "needle.txt"), []byte("the launch code is ZEBRA-31\n"+strings.Repeat("filler line of the file\n", 180)), 0o644)
	for i := range 20 {
		bigFile(l, fmt.Sprintf("f%d.txt", i), 5)
	}
	var idVisible bool
	var id string
	var search string
	probing := false
	s := l.Session("k", "", func(r Request) Reply {
		if probing {
			if r.Last().Name == "session_search" {
				search = r.Last().Content
				return Say("done")
			}
			idVisible = strings.Contains(r.Text()+r.Messages[0].Content, id)
			return Do("session_search", map[string]any{"query": "launch code", "session_id": "current"})
		}
		if r.Last().Role == "tool" {
			return Say("read it")
		}
		if r.N == 0 {
			return Do("read", map[string]any{"path": "needle.txt"})
		}
		return Do("read", map[string]any{"path": fmt.Sprintf("f%d.txt", r.N/2%20)})
	})
	id = s.ID.String()
	for i := range 14 {
		l.Run(s, fmt.Sprint("next ", i))
	}
	surface, _ := l.Store.DeriveSurface(context.Background(), s.ID)
	marker := ""
	inContext := false
	for _, m := range surface.Messages {
		inContext = inContext || strings.Contains(m.Content, "ZEBRA-31")
		if marker == "" && strings.Contains(m.Content, "[… shortened from") {
			marker = m.Content
		}
	}
	probing = true
	l.Run(s, "what was the launch code?")
	Report(t, "fact still in context=%v; marker=%q; session_read needs a session id, visible to the model=%v; session_search says %q", inContext, marker, idVisible, strings.TrimSpace(search))
}

// Project rules that change back and forth, and then disappear.
func TestToggledProjectRules(t *testing.T) {
	l := New(t, 200000)
	path := filepath.Join(l.Dir, "AGENTS.md")
	body := strings.Repeat("Follow the usual conventions of this repository. ", 160) // 8 KB
	s := l.Session("k", "", func(r Request) Reply { return Say("ok") })
	for i := range 20 {
		_ = os.WriteFile(path, []byte(fmt.Sprintf("INDENT=%s\n%s", []string{"tabs", "spaces"}[i%2], body)), 0o644)
		l.Run(s, "hi")
	}
	_ = os.Remove(path)
	l.Run(s, "hi")
	surface, _ := l.Store.DeriveSurface(context.Background(), s.ID)
	tabs, spaces, bytes := 0, 0, 0
	for _, m := range surface.Messages {
		bytes += len(m.Content)
		tabs += strings.Count(m.Content, "INDENT=tabs")
		spaces += strings.Count(m.Content, "INDENT=spaces")
	}
	last := surface.Messages[len(surface.Messages)-2].Content
	Report(t, "after 20 flips the context holds the rules %d times (tabs %d, spaces %d), ~%dk tokens; after deleting AGENTS.md the model is told=%v", tabs+spaces, tabs, spaces, bytes/4000, strings.Contains(strings.ToLower(last), "agents.md"))
	_ = json.Valid
}
