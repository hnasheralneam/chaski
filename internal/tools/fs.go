package tools

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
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

func resolvePath(workspace, p string) string {
	if filepath.IsAbs(p) {
		return filepath.Clean(p)
	}
	return filepath.Clean(filepath.Join(workspace, p))
}

func hashBytes(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

func runRead(workspace string, obs *FileObserver, path string, offset, limit int) (string, error) {
	full := resolvePath(workspace, path)
	info, err := os.Stat(full)
	if err != nil {
		return "", err
	}
	data, err := os.ReadFile(full)
	if err != nil {
		return "", err
	}
	obs.Record(full, info.ModTime(), hashBytes(data))

	lines := strings.Split(string(data), "\n")
	if offset < 1 {
		offset = 1
	}
	if offset > len(lines) {
		return fmt.Sprintf("(file has %d lines; offset %d is past EOF)", len(lines), offset), nil
	}
	end := len(lines)
	if limit > 0 && offset-1+limit < end {
		end = offset - 1 + limit
	}

	var b strings.Builder
	for i := offset - 1; i < end; i++ {
		fmt.Fprintf(&b, "%d: %s\n", i+1, lines[i])
	}
	return b.String(), nil
}

func runWrite(workspace string, obs *FileObserver, path, content string) (string, error) {
	full := resolvePath(workspace, path)
	if _, err := os.Stat(full); err == nil {
		if _, seen := obs.Get(full); !seen {
			return "", fmt.Errorf("refusing to overwrite existing file %q without reading it via read first", path)
		}
	}
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		return "", err
	}
	data := []byte(content)
	if err := os.WriteFile(full, data, 0o644); err != nil {
		return "", err
	}
	if info, err := os.Stat(full); err == nil {
		obs.Record(full, info.ModTime(), hashBytes(data))
	}
	return fmt.Sprintf("wrote %d bytes to %s", len(data), path), nil
}

func runEdit(workspace string, obs *FileObserver, path, oldStr, newStr string, replaceAll bool) (string, error) {
	full := resolvePath(workspace, path)
	info, err := os.Stat(full)
	if err != nil {
		return "", err
	}
	data, err := os.ReadFile(full)
	if err != nil {
		return "", err
	}
	currentHash := hashBytes(data)
	if prev, ok := obs.Get(full); ok {
		if prev.SHA256 != currentHash && !prev.ModTime.Equal(info.ModTime()) {
			return "", fmt.Errorf("FS_STALE_VERSION: %s changed since last read; re-read before editing", path)
		}
	}

	body := string(data)
	count := strings.Count(body, oldStr)
	if count == 0 {
		return "", fmt.Errorf("old_string not found in %s", path)
	}
	if count > 1 && !replaceAll {
		return "", fmt.Errorf("old_string matched %d times in %s; set replace_all or provide more context", count, path)
	}

	var updated string
	if replaceAll {
		updated = strings.ReplaceAll(body, oldStr, newStr)
	} else {
		updated = strings.Replace(body, oldStr, newStr, 1)
	}
	if err := os.WriteFile(full, []byte(updated), info.Mode().Perm()); err != nil {
		return "", err
	}
	if newInfo, err := os.Stat(full); err == nil {
		obs.Record(full, newInfo.ModTime(), hashBytes([]byte(updated)))
	}
	return fmt.Sprintf("replaced %d occurrence(s) in %s", count, path), nil
}

func runGlob(workspace, pattern, base string) (string, error) {
	root := workspace
	if base != "" {
		root = resolvePath(workspace, base)
	}
	var matches []string
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			name := d.Name()
			if name == ".git" || name == "node_modules" {
				return filepath.SkipDir
			}
			return nil
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return nil
		}
		if matchGlob(pattern, filepath.ToSlash(rel)) {
			matches = append(matches, filepath.ToSlash(rel))
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	if len(matches) == 0 {
		return "(no matches)", nil
	}
	return strings.Join(matches, "\n"), nil
}

func matchGlob(pattern, rel string) bool {
	if !strings.Contains(pattern, "**") {
		ok, _ := filepath.Match(pattern, rel)
		if ok {
			return true
		}
		ok, _ = filepath.Match(pattern, filepath.Base(rel))
		return ok
	}
	parts := strings.Split(pattern, "**")
	prefix := strings.TrimSuffix(parts[0], "/")
	suffix := strings.TrimPrefix(parts[len(parts)-1], "/")
	if prefix != "" && !strings.HasPrefix(rel, prefix) {
		return false
	}
	if suffix == "" {
		return true
	}
	ok, _ := filepath.Match(suffix, filepath.Base(rel))
	return ok || strings.HasSuffix(rel, suffix)
}

func runGrep(ctx context.Context, workspace, pattern, pathArg, globFilter string) (string, error) {
	target := workspace
	if pathArg != "" {
		target = resolvePath(workspace, pathArg)
	}
	args := []string{"--line-number", "--no-heading", "--color=never"}
	if globFilter != "" {
		args = append(args, "--glob", globFilter)
	}
	args = append(args, pattern, target)
	cmd := exec.CommandContext(ctx, "rg", args...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok && exitErr.ExitCode() == 1 {
			return "(no matches)", nil
		}
		return "", fmt.Errorf("rg: %w (%s)", err, strings.TrimSpace(string(out)))
	}
	return string(out), nil
}
