package discord

import (
	"fmt"
	"strings"
	"testing"
)

type fakeMessenger struct {
	sends []string
	edits []string
	files []string
}

func (f *fakeMessenger) Send(_, content string) (string, error) {
	f.sends = append(f.sends, content)
	return fmt.Sprintf("m%d", len(f.sends)), nil
}

func (f *fakeMessenger) Edit(_, _, content string) error {
	f.edits = append(f.edits, content)
	return nil
}

func (f *fakeMessenger) SendFile(_, filename, content string) error {
	f.files = append(f.files, filename+":"+fmt.Sprintf("%d", len(content)))
	return nil
}

func TestGuildScopeFiltering(t *testing.T) {
	if isAllowedScope("", "123", "", "123") {
		t.Fatalf("DMs (empty guildID) must always be ignored")
	}
	if !isAllowedScope("g1", "123", "", "123") {
		t.Fatalf("configured channel should be allowed")
	}
	if !isAllowedScope("g1", "thread99", "123", "123") {
		t.Fatalf("child thread of configured channel should be allowed")
	}
	if isAllowedScope("g1", "other", "otherParent", "123") {
		t.Fatalf("unrelated channel must be ignored")
	}
}

func TestStreamEditorRolloverAndAttachment(t *testing.T) {
	fm := &fakeMessenger{}
	ed := NewStreamEditor(fm, "t1")
	ed.Append(strings.Repeat("a", 2100))
	ed.Finish()
	if len(fm.sends) < 2 {
		t.Fatalf("expected rollover across multiple messages, got %d sends", len(fm.sends))
	}

	fm2 := &fakeMessenger{}
	ed2 := NewStreamEditor(fm2, "t2")
	ed2.full.WriteString(strings.Repeat("x", fileThreshold+10))
	ed2.Finish()
	if len(fm2.files) != 1 {
		t.Fatalf("expected markdown attachment spillover, got %+v", fm2.files)
	}
}
