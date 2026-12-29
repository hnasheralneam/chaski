package agent

import (
	"crypto/sha256"
	"fmt"
	"regexp"
	"strings"
	"sync"

	"chaski/internal/blobs"
	"chaski/internal/store"
	"chaski/internal/tools"
)

const (
	repeatWindow = 150 // recent calls that are compared
	repeatPause  = 6   // the repeat at which the turn pauses
	similarPause = 20  // the same for results that differ only in their numbers
	screenPause  = 15  // the same for actions of one kind that leave the screen as it was
	failurePause = 12  // the same for different calls that fail in the same way
	keptScreens  = 40  // screens that new ones are compared with
)

const (
	loopProblem    = "Paused: the model is repeating the same calls."
	runawayProblem = "Paused: the model kept writing the same text."
)

var (
	digits    = regexp.MustCompile(`[0-9]+`)
	exitError = regexp.MustCompile(`\[exit error: [^\]]*\]\s*$`)
)

type fingerprint [sha256.Size]byte

type notedCall struct {
	exact, similar, failure          fingerprint
	newExact, newSimilar, newFailure bool // nothing like it was among the recent calls
}

// screen is one look that images had, and those that hardly differ from it.
type screen struct {
	id   int
	look blobs.Look
}

// repeatGuard spots a model that goes around in circles: the same call with the same result, several times among the
// recent calls, different calls that fail alike, actions on a screen that change nothing to be seen, a file that keeps
// returning to the same content, or steps that lead nowhere (stallGuard). It first advises the model, then has the turn
// paused.
type repeatGuard struct {
	mu     sync.Mutex
	task   string
	recent []notedCall
	// states counts how often each file had each content. It lasts for all rounds of a goal, since a change that is
	// made in one round and taken back in the next is a loop as well.
	states map[string]map[string]int
	loop   bool
	stall  stallGuard

	// look reads an image. Without it, images are the same only if every pixel is.
	look     func(store.Attachment) (blobs.Look, error)
	screens  []screen
	screenID int
}

// begin starts a turn. The file states are kept if the turn goes on with the same task.
func (g *repeatGuard) begin(task string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if task != g.task {
		g.task, g.states = task, nil
	}
	g.recent, g.screens, g.loop, g.stall = nil, nil, false, stallGuard{}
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
func (g *repeatGuard) note(tc store.WireToolCall, kind callKind, text string, res tools.Result, failed bool) string {
	print := func(parts ...string) fingerprint {
		h := sha256.New()
		for _, p := range parts {
			fmt.Fprintf(h, "%q ", p)
		}
		return fingerprint(h.Sum(nil))
	}
	looks := g.looksOf(res.Images)
	name, args, plain := tc.Function.Name, tc.Function.Arguments, digits.ReplaceAllString(text, "0")
	whole, rough := []string{name, args, text}, []string{name, args, plain}
	// Clicks in different places that all change nothing are alike. Files that look alike are still different files.
	screens := len(res.Images) > 0 && name != "read"
	if screens {
		rough[1] = digits.ReplaceAllString(args, "0")
	}

	g.mu.Lock()
	defer g.mu.Unlock()
	for i, img := range res.Images {
		whole = append(whole, img.SHA256)
		rough = append(rough, g.screenOf(looks[i], img.SHA256))
	}
	call := notedCall{exact: print(whole...), similar: print(rough...), newExact: true, newSimilar: true, newFailure: true}
	failed = failed || saysWhyItFailed(text)
	if failed {
		call.failure = print(name, plain)
	}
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
		// Calls that worked are judged by whether they are new themselves.
		if failed {
			call.newFailure = call.newFailure && c.failure != call.failure
		}
	}
	g.recent = append(g.recent, call)
	if len(g.recent) > repeatWindow {
		g.recent = g.recent[1:]
	}
	same := g.count(func(c notedCall) (bool, bool) { return c.exact == call.exact, c.newExact })
	similar := g.count(func(c notedCall) (bool, bool) { return c.similar == call.similar, c.newSimilar })
	failures := 0
	if failed {
		failures = g.count(func(c notedCall) (bool, bool) {
			if c.failure == (fingerprint{}) {
				return false, c.newExact
			}
			return c.failure == call.failure, c.newFailure
		})
	}
	unchanged := 0
	if screens {
		unchanged, similar = similar, 0
	}
	if same >= repeatPause || similar >= similarPause || unchanged >= screenPause || failures >= failurePause || returns >= repeatPause {
		g.loop = true
	}
	switch {
	case returns == 3 || returns == 5:
		return advice + fmt.Sprintf("\n[%s now has the same content for the %dth time: you are changing it back and forth. Find out what the two versions each get wrong before you change it again, or tell the user what is blocking you.]", res.Change.Path, returns)
	case same == 3 || same == 5:
		return advice + fmt.Sprintf("\n[You made this same call %d times recently, with the same result. Repeating it will not help: use the result above, change your approach, or tell the user what is blocking you.]", same)
	case failures == 4 || failures == 8:
		return advice + fmt.Sprintf("\n[%d recent calls failed in this same way. Find the cause before you try another variation, or tell the user what is blocking you.]", failures)
	case unchanged == 4 || unchanged == 9:
		return advice + fmt.Sprintf("\n[%d recent actions like this one left the screen looking the same. Check that the right window has the focus and that you hit what you aimed at, or try another way, such as the keyboard or a command. If you are waiting for something, wait longer between looks.]", unchanged)
	case similar == 8 || similar == 14:
		return advice + fmt.Sprintf("\n[You made this same call %d times recently, and only numbers in the result changed. If you are waiting for something, run it as a background job and end your turn; otherwise change your approach.]", similar)
	}
	return advice
}

// saysWhyItFailed reports whether a command failed with output. Without any, as when a search finds nothing, failures
// of different commands have nothing in common.
func saysWhyItFailed(text string) bool {
	at := exitError.FindStringIndex(text)
	return at != nil && strings.TrimSpace(text[:at[0]]) != ""
}

// looksOf reads images. One that cannot be read has no look.
func (g *repeatGuard) looksOf(images []store.Attachment) []*blobs.Look {
	looks := make([]*blobs.Look, len(images))
	for i, img := range images {
		if g.look == nil {
			continue
		}
		if l, err := g.look(img); err == nil {
			looks[i] = &l
		}
	}
	return looks
}

// screenOf names the known screen an image looks like, or makes it a new one.
func (g *repeatGuard) screenOf(look *blobs.Look, sha string) string {
	if look == nil {
		return sha
	}
	for i := range g.screens {
		if g.screens[i].look.Same(look) {
			return fmt.Sprint("screen ", g.screens[i].id)
		}
	}
	g.screenID++
	g.screens = append(g.screens, screen{g.screenID, *look})
	if len(g.screens) > keptScreens {
		g.screens = g.screens[1:]
	}
	return fmt.Sprint("screen ", g.screenID)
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
