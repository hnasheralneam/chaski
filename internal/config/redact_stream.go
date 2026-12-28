package config

import (
	"strings"
	"sync"
)

// StreamRedactor redacts output that arrives in pieces. It holds back an end that may be the start of a secret until
// the next piece shows whether it is.
type StreamRedactor struct {
	cfg  *Config
	mu   sync.Mutex
	held string
}

func (c *Config) StreamRedactor() *StreamRedactor { return &StreamRedactor{cfg: c} }

// Next returns the text that can be shown once piece has arrived.
func (r *StreamRedactor) Next(piece string) string {
	r.mu.Lock()
	defer r.mu.Unlock()
	text := r.held + piece
	hold := 0
	for _, secret := range r.cfg.secretPairs() {
		for n := min(len(secret)-1, len(text)); n > hold; n-- {
			if strings.HasSuffix(text, secret[:n]) {
				hold = n
				break
			}
		}
	}
	// A whole secret may reach into the end that is held back. It is then held back from its start.
	cut := len(text) - hold
	for moved := true; moved && hold > 0; {
		moved = false
		for _, secret := range r.cfg.secretPairs() {
			from := max(0, cut-len(secret)+1)
			if i := strings.Index(text[from:min(len(text), cut+len(secret)-1)], secret); i >= 0 && from+i < cut {
				cut, moved = from+i, true
			}
		}
	}
	r.held = text[cut:]
	return r.cfg.Redact(text[:cut])
}

// Rest returns what is still held back when the output has ended.
func (r *StreamRedactor) Rest() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	text := r.held
	r.held = ""
	return r.cfg.Redact(text)
}
