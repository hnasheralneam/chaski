package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"chaski/internal/config"
	"chaski/internal/store"
)

func TestGlobPatterns(t *testing.T) {
	for _, c := range []struct {
		pattern, path string
		want          bool
	}{
		{"*.go", "main.go", true},
		{"*.go", "deep/er/main.go", true},
		{"src/*.go", "src/a.go", true},
		{"src/*.go", "src/deep/a.go", false},
		{"**/*.go", "a.go", true},
		{"**/*.go", "x/y/a.go", true},
		{"src/**/*.ts", "src/a.ts", true},
		{"src/**/*.ts", "src/x/y/a.ts", true},
		{"src/**/*.ts", "srcfoo/a.ts", false},
		{"src/**/test/*.ts", "src/x/test/a.ts", true},
		{"src/**/test/*.ts", "src/x/test/deep/a.ts", false},
		{"src/**", "src/x/y", true},
		{"**/*.{ts,tsx}", "web/src/App.tsx", true},
		{"**/*.{ts,tsx}", "web/src/App.css", false},
		{"file?.txt", "file1.txt", true},
		{"file[0-3].txt", "file2.txt", true},
		{"file[!0-3].txt", "file2.txt", false},
		{"./docs/*.md", "docs/a.md", true},
		{"a+b(1).txt", "a+b(1).txt", true},
		{"días/*.txt", "días/uno.txt", true},
		{"*.go", "main.gob", false},
	} {
		match, err := compileGlob(c.pattern)
		if err != nil {
			t.Errorf("%s: %v", c.pattern, err)
		} else if got := match(c.path); got != c.want {
			t.Errorf("%s on %s = %v", c.pattern, c.path, got)
		}
	}
	for _, bad := range []string{"a[", "{a,b", "[z-a]"} {
		if _, err := compileGlob(bad); err == nil {
			t.Errorf("%q must be refused", bad)
		}
	}
}

func TestGlobAndGrep(t *testing.T) {
	ws := t.TempDir()
	put := func(name, body string) {
		path := filepath.Join(ws, name)
		_ = os.MkdirAll(filepath.Dir(path), 0o755)
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	put("src/a.ts", "needle one\n")
	put("src/b.tsx", "needle two\n")
	put("node_modules/x.ts", "needle three\n")
	put("--flag.ts", "nothing\n")
	ctx := context.Background()

	out, err := runGlob(ctx, ws, "**/*.{ts,tsx}", "")
	if err != nil || out != "--flag.ts\nsrc/a.ts\nsrc/b.tsx" {
		t.Fatalf("%q %v", out, err)
	}
	if _, err := runGlob(ctx, ws, "*", "no/such"); err == nil || !strings.Contains(err.Error(), "does not exist") {
		t.Fatalf("a missing folder must be named, got %v", err)
	}
	stopped, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := runGlob(stopped, ws, "*", ""); err == nil {
		t.Fatal("a stopped search must end")
	}

	if out, err := runGrep(ctx, ws, "needle", "", "*.tsx"); err != nil || !strings.Contains(out, "b.tsx:1:needle two") || strings.Contains(out, "a.ts:") {
		t.Fatalf("%q %v", out, err)
	}
	if out, err := runGrep(ctx, ws, "-absent", "", ""); err != nil || out != "(no matches)" {
		t.Fatalf("%q %v", out, err)
	}
	if _, err := runGrep(ctx, ws, "(", "", ""); err == nil {
		t.Fatal("a bad pattern must be explained")
	}
	if os.Getuid() == 0 {
		t.Skip("root can read everything")
	}
	put("locked/secret.ts", "needle\n")
	_ = os.Chmod(filepath.Join(ws, "locked"), 0)
	defer os.Chmod(filepath.Join(ws, "locked"), 0o755)
	if out, err := runGrep(ctx, ws, "needle", "", ""); err != nil || !strings.Contains(out, "needle one") {
		t.Fatalf("an unreadable folder hid the matches: %q %v", out, err)
	}
}

func TestOnlyOrdinaryFilesAreRead(t *testing.T) {
	ws := t.TempDir()
	r, ec := newTestRegistry(t, ws)
	pipe := filepath.Join(ws, "pipe")
	if err := syscall.Mkfifo(pipe, 0o644); err != nil {
		t.Fatal(err)
	}
	huge := filepath.Join(ws, "huge")
	if err := os.WriteFile(huge, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(huge, maxFileSize+1); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{pipe, huge} {
		done := make(chan error, 3)
		go func() {
			_, err := r.runRead(context.Background(), ec, readArgs{Path: path})
			done <- err
			_, err = r.runWrite(context.Background(), ec, writeArgs{Path: path, Content: "x"})
			done <- err
			_, err = r.runEdit(context.Background(), ec, editArgs{Path: path, OldString: "a", NewString: "b"})
			done <- err
		}()
		for range 3 {
			select {
			case err := <-done:
				if err == nil {
					t.Fatalf("%s was accepted", path)
				}
			case <-time.After(5 * time.Second):
				t.Fatalf("%s blocked the tool", path)
			}
		}
	}
}

func TestNothingStartsAfterShutdown(t *testing.T) {
	r, ec := newTestRegistry(t, t.TempDir())
	r.Close()
	if _, err := r.runExecute(context.Background(), ec, executeArgs{Command: "sleep 60", RunInBackground: true}); err == nil {
		t.Fatal("a command started after the server had stopped them all")
	}
}

func TestWebTools(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Query().Get("q") == "nothing":
			fmt.Fprint(w, `{"results":[]}`)
		case r.URL.Path == "/search":
			fmt.Fprintf(w, `{"results":[{"title":%q,"url":"https://a","content":" x "},{"title":"B","url":"https://b"}]}`, r.URL.Query().Get("q"))
		case r.URL.Path == "/v2/scrape":
			var body struct{ URL string }
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body.URL == "https://down" {
				http.Error(w, "down", http.StatusBadGateway)
				return
			}
			fmt.Fprintf(w, `{"data":{"markdown":"# %s %s"}}`, body.URL, r.Header.Get("Authorization"))
		}
	}))
	defer srv.Close()
	ctx := context.Background()
	if out, err := runWebSearch(ctx, srv.URL+"/", "a & b", 1); err != nil || out != "1. a & b\n   https://a\n   x\n" {
		t.Fatalf("%q %v", out, err)
	}
	if out, _ := runWebSearch(ctx, srv.URL, "nothing", 0); out != "(no results)" {
		t.Fatalf("%q", out)
	}
	if out, err := runWebRead(ctx, srv.URL, "key", "https://page"); err != nil || out != "# https://page Bearer key" {
		t.Fatalf("%q %v", out, err)
	}
	if _, err := runWebRead(ctx, srv.URL, "", "https://down"); err == nil || !strings.Contains(err.Error(), "502") {
		t.Fatalf("err = %v", err)
	}
	if _, err := runWebSearch(ctx, srv.URL+"/fail", "x", 0); err == nil {
		t.Fatal("a failing search endpoint must be reported")
	}
}

func TestSessionAndTodoTools(t *testing.T) {
	r, ec := newTestRegistry(t, t.TempDir())
	ctx := context.Background()
	sess, err := r.store.CreateSession(ctx, store.NewSession{Title: "Birds", WorkspacePath: "/w", Header: &config.RequestHeader{}})
	if err != nil {
		t.Fatal(err)
	}
	_, _ = r.store.AppendEvent(ctx, sess.ID, store.EventInput{Kind: store.KindUserMessage, Payload: map[string]string{"content": "the heron nests"}, SearchText: "the heron nests"})
	out, err := r.runSessionSearch(ctx, ec, sessionSearchArgs{Query: "heron"})
	if err != nil || !strings.Contains(out.Text, sess.ID.String()) || strings.Contains(out.Text, "<b>") {
		t.Fatalf("%q %v", out.Text, err)
	}
	if out, _ := r.runSessionSearch(ctx, ec, sessionSearchArgs{Query: "heron", Since: "2999-01-01T00:00:00Z"}); !strings.Contains(out.Text, "no matches") {
		t.Fatalf("%q", out.Text)
	}
	if out, err := r.runSessionRead(ctx, ec, sessionReadArgs{SessionID: sess.ID.String()}); err != nil || !strings.Contains(out.Text, "the heron nests") {
		t.Fatalf("%q %v", out.Text, err)
	}
	own := ec
	own.SessionID = sess.ID
	for _, id := range []string{"", "current"} {
		if out, err := r.runSessionRead(ctx, own, sessionReadArgs{SessionID: id, StartSeq: 1, EndSeq: 1}); err != nil || !strings.Contains(out.Text, "the heron nests") {
			t.Fatalf("%q: %q %v", id, out.Text, err)
		}
	}
	if out, _ := r.runSessionSearch(ctx, own, sessionSearchArgs{Query: "heron"}); !strings.Contains(out.Text, `"current" searches this one`) {
		t.Fatalf("%q", out.Text)
	}
	if out, err := r.runSessionSearch(ctx, own, sessionSearchArgs{Query: "heron", SessionID: "current"}); err != nil || !strings.Contains(out.Text, "heron nests") {
		t.Fatalf("%q %v", out.Text, err)
	}
	if _, err := r.runSessionRead(ctx, ec, sessionReadArgs{SessionID: "nope"}); err == nil {
		t.Fatal("a bad ID must be refused")
	}
	if out, err := runTodoWrite(ctx, ec, todoArgs{Todos: []Todo{{"a", "completed"}, {"b", "in_progress"}}}); err != nil || out.Text != "1 of 2 done, 1 in progress" {
		t.Fatalf("%q %v", out.Text, err)
	}
	for _, bad := range []Todo{{" ", "pending"}, {"a", "maybe"}} {
		if _, err := runTodoWrite(ctx, ec, todoArgs{Todos: []Todo{bad}}); err == nil {
			t.Fatalf("%+v must be refused", bad)
		}
	}
}

// The stand-in browser prints its arguments, so the test sees what the real one would be told.
func TestBrowserCommands(t *testing.T) {
	ws := t.TempDir()
	r, ec := newTestRegistry(t, ws)
	bin := filepath.Join(ws, "fake-browser")
	script := `#!/bin/bash
shift 3
case "$1" in
  screenshot) [ "$2" = --full ] && shift; printf 'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==' | base64 -d > "$2";;
  click) [ "$2" = @gone ] && { echo "no such element"; exit 1; }; echo "did $*";;
  *) echo "did $*";;
esac
`
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	r.cfg.Browser.Binary = bin
	page := filepath.Join(ws, "a page.html")
	_ = os.WriteFile(page, []byte("<p>"), 0o644)
	for _, c := range []struct {
		args browserArgs
		want string
	}{
		{browserArgs{Action: "open", URL: "example.com"}, "did open https://example.com\n\ndid snapshot -i -c"},
		{browserArgs{Action: "open", URL: "localhost:3000/x"}, "did open http://localhost:3000/x"},
		{browserArgs{Action: "open", URL: "a page.html"}, "did open file://" + ws + "/a%20page.html"},
		{browserArgs{Action: "fill", Target: "@e1", Text: "hi there"}, "did fill @e1 hi there"},
		{browserArgs{Action: "wait", Text: "500"}, "did wait 500"},
		{browserArgs{Action: "wait", Text: "Done"}, "did wait --text Done"},
		{browserArgs{Action: "text"}, "did get text body"},
		{browserArgs{Action: "scroll"}, "did scroll down 600"},
	} {
		out, err := r.runBrowser(context.Background(), ec, c.args)
		if err != nil || !strings.HasPrefix(out.Text, c.want) {
			t.Errorf("%+v = %q %v", c.args, out.Text, err)
		}
	}
	for _, bad := range []browserArgs{{Action: "open"}, {Action: "click"}, {Action: "dance"}, {Action: "click", Target: "@gone"}} {
		if _, err := r.runBrowser(context.Background(), ec, bad); err == nil {
			t.Errorf("%+v must fail", bad)
		}
	}
	if out, err := r.runBrowser(context.Background(), ec, browserArgs{Action: "screenshot", Full: true}); err != nil || len(out.Images) != 1 {
		t.Fatalf("%+v %v", out, err)
	}
}
