package tools

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"chaski/internal/blobs"
	"chaski/internal/store"

	"github.com/pmezard/go-difflib/difflib"
)

const (
	maxDiffInput = 1 << 20
	maxDiffText  = 64 << 10
	notText      = "(too large or not text)"
)

// FileChange records one write by the agent, with enough to show it and take it back.
type FileChange struct {
	Path string `json:"path"`
	// Before is the blob holding the previous content; empty for a new file.
	Before  string `json:"before,omitempty"`
	After   string `json:"after"`
	Added   int    `json:"added"`
	Removed int    `json:"removed"`
	Diff    string `json:"diff"`
}

// commitChange writes a file and describes the change. The old content is saved first, so a change can always be undone.
// seen is false if the agent does not know the rest of the content, and has to read it before replacing it all.
func (r *Registry) commitChange(ctx context.Context, ec ExecContext, full string, before, after []byte, existed bool, perm fs.FileMode, seen bool) (*FileChange, error) {
	change := &FileChange{Path: full, After: blobs.Hash(after)}
	if existed {
		sha, err := r.blobs.Put(ctx, before, "application/octet-stream")
		if err != nil {
			return nil, fmt.Errorf("save the previous version: %w", err)
		}
		change.Before = sha
	}
	if err := os.WriteFile(full, after, perm); err != nil {
		return nil, err
	}
	if info, err := os.Stat(full); err == nil && seen {
		ec.Observer.Record(full, info.ModTime(), change.After)
	}
	change.describe(before, after)
	if change.After == change.Before {
		return nil, nil
	}
	return change, nil
}

func isBinaryPath(p string) bool {
	switch strings.ToLower(filepath.Ext(p)) {
	case ".pdf", ".xlsx", ".xls", ".docx", ".doc", ".pptx", ".ppt",
		".odt", ".ods", ".odp", ".odg", ".zip", ".gz", ".tar",
		".png", ".jpg", ".jpeg", ".gif", ".webp", ".bmp", ".ico":
		return true
	}
	return false
}

func (c *FileChange) describe(before, after []byte) {
	if isBinaryPath(c.Path) || len(before)+len(after) > maxDiffInput || bytes.IndexByte(before, 0) >= 0 || bytes.IndexByte(after, 0) >= 0 {
		c.Diff = notText
		return
	}
	split := func(b []byte) []string {
		if len(b) == 0 {
			return nil
		}
		return strings.SplitAfter(strings.TrimSuffix(string(b), "\n")+"\n", "\n")
	}
	trim := func(l []string) []string {
		if n := len(l); n > 0 && l[n-1] == "" {
			return l[:n-1]
		}
		return l
	}
	text, _ := difflib.GetUnifiedDiffString(difflib.UnifiedDiff{A: trim(split(before)), B: trim(split(after)), Context: 3})
	for line := range strings.Lines(text) {
		switch line[0] {
		case '+':
			c.Added++
		case '-':
			c.Removed++
		}
	}
	c.Diff = store.Truncate(text, maxDiffText)
}

// ErrChangedSince is returned when a file no longer holds what the agent wrote.
var ErrChangedSince = errors.New("the file has changed since this edit, so it was left alone")

// Undo restores the content a change replaced, or removes a file the change created.
func (r *Registry) Undo(c FileChange) error {
	defer r.files.lock(c.Path)()
	current, err := os.ReadFile(c.Path)
	if err != nil {
		return err
	}
	if blobs.Hash(current) != c.After {
		return ErrChangedSince
	}
	if c.Before == "" {
		return os.Remove(c.Path)
	}
	before, err := r.blobs.Read(c.Before)
	if err != nil {
		return err
	}
	info, err := os.Stat(c.Path)
	if err != nil {
		return err
	}
	return os.WriteFile(c.Path, before, info.Mode().Perm())
}

func fileModTime(path string) time.Time {
	if info, err := os.Stat(path); err == nil {
		return info.ModTime()
	}
	return time.Time{}
}

// undone starts the observation of a file whose change the user took back.
const undone = "undone:"

// Forget marks a file as changed by someone else, so the agent must read it again before writing to it.
func (f *FileObserver) Forget(path string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if o, ok := f.obs[path]; ok {
		f.obs[path] = FileObservation{ModTime: time.Time{}, SHA256: undone + o.SHA256}
	}
}
