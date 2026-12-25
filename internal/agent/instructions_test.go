package agent

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"chaski/internal/config"
	"chaski/internal/store"

	"github.com/google/uuid"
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

func TestAboutUser(t *testing.T) {
	h := newHarness(t, &config.Config{}, func(int, wireReq) string { return text("ok") })
	ctx := context.Background()
	say := func(id uuid.UUID, msg string) string {
		t.Helper()
		h.mgr.Run(ctx, id, msg, SourceWeb)
		return h.reqs[len(h.reqs)-1].last().Content
	}
	if got := say(h.sess.ID, "one"); strings.Contains(got, "about the user") {
		t.Fatalf("there is no page yet: %q", got)
	}
	if err := h.mgr.wiki.Write(userPage, "- Uses Helix.\n"+strings.Repeat("x", 2*maxAboutUser)); err != nil {
		t.Fatal(err)
	}
	if got := say(h.sess.ID, "two"); !strings.Contains(got, "- Uses Helix.") || !strings.Contains(got, "shortened") || len(got) > maxAboutUser+1000 {
		t.Fatalf("the page belongs in the message, shortened: %d bytes, %.200q", len(got), got)
	}
	if got := say(h.sess.ID, "three"); strings.Contains(got, "Helix") {
		t.Fatalf("the page must not be sent twice: %q", got)
	}
	child := *h.sess
	child.ParentID = &h.sess.ID
	if files := h.mgr.Actor(h.sess.ID).instructions(&child); len(files) != 0 {
		t.Fatalf("subagents do not get the page: %v", files)
	}
}
