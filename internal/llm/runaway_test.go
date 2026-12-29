package llm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRunawayAnswersAreCutOff(t *testing.T) {
	var varied strings.Builder
	for i := range 2000 {
		fmt.Fprintf(&varied, "| row %d | same | same |\n", i)
	}
	paragraph := strings.Repeat("a", 900) + " überall\n"
	for _, tc := range []struct {
		name, field, text string
		runaway           bool
	}{
		{"one word", "content", strings.Repeat("the ", 5000), true},
		{"a paragraph while thinking", "reasoning_content", "Hm. " + strings.Repeat(paragraph, 20), true},
		{"a table", "content", varied.String(), false},
		{"a long line of dashes", "content", "Title\n" + strings.Repeat("-", 3000) + "\n" + varied.String(), false},
		{"a passage said twice", "content", strings.Repeat(varied.String()[:8000], 2), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				calls++
				for rest := []rune(tc.text); len(rest) > 0; {
					n := min(50, len(rest))
					raw, _ := json.Marshal(string(rest[:n]))
					fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{%q:%s}}]}\n\n", tc.field, raw)
					rest = rest[n:]
				}
				fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{},\"finish_reason\":\"stop\"}]}\n\n")
			}))
			defer srv.Close()
			got := 0
			_, err := NewClient(srv.URL, "").StreamChat(context.Background(), ChatRequest{Model: "m"}, func(d StreamDelta) {
				got += len(d.ContentDelta) + len(d.ReasoningDelta)
			})
			if errors.Is(err, ErrRunaway) != tc.runaway || !tc.runaway && err != nil || calls != 1 {
				t.Fatalf("err = %v after %d calls", err, calls)
			}
			if tc.runaway && got > runawayWindow+2*runawayEvery {
				t.Fatalf("noticed only after %d bytes", got)
			}
		})
	}
	if got := TrimRunaway("Hm. " + strings.Repeat(paragraph, 20)); got != "Hm. "+paragraph {
		t.Fatalf("trimmed to %d bytes", len(got))
	}
	if got := TrimRunaway("short short short"); got != "short short short" {
		t.Fatalf("got %q", got)
	}
}
