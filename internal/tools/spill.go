package tools

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"chaski/internal/store"
)

const (
	MaxOutputBytes     = 12 * 1024
	MaxOutputLines     = 300
	HeadLines          = 120
	TailLines          = 80
	maxSpillFiles      = 100
	maxSpillTotalBytes = 100 << 20
	maxSpillAge        = 7 * 24 * time.Hour
)

type SpillResult struct {
	Text      string
	Spilled   bool
	SpillPath string
	SHA256    string
	OrigBytes int
}

type SpillManager struct {
	workspace string
	store     *store.Store
}

func NewSpillManager(workspace string, st *store.Store) *SpillManager {
	return &SpillManager{workspace: workspace, store: st}
}

// Cap returns text verbatim if within limits, or spills full output to disk with head+tail preserved.
func (m *SpillManager) Cap(ctx context.Context, text string) SpillResult {
	return m.CapFor(ctx, m.workspace, text)
}

// CapFor is Cap for a session that works in dir, which its tools resolve relative paths against.
func (m *SpillManager) CapFor(ctx context.Context, dir, text string) SpillResult {
	text = strings.ToValidUTF8(text, "\uFFFD")
	lines := strings.Split(text, "\n")
	if len(text) <= MaxOutputBytes && len(lines) <= MaxOutputLines {
		return SpillResult{Text: text, OrigBytes: len(text)}
	}

	sum := sha256.Sum256([]byte(text))
	hexSum := hex.EncodeToString(sum[:])
	spillDir := filepath.Join(m.workspace, ".chaski", "spills")
	diskPath := filepath.Join(spillDir, hexSum+".txt")
	spilledToDisk := os.MkdirAll(spillDir, 0o755) == nil && os.WriteFile(diskPath, []byte(text), 0o644) == nil
	if spilledToDisk {
		pruneSpills(spillDir, diskPath)
		if m.store != nil {
			_ = m.store.PutBlob(ctx, hexSum, "text/plain", int64(len(text)), diskPath)
		}
	}

	head, tail := text, text
	if len(lines) > HeadLines+TailLines {
		head = strings.Join(lines[:HeadLines], "\n")
		tail = strings.Join(lines[len(lines)-TailLines:], "\n")
	}
	const budget = MaxOutputBytes - 512 // room for the marker line
	head = store.Truncate(head, budget*3/5)
	if cut := len(tail) - budget*2/5; cut > 0 {
		for cut < len(tail) && !utf8.RuneStart(tail[cut]) {
			cut++
		}
		tail = tail[cut:]
	}

	if !spilledToDisk {
		capped := fmt.Sprintf("%s\n\n... [shortened from %d bytes / %d lines; spill file could not be written] ...\n\n%s",
			head, len(text), len(lines), tail)
		return SpillResult{
			Text:      capped,
			OrigBytes: len(text),
		}
	}

	relPath := filepath.Join(".chaski", "spills", hexSum+".txt")
	if dir != "" && filepath.Clean(dir) != filepath.Clean(m.workspace) {
		if abs, err := filepath.Abs(diskPath); err == nil {
			relPath = abs
		}
	}
	capped := fmt.Sprintf("%s\n\n... [shortened from %d bytes / %d lines; full output spilled to %s (sha256: %s) — paginate with read] ...\n\n%s",
		head, len(text), len(lines), relPath, hexSum[:12], tail)
	return SpillResult{
		Text:      capped,
		Spilled:   true,
		SpillPath: relPath,
		SHA256:    hexSum,
		OrigBytes: len(text),
	}
}

func pruneSpills(dir, keepPath string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	type spillFile struct {
		path    string
		size    int64
		modTime time.Time
	}
	keepBase := filepath.Base(keepPath)
	cutoff := time.Now().Add(-maxSpillAge)
	var files []spillFile
	var totalBytes int64
	for _, entry := range entries {
		if entry.IsDir() || entry.Name() == keepBase || !strings.HasSuffix(entry.Name(), ".txt") {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		fullPath := filepath.Join(dir, entry.Name())
		if info.ModTime().Before(cutoff) {
			_ = os.Remove(fullPath)
			continue
		}
		files = append(files, spillFile{path: fullPath, size: info.Size(), modTime: info.ModTime()})
		totalBytes += info.Size()
	}
	if len(files) < maxSpillFiles && totalBytes <= maxSpillTotalBytes {
		return
	}
	sort.Slice(files, func(i, j int) bool {
		return files[i].modTime.Before(files[j].modTime)
	})
	for len(files) >= maxSpillFiles || totalBytes > maxSpillTotalBytes {
		if len(files) == 0 {
			break
		}
		victim := files[0]
		files = files[1:]
		totalBytes -= victim.size
		_ = os.Remove(victim.path)
	}
}
