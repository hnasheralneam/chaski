package wiki

import (
	"strings"
	"testing"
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
	if err := m.Edit("infra", "5432", "5433"); err != nil {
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
