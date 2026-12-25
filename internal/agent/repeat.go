package agent

import (
	"crypto/sha256"
	"fmt"
	"sync"

	"chaski/internal/store"
	"chaski/internal/tools"
)

const (
	repeatWindow = 20 // recent calls that are compared
	repeatPause  = 6  // the repeat at which the turn pauses
)

const loopProblem = "Paused: the model is repeating the same calls."

// repeatGuard spots a model that goes around in circles: the same call with the same result, several times among the
// recent calls. It first advises the model, then has the turn paused.
type repeatGuard struct {
	mu     sync.Mutex
	recent [][sha256.Size]byte
	edits  map[[sha256.Size]byte]bool // file edits made this turn
	loop   bool
}

func (g *repeatGuard) reset() {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.recent, g.edits, g.loop = nil, nil, false
}

// looping reports whether the turn should pause.
func (g *repeatGuard) looping() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.loop
}

// note counts a finished call and returns the reminder to add to its result, if any.
func (g *repeatGuard) note(tc store.WireToolCall, text string, res tools.Result) string {
	h := sha256.New()
	fmt.Fprintf(h, "%q %q %q", tc.Function.Name, tc.Function.Arguments, text)
	for _, img := range res.Images {
		fmt.Fprintf(h, " %q", img.SHA256)
	}
	key := [sha256.Size]byte(h.Sum(nil))

	g.mu.Lock()
	defer g.mu.Unlock()
	if res.Change != nil && !g.edits[key] {
		g.recent = nil // a new edit is progress, so running the same check again is fine
		if g.edits == nil {
			g.edits = map[[sha256.Size]byte]bool{}
		}
		g.edits[key] = true
	}
	g.recent = append(g.recent, key)
	if len(g.recent) > repeatWindow {
		g.recent = g.recent[1:]
	}
	count := 0
	for _, k := range g.recent {
		if k == key {
			count++
		}
	}
	if count >= repeatPause {
		g.loop = true
	}
	if count == 3 || count == 5 {
		return fmt.Sprintf("\n[You made this same call %d times recently, with the same result. Repeating it will not help: use the result above, change your approach, or tell the user what is blocking you.]", count)
	}
	return ""
}
