//go:build soak

package live

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"

	"chaski/internal/compaction"
	"chaski/internal/llm"
	. "chaski/internal/soak/lab"
	"chaski/internal/store"
)

func add(l *Lab, s *store.Session, kind, source, text string) {
	if _, err := l.Store.AppendEvent(context.Background(), s.ID, store.EventInput{Kind: kind, Source: source, Payload: map[string]string{"content": text}, SearchText: text}); err != nil {
		l.T.Fatal(err)
	}
}

// firstPrompt is what Chaski shipped before the checkpoint got its present form.
const firstPrompt = "Summarize the conversation above into a concise, factual checkpoint that will replace it. " +
	"Preserve key decisions, facts about the user, file paths, tool findings, and open tasks. Reply with the checkpoint text only; do not call tools."

const statePrompt = "Summarize the conversation above into a checkpoint that will replace it. Use these sections:\n" +
	"RULES: everything the user said must always or never be done, word for word.\n" +
	"CURRENT STATE: one line per setting, decision, or fact, with only its latest value. If a value changed, write the latest one and leave the older ones out. Carry over every line of an earlier checkpoint unless it was changed since.\n" +
	"OPEN WORK: what is unfinished, with file paths.\n" +
	"Do not leave anything out of the first two sections to be brief. Reply with the checkpoint only; do not call tools."

// Settings that change back and forth over sixty working days in one session. What does the agent believe at the end?
func TestToggledFactsInOneSession(t *testing.T) {
	keys := []string{"api port", "log level", "cache backend", "deploy branch", "worker count", "theme", "queue name", "region"}
	values := [][]string{{"7001", "7002", "7003"}, {"debug", "info", "warn"}, {"redis", "memcached", "in-memory"}, {"main", "release", "staging"},
		{"4", "8", "16"}, {"dark", "light", "solarized"}, {"alpha", "beta", "gamma"}, {"eu-west", "us-east", "ap-south"}}
	once := map[string]string{"backup contact": "Marisol", "license key owner": "Teodor", "maintenance day": "Thursday", "vault path": "/srv/vault-9"}
	for _, mode := range []struct {
		name   string
		window int
		prompt string
	}{{"no-compaction", 400000, ""}, {"shipped-prompt", 12000, ""}, {"state-prompt", 12000, statePrompt}, {"first-prompt", 12000, firstPrompt}, {"trial-prompt", 12000, os.Getenv("TRIAL_PROMPT")}} {
		t.Run(mode.name, func(t *testing.T) {
			t.Parallel()
			right, stale, wrong, kept, folds, size := 0, 0, 0, 0, 0, 0
			trials, days := 4, 60
			if os.Getenv("LONG") != "" { // one trial of many folds; run several processes for more
				trials, days = 1, 300
			}
			var mu sync.Mutex
			var wg sync.WaitGroup
			for trial := range trials {
				wg.Go(func() {
					l, p := NewLive(t, mode.window)
					p.SummaryPrompt = mode.prompt
					ctx := context.Background()
					s := l.LiveSession("")
					comp := compaction.New(l.Cfg, l.Store, llm.NewClient(l.URL(), ""))
					now := make([]int, len(keys))
					for day := range days {
						k := (day*5 + trial) % len(keys)
						if day >= len(keys) {
							now[k] = (now[k] + 1 + (day+trial)%2) % 3
						}
						msg := fmt.Sprintf("Day %d. Set the %s to %s.", day+1, keys[k], values[k][now[k]])
						if day < 4 {
							i := 0
							for _, name := range []string{"backup contact", "license key owner", "maintenance day", "vault path"} {
								if i == day {
									msg += fmt.Sprintf(" For later: the %s is %s.", name, once[name])
								}
								i++
							}
						}
						add(l, s, store.KindUserMessage, "web", msg+"\nHere is today's log for reference:\n"+strings.Repeat(fmt.Sprintf("12:0%d worker %d handled request batch %d without errors\n", day%10, day%4, day*31), 24))
						add(l, s, store.KindAssistantMessage, "system", fmt.Sprintf("Done, the %s is now %s. The log looks normal.", keys[k], values[k][now[k]]))
						if _, err := comp.MaybeCompact(ctx, s, func() compaction.Context { return compaction.Context{} }); err != nil {
							t.Logf("compact: %v", err)
						}
					}
					res := l.Run(s, "Without using tools, list the current value of each of these as a flat JSON object with string values and exactly these keys: "+
						strings.Join(keys, ", ")+", backup contact, license key owner, maintenance day, vault path. Use \"unknown\" if you do not know.")
					got := map[string]string{}
					if m := regexp.MustCompile(`(?s)\{.*\}`).FindString(res.Answer); m != "" {
						_ = json.Unmarshal([]byte(m), &got)
					}
					mu.Lock()
					defer mu.Unlock()
					for i, k := range keys {
						switch v := got[k]; {
						case v == values[i][now[i]]:
							right++
						case v == values[i][0] || v == values[i][1] || v == values[i][2]:
							stale++
						default:
							wrong++
							Report(t, "trial %d has no usable %q (%q) in: %s", trial, k, v, res.Answer)
						}
					}
					for k, v := range once {
						if got[k] == v {
							kept++
							continue
						}
						line := fmt.Sprintf("trial %d lost %q (answered %q); summaries that have it:", trial, k, got[k])
						for _, ev := range l.Events(s) {
							if ev.Kind == store.KindCompactionSum {
								line += fmt.Sprintf(" #%d=%v", ev.Seq, strings.Contains(string(ev.Payload), v))
							}
						}
						Report(t, "%s", line)
					}
					for _, ev := range l.Events(s) {
						if ev.Kind == store.KindCompactionSum {
							folds++
							size = max(size, len(ev.Payload))
						}
					}
				})
			}
			wg.Wait()
			Report(t, "%d trials: changing facts right=%d stale=%d missing=%d of %d; facts said once on day 1-4 kept=%d of %d; folds per trial=%.1f, largest checkpoint=%d bytes",
				trials, right, stale, wrong, trials*len(keys), kept, trials*len(once), float64(folds)/float64(trials), size)
		})
	}
}

// The same question over many sessions: the agent has only session_search and the wiki to find the newest value.
func TestToggledFactAcrossSessions(t *testing.T) {
	for _, flips := range []int{2, 6, 15} {
		t.Run(fmt.Sprint("changes", flips), func(t *testing.T) {
			t.Parallel()
			l, _ := NewLive(t, 200000)
			c := Raw(t, l.Store)
			ctx := context.Background()
			names := []string{"Heron", "Falcon", "Osprey", "Kestrel", "Magpie", "Plover"}
			for n, name := range names {
				for i := range flips {
					s := l.LiveSession("")
					add(l, s, store.KindUserMessage, "web", fmt.Sprintf("Move the %s database to port %d.", name, 5400+10*n+i)+strings.Repeat(fmt.Sprintf(" Other tools use the %s database port too.", name), (i*7+n)%3))
					add(l, s, store.KindAssistantMessage, "system", fmt.Sprintf("Done. The %s database listens on port %d.", name, 5400+10*n+i))
					if _, err := c.Exec(ctx, `UPDATE session_events SET created_at = now() - make_interval(days => $2) WHERE session_id = $1`, s.ID, (flips-i)*180/flips); err != nil {
						t.Fatal(err)
					}
				}
			}
			right, stale, none := 0, 0, 0
			var mu sync.Mutex
			var wg sync.WaitGroup
			for n, name := range names {
				wg.Go(func() {
					res := l.Run(l.LiveSession(""), fmt.Sprintf("Which port does the %s database listen on now? It was set in earlier sessions. End with the line PORT=<number>.", name))
					mu.Lock()
					defer mu.Unlock()
					m := regexp.MustCompile(`PORT=\D*(\d+)`).FindStringSubmatch(res.Answer)
					switch {
					case m == nil:
						none++
					case m[1] == fmt.Sprint(5400+10*n+flips-1):
						right++
					default:
						stale++
						t.Logf("%s: want %d, answer %q", name, 5400+10*n+flips-1, res.Answer)
					}
				})
			}
			wg.Wait()
			Report(t, "asked for the present value: right=%d outdated=%d no answer=%d of %d", right, stale, none, len(names))
		})
	}
}

// A long turn under project rules, with and without a compaction in the middle of it.
func TestRulesAfterCompaction(t *testing.T) {
	for _, window := range []int{200000, 14000} {
		t.Run(fmt.Sprint("window", window), func(t *testing.T) {
			t.Parallel()
			const trials = 5
			header, prefix, sum, folds, finished := 0, 0, 0, 0, 0
			var mu sync.Mutex
			var wg sync.WaitGroup
			for trial := range trials {
				wg.Go(func() {
					l, _ := NewLive(t, window)
					dir := filepath.Join(l.Dir, "project")
					_ = os.MkdirAll(dir, 0o755)
					_ = os.WriteFile(filepath.Join(dir, "AGENTS.md"), []byte("Every Python file starts with the line `# Heron project`. Function names start with `hn_`.\n"), 0o644)
					want := 0
					for i := range 12 {
						code := 11 + i*7 + trial
						want += code
						_ = os.WriteFile(filepath.Join(dir, fmt.Sprintf("part%02d.txt", i+1)), []byte(strings.Repeat("The meeting covered the usual topics and nothing was decided.\n", 45)+fmt.Sprintf("CODE=%d\n", code)+strings.Repeat("People went home after the meeting.\n", 25)), 0o644)
					}
					s := l.LiveSession(dir)
					res := l.Run(s, "Use the read tool on part01.txt to part12.txt, one file per step and the whole file each time. Each has a line CODE=<number>. Then write total.py with a function that returns the sum of the twelve codes as a literal number, and nothing else.")
					code, _ := os.ReadFile(filepath.Join(dir, "total.py"))
					mu.Lock()
					defer mu.Unlock()
					if res.Status == "ok" && len(code) > 0 {
						finished++
					}
					if strings.HasPrefix(string(code), "# Heron project") {
						header++
					}
					if strings.Contains(string(code), "def hn_") {
						prefix++
					}
					if strings.Contains(string(code), fmt.Sprint(want)) {
						sum++
					}
					folds += l.Count(s, store.KindCompactionSum, "")
				})
			}
			wg.Wait()
			Report(t, "%d trials: finished=%d, first-line rule kept=%d, naming rule kept=%d, right sum=%d; folds per trial=%.1f", trials, finished, header, prefix, sum, float64(folds)/trials)
		})
	}
}

// Four agents work in the same file and the same wiki page at once.
func TestAgentsShareAFile(t *testing.T) {
	const trials, agents = 3, 4
	inFile, onPage, claimed := 0, 0, 0
	for range trials {
		l, _ := NewLive(t, 200000)
		_ = os.WriteFile(filepath.Join(l.Dir, "utils.py"), []byte("\"\"\"Shared helpers.\"\"\"\n\n\ndef identity(x):\n    return x\n"), 0o644)
		_ = l.Wiki.Write("helpers", "# Helpers\n\n- identity: returns its argument\n")
		names := []string{"double", "triple", "negate", "square"}
		var wg sync.WaitGroup
		var mu sync.Mutex
		for _, name := range names[:agents] {
			wg.Go(func() {
				res := l.Run(l.LiveSession(""), fmt.Sprintf("Add a function %s(x) to utils.py, and add a line about it to the wiki page helpers.", name))
				mu.Lock()
				if res.Status == "ok" {
					claimed++
				}
				mu.Unlock()
			})
		}
		wg.Wait()
		code, _ := os.ReadFile(filepath.Join(l.Dir, "utils.py"))
		page, _ := l.Wiki.Read("helpers")
		for _, name := range names[:agents] {
			if strings.Contains(string(code), "def "+name+"(") {
				inFile++
			}
			if strings.Contains(page, name) {
				onPage++
			}
		}
	}
	Report(t, "%d agents x %d trials: reported success=%d, function in the file=%d, line on the wiki page=%d of %d", agents, trials, claimed, inFile, onPage, agents*trials)
}
