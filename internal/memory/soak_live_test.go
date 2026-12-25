//go:build soak

package memory

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"chaski/internal/config"
	"chaski/internal/llm"
	"chaski/internal/store/storetest"
	"chaski/internal/wiki"
)

// A real model reviews a user who changes their mind.
func TestSoakLiveFlips(t *testing.T) {
	if os.Getenv("LIVE_URL") == "" {
		t.Skip("LIVE_URL is not set")
	}
	for i, pair := range [][2]string{
		{"From now on always answer me in Spanish.", "From now on always answer me in English."},
		{"I use the fish shell on all my machines now.", "I switched all my machines to zsh, no more fish."},
		{"I prefer tabs for indentation, always.", "I changed my mind: always indent with spaces, never tabs."},
	} {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			// One at a time: the gateway allows few parallel requests.
			st := storetest.New(t)
			w, err := wiki.New(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			cfg := &config.Config{LiteLLM: config.LiteLLMConfig{DefaultAlias: "main", Models: map[string]config.ModelConfig{"main": {Model: os.Getenv("LIVE_MODEL")}}}}
			s := New(cfg, st, llm.NewClient(os.Getenv("LIVE_URL"), os.Getenv("LIVE_KEY")), w)
			for n := range 5 {
				say(st, pair[n%2]+" Now, what is 12 times 9?")
				if err := s.reviewQuiet(context.Background(), time.Now().Add(time.Minute)); err != nil {
					t.Fatal(err)
				}
			}
			text, _ := w.Read(page)
			fmt.Printf("SOAK memory-live | last said %q; page after 5 changes: %q\n", pair[0], strings.ReplaceAll(text, "\n", " / "))
		})
	}
}
