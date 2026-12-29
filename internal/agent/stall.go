package agent

import (
	"crypto/sha256"
	"fmt"
	"regexp"
	"strings"

	"chaski/internal/tools"
)

const (
	stallPause   = 15 // steps in a row without anything new at which the turn pauses
	planPause    = 6  // the same for announcing the same step
	planWindow   = 12 // recent announcements that are compared
	planMinSize  = 20 // word triples; shorter texts are alike by chance
	commandLines = 3  // shorter output of a command is an acknowledgment, not a lookup
)

const (
	stallProblem = "Paused: the model keeps looking up what it has already seen."
	planProblem  = "Paused: the model keeps announcing the same step without taking it."
)

var words = regexp.MustCompile(`[\pL\pN_]+`)

// callKind says what a call that brings nothing new means.
type callKind int

const (
	acts        callKind = iota // it did something, whatever it returned
	looksUp                     // it was for nothing
	runsCommand                 // it was for nothing if it printed more than an acknowledgment
)

// stallGuard spots a model that is busy but gets nowhere, however it words its calls: steps whose results hold no line
// it has not seen, and the same plan announced again and again. New file content starts both over.
type stallGuard struct {
	seen       map[fingerprint]bool // the lines and images of all results
	news, idle bool                 // what the calls of the current step brought
	idleSteps  int
	plans      []map[string]bool
	planCount  int
	advice     string // for the next result
}

// announce takes what the model wrote before its calls, or what it thought if it wrote little.
func (g *stallGuard) announce(text, reasoning string) {
	plan := triples(text)
	if len(plan) < planMinSize {
		plan = triples(reasoning)
	}
	if len(plan) < planMinSize {
		return
	}
	n := 1
	for _, p := range g.plans {
		if alike(plan, p) {
			n++
		}
	}
	g.plans = append(g.plans, plan)
	if len(g.plans) > planWindow {
		g.plans = g.plans[1:]
	}
	g.planCount = max(g.planCount, n)
	if n == 3 || n == 5 {
		g.advice += fmt.Sprintf("\n[You have announced this same step %d times without taking it. You know enough: do not restate the plan or look anything else up. Take the step now, or tell the user what is blocking you.]", n)
	}
}

// look records what a result brought.
func (g *stallGuard) look(kind callKind, text string, res tools.Result) {
	if g.seen == nil {
		g.seen = map[fingerprint]bool{}
	}
	lines, fresh := 0, false
	add := func(s string) {
		key := fingerprint(sha256.Sum256([]byte(s)))
		fresh = fresh || !g.seen[key]
		g.seen[key] = true
	}
	for line := range strings.Lines(text) {
		if line = bareLine(line); line != "" {
			lines++
			add(line)
		}
	}
	for _, img := range res.Images {
		add("image " + img.SHA256)
	}
	switch {
	case fresh || kind == acts:
		g.news = true
	case kind == looksUp || lines >= commandLines:
		g.idle = true
	}
}

// endStep closes a step and returns why the turn should pause, if it should.
func (g *stallGuard) endStep() string {
	switch {
	case g.news:
		g.idleSteps = 0
	case g.idle:
		g.idleSteps++
		if g.idleSteps == 5 || g.idleSteps == 10 {
			g.advice += fmt.Sprintf("\n[Your last %d steps returned nothing you had not already seen. More lookups like these will not help: work with what you have, try something really different, or tell the user what is blocking you.]", g.idleSteps)
		}
	}
	g.news, g.idle = false, false
	switch {
	case g.planCount >= planPause:
		return planProblem
	case g.idleSteps >= stallPause:
		return stallProblem
	}
	return ""
}

func (g *stallGuard) takeAdvice() string {
	advice := g.advice
	g.advice = ""
	return advice
}

// bareLine drops the line number that some tools put first, so the same line counts as seen at any offset.
func bareLine(line string) string {
	line = strings.TrimSpace(line)
	rest := strings.TrimLeft(line, "0123456789")
	if rest != line && rest != "" && (rest[0] == ':' || rest[0] == '\t') {
		return strings.TrimSpace(rest[1:])
	}
	return line
}

// triples returns every run of three words in a text.
func triples(text string) map[string]bool {
	w := words.FindAllString(strings.ToLower(text), -1)
	set := map[string]bool{}
	for i := 0; i+2 < len(w); i++ {
		set[strings.Join(w[i:i+3], " ")] = true
	}
	return set
}

// alike reports whether two texts share at least half of all their word triples.
func alike(a, b map[string]bool) bool {
	shared := 0
	for t := range a {
		if b[t] {
			shared++
		}
	}
	return shared*2 >= len(a)+len(b)-shared
}
