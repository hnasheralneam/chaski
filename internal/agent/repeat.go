package agent

import (
	"crypto/sha256"
	"fmt"
	"regexp"
	"sync"

	"chaski/internal/store"
	"chaski/internal/tools"
)

const (
	repeatWindow = 60 // recent calls that are compared
	repeatPause  = 6  // the repeat at which the turn pauses
	similarPause = 20 // the same for results that differ only in their numbers
)

const (
	loopProblem    = "Paused: the model is repeating the same calls."
	runawayProblem = "Paused: the model kept writing the same text."
)

var digits = regexp.MustCompile(`[0-9]+`)

type fingerprint [sha256.Size]byte

type notedCall struct {
	exact, similar       fingerprint
	newExact, newSimilar bool // nothing like it was among the recent calls
}

// repeatGuard spots a model that goes around in circles: the same call with the same result, several times among the
// recent calls, a file that keeps returning to the same content, or steps that lead nowhere (stallGuard). It first
// advises the model, then has the turn paused.
type repeatGuard struct {
	mu     sync.Mutex
	task   string
	recent []notedCall
	// states counts how often each file had each content. It lasts for all rounds of a goal, since a change that is
	// made in one round and taken back in the next is a loop as well.
	states map[string]map[string]int
	loop   bool
	stall  stallGuard
}

// begin starts a turn. The file states are kept if the turn goes on with the same task.
func (g *repeatGuard) begin(task string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if task != g.task {
		g.task, g.states = task, nil
	}
	g.recent, g.loop, g.stall = nil, false, stallGuard{}
}

// currentTask returns the task name of the most recent turn.
func (g *repeatGuard) currentTask() string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.task
}

// announce takes what the model wrote and thought before the calls of a step.
func (g *repeatGuard) announce(text, reasoning string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.stall.announce(text, reasoning)
}

// forget drops what the model has seen and said, after a compaction took it out of its context.
func (g *repeatGuard) forget() {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.stall = stallGuard{}
}

// endStep closes a step once its calls are finished, and returns why the turn should pause, if it should.
func (g *repeatGuard) endStep() string {
	g.mu.Lock()
	defer g.mu.Unlock()
	stalled := g.stall.endStep()
	if g.loop {
		return loopProblem
	}
	return stalled
}

// note counts a finished call and returns the reminder to add to its result, if any.
func (g *repeatGuard) note(tc store.WireToolCall, kind callKind, text string, res tools.Result) string {
	print := func(text string) fingerprint {
		h := sha256.New()
		fmt.Fprintf(h, "%q %q %q", tc.Function.Name, tc.Function.Arguments, text)
		for _, img := range res.Images {
			fmt.Fprintf(h, " %q", img.SHA256)
		}
		return fingerprint(h.Sum(nil))
	}
	call := notedCall{exact: print(text), similar: print(digits.ReplaceAllString(text, "0")), newExact: true, newSimilar: true}

	g.mu.Lock()
	defer g.mu.Unlock()
	returns := 0
	if res.Change != nil {
		if returns = g.enter(res.Change); returns == 1 {
			g.recent, g.stall = nil, stallGuard{} // new content is progress, so running the same check again is fine
		}
	}
	g.stall.look(kind, text, res)
	advice := g.stall.takeAdvice()
	for _, c := range g.recent {
		call.newExact = call.newExact && c.exact != call.exact
		call.newSimilar = call.newSimilar && c.similar != call.similar
	}
	g.recent = append(g.recent, call)
	if len(g.recent) > repeatWindow {
		g.recent = g.recent[1:]
	}
	same := g.count(func(c notedCall) (bool, bool) { return c.exact == call.exact, c.newExact })
	similar := g.count(func(c notedCall) (bool, bool) { return c.similar == call.similar, c.newSimilar })
	if same >= repeatPause || similar >= similarPause || returns >= repeatPause {
		g.loop = true
	}
	switch {
	case returns == 3 || returns == 5:
		return advice + fmt.Sprintf("\n[%s now has the same content for the %dth time: you are changing it back and forth. Find out what the two versions each get wrong before you change it again, or tell the user what is blocking you.]", res.Change.Path, returns)
	case same == 3 || same == 5:
		return advice + fmt.Sprintf("\n[You made this same call %d times recently, with the same result. Repeating it will not help: use the result above, change your approach, or tell the user what is blocking you.]", same)
	case similar == 8 || similar == 14:
		return advice + fmt.Sprintf("\n[You made this same call %d times recently, and only numbers in the result changed. If you are waiting for something, run it as a background job and end your turn; otherwise change your approach.]", similar)
	}
	return advice
}

// enter counts the content a change left in its file, and returns how often the file has had it by now.
func (g *repeatGuard) enter(c *tools.FileChange) int {
	if g.states == nil {
		g.states = map[string]map[string]int{}
	}
	seen := g.states[c.Path]
	if seen == nil {
		seen = map[string]int{c.Before: 1}
		g.states[c.Path] = seen
	}
	seen[c.After]++
	return seen[c.After]
}

// count returns how often a call is among the recent ones, or 0 if most calls since the first of them were new: a
// check that is repeated between steps of real work is no loop.
func (g *repeatGuard) count(match func(notedCall) (same, isNew bool)) int {
	n, since, fresh := 0, 0, 0
	for _, c := range g.recent {
		same, isNew := match(c)
		if same {
			n++
		}
		if n > 0 {
			since++
			if isNew {
				fresh++
			}
		}
	}
	if n > 2 && fresh*2 > since {
		return 0
	}
	return n
}
