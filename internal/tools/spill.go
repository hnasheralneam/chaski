package tools

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"chaski/internal/store"
)

const (
	MaxOutputBytes = 12 * 1024
	MaxOutputLines = 300
	HeadLines      = 120
	TailLines      = 80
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
	lines := strings.Split(text, "\n")
	if len(text) <= MaxOutputBytes && len(lines) <= MaxOutputLines {
		return SpillResult{Text: text, OrigBytes: len(text)}
	}

	sum := sha256.Sum256([]byte(text))
	hexSum := hex.EncodeToString(sum[:])
	text = strings.ToValidUTF8(text, "\uFFFD")
	spillDir := filepath.Join(m.workspace, ".chaski", "spills")
	_ = os.MkdirAll(spillDir, 0o755)
	diskPath := filepath.Join(spillDir, hexSum+".txt")
	_ = os.WriteFile(diskPath, []byte(text), 0o644)
	if m.store != nil {
		_ = m.store.PutBlob(ctx, hexSum, "text/plain", int64(len(text)), diskPath)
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

	relPath := filepath.Join(".chaski", "spills", hexSum+".txt")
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
