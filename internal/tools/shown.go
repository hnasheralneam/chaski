package tools

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func hasExtension(name string, exts []string) bool {
	lower := strings.ToLower(name)
	for _, ext := range exts {
		if strings.HasSuffix(lower, ext) {
			return true
		}
	}
	return false
}

// maxScanEntries and maxScanTime bound the search for documents in a large workspace.
const (
	maxScanEntries   = 20_000
	maxScanTime      = 200 * time.Millisecond
	maxSnapshotFile  = 16 << 20
	maxSnapshotTotal = 32 << 20
)

type docSnapshot struct {
	existed map[string]bool
	data    map[string][]byte
}

// snapshotDocuments captures existing plugin-viewable documents before a local command runs so Undo restores
// edited files instead of deleting them.
func (r *Registry) snapshotDocuments(root string) docSnapshot {
	snap := docSnapshot{
		existed: make(map[string]bool),
		data:    make(map[string][]byte),
	}
	if r.Opens == nil || r.blobs == nil {
		return snap
	}
	exts := r.Opens()
	if len(exts) == 0 {
		return snap
	}
	deadline := time.Now().Add(maxScanTime)
	seen := 0
	var total int64
	for dirs := []string{root}; len(dirs) > 0; dirs = dirs[1:] {
		entries, _ := os.ReadDir(dirs[0])
		if seen += len(entries); seen > maxScanEntries || time.Now().After(deadline) {
			break
		}
		for _, e := range entries {
			name := e.Name()
			if strings.HasPrefix(name, ".") || strings.HasPrefix(name, "~$") || name == "node_modules" {
				continue
			}
			path := filepath.Join(dirs[0], name)
			if e.IsDir() {
				dirs = append(dirs, path)
				continue
			}
			if e.Type()&fs.ModeType != 0 || !hasExtension(name, exts) {
				continue
			}
			info, err := e.Info()
			if err != nil {
				continue
			}
			snap.existed[path] = true
			if info.Size() <= maxSnapshotFile && total+info.Size() <= maxSnapshotTotal {
				if raw, readErr := os.ReadFile(path); readErr == nil {
					snap.data[path] = raw
					total += int64(len(raw))
				}
			}
		}
	}
	return snap
}

// writtenDocument returns the newest file under root that was written since a command began and that a plugin shows,
// or an empty string. Folders nearer to root are searched first; hidden ones and node_modules are left out.
func (r *Registry) writtenDocument(root string, since time.Time) string {
	if r.Opens == nil {
		return ""
	}
	exts := r.Opens()
	if len(exts) == 0 {
		return ""
	}
	since = since.Add(-10 * time.Millisecond) // file times come from a coarser clock
	deadline := time.Now().Add(maxScanTime)
	var newest string
	seen := 0
	for dirs := []string{root}; len(dirs) > 0; dirs = dirs[1:] {
		entries, _ := os.ReadDir(dirs[0]) // what cannot be read is not shown
		if seen += len(entries); seen > maxScanEntries || time.Now().After(deadline) {
			break
		}
		for _, e := range entries {
			name := e.Name()
			if strings.HasPrefix(name, ".") || strings.HasPrefix(name, "~$") || name == "node_modules" {
				continue
			}
			path := filepath.Join(dirs[0], name)
			if e.IsDir() {
				dirs = append(dirs, path)
				continue
			}
			if e.Type()&fs.ModeType != 0 || !hasExtension(name, exts) {
				continue
			}
			if info, err := e.Info(); err == nil && !info.ModTime().Before(since) {
				newest, since = path, info.ModTime()
			}
		}
	}
	return newest
}
