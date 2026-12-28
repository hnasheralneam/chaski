package config

import (
	"strings"
	"testing"
)

func TestStreamRedactorFindsSplitSecrets(t *testing.T) {
	c := &Config{}
	c.Search.FirecrawlAPIKey = "abcdefgh"
	c.LiteLLM.APIKey = "abcdefgh-longer-abc"
	text := "one abcdefgh two abcdefgh-longer-abc three abcdefgabcdefgh, é end abcdef"
	want := c.Redact(text)
	if strings.Contains(want, "abcdefgh") {
		t.Fatal(want)
	}
	for size := 1; size <= len(text); size++ {
		r := c.StreamRedactor()
		var got strings.Builder
		for i := 0; i < len(text); i += size {
			got.WriteString(r.Next(text[i:min(i+size, len(text))]))
		}
		got.WriteString(r.Rest())
		if got.String() != want {
			t.Fatalf("pieces of %d: got %q, want %q", size, got.String(), want)
		}
	}
}

func TestStreamRedactorShowsPlainTextAtOnce(t *testing.T) {
	c := &Config{}
	c.LiteLLM.APIKey = "sk-secret-key"
	if got := c.StreamRedactor().Next("building...\n"); got != "building...\n" {
		t.Fatalf("got %q", got)
	}
}
