package tools

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"chaski/internal/blobs"
	"chaski/internal/store"
)

type FileObservation struct {
	ModTime time.Time
	SHA256  string
}

type FileObserver struct {
	mu  sync.Mutex
	obs map[string]FileObservation
}

func NewFileObserver() *FileObserver {
	return &FileObserver{obs: make(map[string]FileObservation)}
}

func (f *FileObserver) Record(path string, modTime time.Time, sum string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.obs[path] = FileObservation{ModTime: modTime, SHA256: sum}
}

func (f *FileObserver) Get(path string) (FileObservation, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	o, ok := f.obs[path]
	return o, ok
}

// maxFileSize keeps one call from filling the server's memory.
const maxFileSize = 64 << 20

// readRegular reads an ordinary file. Devices and pipes can block or never end.
func readRegular(path string) ([]byte, os.FileInfo, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, nil, err
	}
	switch {
	case info.IsDir():
		return nil, info, fmt.Errorf("%s is a directory; use glob to list files", path)
	case !info.Mode().IsRegular():
		return nil, info, fmt.Errorf("%s is not a regular file", path)
	case info.Size() > maxFileSize:
		return nil, info, fmt.Errorf("%s is too large (%d MB); use execute to read a part of it", path, info.Size()>>20)
	}
	data, err := os.ReadFile(path)
	return data, info, err
}

func resolvePath(workspace, p string) string {
	if p == "~" || strings.HasPrefix(p, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			p = home + p[1:]
		}
	}
	if filepath.IsAbs(p) {
		return filepath.Clean(p)
	}
	return filepath.Clean(filepath.Join(workspace, p))
}

type readArgs struct {
	Path   string `json:"path"`
	Offset int    `json:"offset"`
	Limit  int    `json:"limit"`
}

type writeArgs struct {
	Path    string `json:"path"`
	Content string `json:"content"`
}

type editArgs struct {
	Path       string `json:"path"`
	OldString  string `json:"old_string"`
	NewString  string `json:"new_string"`
	ReplaceAll bool   `json:"replace_all"`
}

type searchArgs struct {
	Pattern string `json:"pattern"`
	Path    string `json:"path"`
	Glob    string `json:"glob"`
}

func (r *Registry) registerFileTools() {
	r.Register("read", Typed(r.runRead))
	r.Register("write", Typed(r.runWrite))
	r.Register("edit", Typed(r.runEdit))
	r.Register("glob", Typed(func(ctx context.Context, ec ExecContext, a searchArgs) (Output, error) {
		if f, root, ok := matchLocalFolder(ec, a.Path, true); ok {
			return Text(r.globLocalFolder(ctx, f, root, a.Pattern))
		}
		return Text(runGlob(ctx, ec.Workspace, a.Pattern, a.Path))
	}))
	r.Register("grep", Typed(func(ctx context.Context, ec ExecContext, a searchArgs) (Output, error) {
		if f, root, ok := matchLocalFolder(ec, a.Path, true); ok {
			return Text(r.grepLocalFolder(ctx, f, root, a.Pattern, a.Glob))
		}
		return Text(runGrep(ctx, ec.Workspace, a.Pattern, a.Path, a.Glob))
	}))
}

func (r *Registry) runRead(ctx context.Context, ec ExecContext, a readArgs) (Output, error) {
	if f, remotePath, ok := matchLocalFolder(ec, a.Path, true); ok {
		return r.readLocalFolderFile(ctx, f, remotePath, a.Offset, a.Limit)
	}
	full := resolvePath(ec.Workspace, a.Path)
	unlock := r.files.lock(full)
	data, info, err := readRegular(full)
	unlock()
	if err != nil {
		return Output{}, explainMissingFile(full, err)
	}
	ec.Observer.Record(full, info.ModTime(), blobs.Hash(data))

	if strings.HasPrefix(http.DetectContentType(data), "image/") {
		img, err := r.blobs.PutImage(ctx, data, filepath.Base(full))
		if err != nil {
			return Output{}, err
		}
		return Output{Text: fmt.Sprintf("Image %s, shown to you at %d x %d. The user does not see it; to show it, put ![description](path) in your reply, with a file in the workspace.", a.Path, img.Width, img.Height), Images: []store.Attachment{img}}, nil
	}
	if bytes.IndexByte(data[:min(len(data), 8000)], 0) >= 0 {
		return Output{}, fmt.Errorf("%s is a binary file (%d bytes); inspect it with execute", a.Path, len(data))
	}

	lines := strings.Split(string(data), "\n")
	start := max(a.Offset, 1)
	if start > len(lines) {
		return Output{Text: fmt.Sprintf("(file has %d lines; offset %d is past EOF)", len(lines), start)}, nil
	}
	end := len(lines)
	if a.Limit > 0 {
		end = min(end, start-1+a.Limit)
	}
	var b strings.Builder
	for i := start - 1; i < end; i++ {
		fmt.Fprintf(&b, "%d: %s\n", i+1, lines[i])
	}
	return Output{Text: b.String()}, nil
}

func (r *Registry) runWrite(ctx context.Context, ec ExecContext, a writeArgs) (Output, error) {
	full := resolvePath(ec.Workspace, a.Path)
	defer r.files.lock(full)()
	before, _, err := readRegular(full)
	exists := err == nil
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return Output{}, err
	}
	if exists {
		prev, seen := ec.Observer.Get(full)
		if !seen {
			return Output{}, fmt.Errorf("refusing to overwrite existing file %q without reading it via read first", a.Path)
		}
		if prev.SHA256 != blobs.Hash(before) {
			return Output{}, fmt.Errorf("FS_STALE_VERSION: %s changed since last read; re-read before overwriting", a.Path)
		}
	}
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		return Output{}, err
	}
	change, err := r.commitChange(ctx, ec, full, before, []byte(a.Content), exists, 0o644, true)
	if err != nil {
		return Output{}, err
	}
	return Output{Text: fmt.Sprintf("wrote %d bytes to %s", len(a.Content), a.Path), Change: change}, nil
}

// runEdit replaces text in a file. When someone else changed the file since the agent last saw it, the edit still
// applies if its text is there exactly once: it then says what it means to replace. Asking for another read instead
// would keep agents that share a file from ever getting their turn.
func (r *Registry) runEdit(ctx context.Context, ec ExecContext, a editArgs) (Output, error) {
	full := resolvePath(ec.Workspace, a.Path)
	defer r.files.lock(full)()
	data, info, err := readRegular(full)
	if err != nil {
		return Output{}, explainMissingFile(full, err)
	}
	prev, seen := ec.Observer.Get(full)
	stale := seen && prev.SHA256 != blobs.Hash(data)
	if stale && (a.ReplaceAll || strings.HasPrefix(prev.SHA256, undone)) {
		return Output{}, fmt.Errorf("FS_STALE_VERSION: %s changed since last read; re-read before editing", a.Path)
	}
	if a.OldString == "" {
		return Output{}, errors.New("old_string is empty; use write to create a file")
	}

	body := string(data)
	count := strings.Count(body, a.OldString)
	switch {
	case count == 0 && stale:
		return Output{}, fmt.Errorf("FS_STALE_VERSION: old_string not found in %s, which changed since you last read it; re-read it", a.Path)
	case count == 0:
		return Output{}, fmt.Errorf("old_string not found in %s; read the file and copy the text exactly", a.Path)
	case count > 1 && !a.ReplaceAll:
		return Output{}, fmt.Errorf("old_string matched %d times in %s; set replace_all or provide more context", count, a.Path)
	}
	updated := strings.ReplaceAll(body, a.OldString, a.NewString)
	change, err := r.commitChange(ctx, ec, full, data, []byte(updated), true, info.Mode().Perm(), !stale)
	if err != nil {
		return Output{}, err
	}
	text := fmt.Sprintf("replaced %d occurrence(s) in %s", count, a.Path)
	if stale {
		text += "\n[Someone else changed other parts of this file since you last read it. Their changes are kept; read the file again if they matter to you.]"
	}
	return Output{Text: text, Change: change}, nil
}

// explainMissingFile names the nearest folder that exists and what is in it, so the model does not guess again.
func explainMissingFile(full string, err error) error {
	if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	dir := filepath.Dir(full)
	entries, derr := os.ReadDir(dir)
	for derr != nil && dir != filepath.Dir(dir) {
		dir = filepath.Dir(dir)
		entries, derr = os.ReadDir(dir)
	}
	names := make([]string, 0, 30)
	for _, e := range entries {
		if len(names) == 30 {
			names = append(names, "…")
			break
		}
		names = append(names, e.Name())
	}
	return fmt.Errorf("%s does not exist; %s contains: %s", full, dir, strings.Join(names, ", "))
}
