package agent

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"chaski/internal/store"
)

func TestInstructionNews(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "AGENTS.md")
	var events []store.Event
	turn := func(text string) string {
		t.Helper()
		if text == "" {
			_ = os.Remove(path)
		} else {
			_ = os.WriteFile(path, []byte(text), 0o644)
		}
		files := projectInstructions(dir, false)
		news := strings.Join(instructionNews(files, store.BuildSurface(events)), "\n")
		events = append(events, store.Event{Seq: int64(len(events) + 1), Kind: store.KindUserMessage,
			Payload: []byte(fmt.Sprintf(`{"content":"hi","instructions":{%s}}`, func() string {
				if len(files) == 0 {
					return ""
				}
				return fmt.Sprintf("%q:%q", path, files[0].version)
			}()))})
		return news
	}
	for _, step := range []struct{ text, want string }{
		{"Use tabs.", "Use tabs."},
		{"Use tabs.", ""},
		{"Use spaces.", "Use spaces."},
		{"Use tabs.", "is back at version"},
		{"", "no longer exists"},
		{"", ""},
		{"Use spaces.", "is back at version"},
	} {
		got := turn(step.text)
		if (step.want == "") != (got == "") || !strings.Contains(got, step.want) {
			t.Fatalf("after %q: %q", step.text, got)
		}
		if strings.Contains(step.want, "back") && strings.Contains(got, "Use ") {
			t.Fatalf("the text must not be sent again: %q", got)
		}
	}
}
