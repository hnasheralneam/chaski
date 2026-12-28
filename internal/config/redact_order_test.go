package config

import (
	"strings"
	"testing"
)

func TestRedactHidesASecretThatStartsWithAnother(t *testing.T) {
	c := &Config{}
	c.Search.FirecrawlAPIKey = "abcdefgh"
	c.LiteLLM.APIKey = "abcdefgh-longer-tail"
	if got := c.Redact("key=abcdefgh-longer-tail and abcdefgh."); strings.Contains(got, "tail") || got != "key=[redacted] and [redacted]." {
		t.Fatalf("got %q", got)
	}
}
