package llm

import (
	"errors"
	"strings"
)

// ErrRunaway is returned when a model keeps writing the same text, which it would do until its output limit.
var ErrRunaway = errors.New("the model kept writing the same text")

const (
	runawayWindow = 6000 // the end of a text that is examined
	runawayTimes  = 5    // how often a passage must fill it
	runawayEvery  = 1000 // new text between two checks
)

// runawayCheck watches a text as it grows.
type runawayCheck struct{ checked int }

func (r *runawayCheck) hit(text string) bool {
	if len(text) < runawayWindow || len(text)-r.checked < runawayEvery {
		return false
	}
	r.checked = len(text)
	return period(text) > 0
}

// period returns the length of the passage that repeats without a change at the end of text, or 0.
func period(text string) int {
	if len(text) < runawayWindow {
		return 0
	}
	tail := text[len(text)-runawayWindow:]
	border := make([]int, len(tail)) // the longest start of each prefix that is also its end
	for i := 1; i < len(tail); i++ {
		k := border[i-1]
		for k > 0 && tail[i] != tail[k] {
			k = border[k-1]
		}
		if tail[i] == tail[k] {
			k++
		}
		border[i] = k
	}
	if p := len(tail) - border[len(tail)-1]; p <= runawayWindow/runawayTimes {
		return p
	}
	return 0
}

// TrimRunaway cuts a repeating end down to its first passage, so the model does not take it up again.
func TrimRunaway(text string) string {
	p := period(text)
	if p == 0 {
		return text
	}
	start := len(text) - p
	for start > 0 && text[start-1] == text[start-1+p] {
		start--
	}
	return strings.ToValidUTF8(text[:start+p], "")
}
