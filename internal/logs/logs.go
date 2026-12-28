// Package logs keeps the server's log in rotating files and remembers its recent problems for the app.
package logs

import (
	"bufio"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	fileName    = "chaski.log"
	keptFiles   = 3
	keptEntries = 100
	stampLayout = "2006/01/02 15:04:05"
	infoMark    = "info: "
)

// maxFile is the size at which a new file is started.
var maxFile int64 = 5 << 20

var stamped = regexp.MustCompile(`^\d{4}/\d\d/\d\d \d\d:\d\d:\d\d `)

// Problem is a logged failure. The same message several times in a row is one problem with a count.
type Problem struct {
	Time    time.Time `json:"time"`
	Message string    `json:"message"`
	Count   int       `json:"count"`
}

// Log receives the output of the standard logger.
type Log struct {
	redact func(string) string

	mu       sync.Mutex
	path     string
	file     *os.File // nil when the file cannot be written; the log then only goes to standard error
	size     int64
	problems []Problem
}

// Info logs something worth knowing that is not a problem.
func Info(format string, args ...any) { log.Printf(infoMark+format, args...) }

// Open continues the log in dir. The returned log works even when there is an error, without a file.
func Open(dir string, redact func(string) string) (*Log, error) {
	l := &Log{redact: redact, path: filepath.Join(dir, fileName)}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return l, err
	}
	l.readBack()
	return l, l.open()
}

func (l *Log) open() error {
	f, err := os.OpenFile(l.path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	info, err := f.Stat()
	if err != nil {
		return errors.Join(err, f.Close())
	}
	l.file, l.size = f, info.Size()
	return nil
}

// Write takes one entry of the standard logger.
func (l *Log) Write(entry []byte) (int, error) {
	text := l.redact(string(entry))
	_, _ = os.Stderr.WriteString(text)
	l.mu.Lock()
	defer l.mu.Unlock()
	l.note(text)
	if l.file != nil && l.size > 0 && l.size+int64(len(text)) > maxFile {
		l.rotate()
	}
	if l.file != nil {
		n, _ := l.file.WriteString(text)
		l.size += int64(n)
	}
	return len(entry), nil
}

func (l *Log) rotate() {
	_ = l.file.Close()
	l.file = nil
	for i := keptFiles - 1; i > 0; i-- {
		from := l.path
		if i > 1 {
			from = fmt.Sprintf("%s.%d", l.path, i-1)
		}
		_ = os.Rename(from, fmt.Sprintf("%s.%d", l.path, i))
	}
	if err := l.open(); err != nil {
		fmt.Fprintf(os.Stderr, "server log: %v\n", err)
	}
}

// note remembers an entry that reports a problem.
func (l *Log) note(entry string) {
	if len(entry) < len(stampLayout)+1 {
		return
	}
	at, err := time.ParseInLocation(stampLayout, entry[:len(stampLayout)], time.Local)
	message := strings.TrimSpace(entry[len(stampLayout)+1:])
	if err != nil || message == "" || strings.HasPrefix(message, infoMark) {
		return
	}
	if r := []rune(message); len(r) > 2000 {
		message = string(r[:2000]) + "…"
	}
	if n := len(l.problems); n > 0 && l.problems[n-1].Message == message {
		l.problems[n-1].Time = at
		l.problems[n-1].Count++
		return
	}
	l.problems = append(l.problems, Problem{Time: at, Message: message, Count: 1})
	if extra := len(l.problems) - keptEntries; extra > 0 {
		l.problems = slices.Delete(l.problems, 0, extra)
	}
}

// readBack finds the problems of earlier runs in the files.
func (l *Log) readBack() {
	for _, path := range []string{l.path + ".1", l.path} {
		f, err := os.Open(path)
		if err != nil {
			continue
		}
		var entry strings.Builder
		r := bufio.NewReader(f)
		for {
			line, readErr := r.ReadString('\n')
			if line != "" {
				text := strings.TrimSuffix(strings.TrimSuffix(line, "\n"), "\r")
				if stamped.MatchString(text) {
					l.note(entry.String())
					entry.Reset()
				}
				entry.WriteString(text + "\n")
			}
			if readErr != nil {
				break
			}
		}
		l.note(entry.String())
		_ = f.Close()
	}
}

// Problems returns the recent problems, newest first, and the path of the current file.
func (l *Log) Problems() ([]Problem, string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := append([]Problem{}, l.problems...)
	slices.Reverse(out)
	return out, l.path
}
