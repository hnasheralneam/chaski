package logs

import (
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestLog(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "logs")
	redact := func(s string) string { return strings.ReplaceAll(s, "hunter2", "[redacted]") }
	l, err := Open(dir, redact)
	if err != nil {
		t.Fatal(err)
	}
	log.SetOutput(l)
	defer log.SetOutput(os.Stderr)
	Info("started")
	log.Printf("mcp: login hunter2 failed\nwith details")
	log.Printf("mcp: login hunter2 failed\nwith details")
	log.Printf("discord: gone")

	check := func(l *Log) {
		t.Helper()
		got, _ := l.Problems()
		if len(got) != 2 || got[0].Message != "discord: gone" || got[1].Count != 2 || got[1].Message != "mcp: login [redacted] failed\nwith details" {
			t.Fatalf("problems = %+v", got)
		}
	}
	check(l)
	again, err := Open(dir, redact) // a restart keeps them
	if err != nil {
		t.Fatal(err)
	}
	check(again)

	defer func(n int64) { maxFile = n }(maxFile)
	maxFile = 500
	for range 60 {
		log.Printf("filler line that takes some room")
	}
	files, _ := filepath.Glob(filepath.Join(dir, "*"))
	if len(files) != keptFiles {
		t.Fatalf("files = %v", files)
	}
	for _, f := range files {
		if info, _ := os.Stat(f); info.Size() > maxFile || info.Mode().Perm() != 0o600 {
			t.Errorf("%s: %d bytes, %v", f, info.Size(), info.Mode())
		}
	}
}

func TestReadBackSurvivesLongLines(t *testing.T) {
	dir := t.TempDir()
	at := time.Now().Format(stampLayout)
	longInfo := at + " info: " + strings.Repeat("x", 2<<20) + "\n"
	longProblem := at + " " + strings.Repeat("y", 2<<20) + "\n"
	contents := longInfo + longProblem + at + " problem after long lines\n"
	if err := os.WriteFile(filepath.Join(dir, fileName), []byte(contents), 0o600); err != nil {
		t.Fatal(err)
	}
	l, err := Open(dir, func(s string) string { return s })
	if err != nil {
		t.Fatal(err)
	}
	got, _ := l.Problems()
	if len(got) != 2 {
		t.Fatalf("problems = %d: %+v", len(got), got)
	}
	if got[0].Message != "problem after long lines" {
		t.Fatalf("newest problem = %q", got[0].Message)
	}
	if n := len([]rune(got[1].Message)); n != 2001 || !strings.HasSuffix(got[1].Message, "…") {
		t.Fatalf("long problem has %d runes", n)
	}
}
