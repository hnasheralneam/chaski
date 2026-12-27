package agent

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"chaski/internal/config"
	"chaski/internal/store"

	"github.com/google/uuid"
)

func TestInstructionNews(t *testing.T) {
	var events []store.Event
	turn := func(text string) string {
		t.Helper()
		var files []instructionFile
		if text != "" {
			files = []instructionFile{{path: userPagePath, version: shortHash(text), text: text}}
		}
		surface := store.BuildSurface(events)
		news := strings.Join(instructionNews(files, surface), "\n")
		payload := map[string]any{"content": "hi"}
		if len(files) > 0 || len(surface.Instructions) > 0 {
			payload["instructions"] = versionsOf(files)
		}
		raw, _ := json.Marshal(payload)
		events = append(events, store.Event{Seq: int64(len(events) + 1), Kind: store.KindUserMessage, Payload: raw})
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
