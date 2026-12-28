package llm

import (
	"errors"
	"net/http"
	"regexp"
	"slices"
	"strings"
)

// effortScale orders every reasoning effort a gateway may know. Each model accepts its own subset.
var effortScale = []string{"none", "minimal", "low", "medium", "high", "xhigh", "max"}

var (
	effortList = regexp.MustCompile(`(?i)(?:should be|must be|one of|supported values)[^\n]*`)
	quotedWord = regexp.MustCompile(`['"\x60](\w+)['"\x60]`)
)

// rejectedEffort reports whether err is about the reasoning effort, with the levels it says the model accepts.
// No levels means the model takes no effort at all.
func rejectedEffort(err error) (levels []string, rejected bool) {
	var api *APIError
	if !errors.As(err, &api) || api.Status != http.StatusBadRequest && api.Status != http.StatusUnprocessableEntity ||
		!strings.Contains(api.Message, "reasoning_effort") {
		return nil, false
	}
	levels = []string{}
	for _, word := range quotedWord.FindAllStringSubmatch(effortList.FindString(api.Message), -1) {
		if slices.Contains(effortScale, word[1]) {
			levels = append(levels, word[1])
		}
	}
	return levels, true
}

// nearestEffort picks the accepted level closest to the wanted one, preferring more thinking when two are as close.
func nearestEffort(want string, levels []string) string {
	at, best, distance := slices.Index(effortScale, want), "", len(effortScale)
	for i, level := range effortScale {
		if d := max(i-at, at-i); slices.Contains(levels, level) && d <= distance {
			best, distance = level, d
		}
	}
	return best
}

// modelKey tells apart models of the same name on different endpoints.
type modelKey struct{ endpoint, model string }

// EffortLevels returns the efforts a model accepts, or nil while no request has shown that it is picky.
func (c *Client) EffortLevels(endpoint, model string) []string {
	return c.effortLevels(modelKey{endpoint, model})
}

func (c *Client) effortLevels(key modelKey) []string {
	c.effortMu.Lock()
	defer c.effortMu.Unlock()
	return c.efforts[key]
}

// fitEffort returns the effort to send for a model.
func (c *Client) fitEffort(key modelKey, effort string) string {
	levels := c.effortLevels(key)
	if effort == "" || levels == nil {
		return effort
	}
	return nearestEffort(effort, levels)
}

func (c *Client) learnEfforts(key modelKey, levels []string) {
	c.effortMu.Lock()
	if c.efforts == nil {
		c.efforts = map[modelKey][]string{}
	}
	c.efforts[key] = levels
	cb := c.OnEffortsChanged
	var snap map[string][]string
	if cb != nil {
		snap = c.exportEffortsLocked()
	}
	c.effortMu.Unlock()
	if cb != nil {
		cb(snap)
	}
}

func (c *Client) exportEffortsLocked() map[string][]string {
	out := make(map[string][]string, len(c.efforts))
	for k, v := range c.efforts {
		out[k.endpoint+"\x00"+k.model] = slices.Clone(v)
	}
	return out
}

// ImportEfforts seeds the learned effort levels map from persisted state.
func (c *Client) ImportEfforts(saved map[string][]string) {
	if len(saved) == 0 {
		return
	}
	c.effortMu.Lock()
	defer c.effortMu.Unlock()
	if c.efforts == nil {
		c.efforts = map[modelKey][]string{}
	}
	for rawKey, levels := range saved {
		endpoint, model, _ := strings.Cut(rawKey, "\x00")
		c.efforts[modelKey{endpoint: endpoint, model: model}] = slices.Clone(levels)
	}
}
