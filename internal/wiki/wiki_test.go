package wiki

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestWikiCRUDAndGitHistory(t *testing.T) {
	m, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	if err := m.Write("../escape", "bad"); err == nil {
		t.Fatalf("expected path traversal rejection")
	}
	if err := m.Write("infra", "# Infra\nPostgres runs on 5432.\n"); err != nil {
		t.Fatal(err)
	}
	if err := m.Update("infra", func(text string, _ bool) (string, error) { return strings.Replace(text, "5432", "5433", 1), nil }); err != nil {
		t.Fatal(err)
	}
	body, err := m.Read("infra")
	if err != nil || !strings.Contains(body, "5433") {
		t.Fatalf("unexpected wiki body: %q (%v)", body, err)
	}
	pages, err := m.List()
	if err != nil || len(pages) != 1 || pages[0] != "infra" {
		t.Fatalf("unexpected pages: %+v (%v)", pages, err)
	}
	hist, err := m.History("infra", 10)
	if err != nil || len(hist) != 2 {
		t.Fatalf("expected 2 git commits, got %+v (%v)", hist, err)
	}
	diff, err := m.Diff(hist[0].Hash)
	if err != nil || !strings.Contains(diff, "+Postgres runs on 5433.") {
		t.Fatalf("unexpected diff: %q (%v)", diff, err)
	}
	if err := m.Delete("infra"); err != nil {
		t.Fatal(err)
	}
}

func TestTheUsersGitSetupDoesNotMatter(t *testing.T) {
	home := t.TempDir()
	hooks := filepath.Join(home, "hooks")
	_ = os.MkdirAll(hooks, 0o755)
	_ = os.WriteFile(filepath.Join(hooks, "pre-commit"), []byte("#!/bin/sh\nexit 1\n"), 0o755)
	_ = os.WriteFile(filepath.Join(home, ".gitconfig"), []byte("[commit]\n\tgpgSign = true\n[user]\n\tsigningKey = none\n[core]\n\thooksPath = "+hooks+"\n"), 0o644)
	t.Setenv("HOME", home)
	m, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Write("a", "one"); err != nil {
		t.Fatal(err)
	}
	if hist, err := m.History("a.md", 5); err != nil || len(hist) != 1 {
		t.Fatalf("%+v %v", hist, err)
	}
}

// A change runs git, which can take a while; reading or listing the wiki must not wait for it.
func TestReadsDoNotWaitForAChange(t *testing.T) {
	m, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Write("page", "one"); err != nil {
		t.Fatal(err)
	}
	m.change.Lock() // a writer is in the middle of its change
	done := make(chan error, 1)
	go func() {
		_, err := m.Read("page")
		if err == nil {
			_, err = m.List()
		}
		done <- err
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("reading the wiki waited for a change to finish")
	}
	m.change.Unlock()
}
