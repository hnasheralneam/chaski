package logs

import (
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"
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
