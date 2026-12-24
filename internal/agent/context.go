package agent

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"chaski/internal/store"
)

const maxInstructions = 24 << 10

func shortHash(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:8])
}

// userPayload builds a user message event. What the model needs beyond the text is put in front of it, and only
// when it is new, so earlier messages never change.
func (a *SessionActor) userPayload(sess *store.Session, msg QueuedMessage, events []store.Event, surface *store.Surface) map[string]any {
	var blocks []string
	contextHash, instructionsHash := surface.LastContextHash, surface.LastInstructionsHash

	block := a.volatileContext(sess.WorkspacePath)
	if h := shortHash(block); h != contextHash {
		blocks, contextHash = append(blocks, block), h
	}
	if text := projectInstructions(sess.WorkspacePath, sess.WorkspacePath != a.mgr.cfg.Workspace.Path); text != "" {
		if h := shortHash(text); h != instructionsHash {
			blocks, instructionsHash = append(blocks, text), h
		}
	}
	if undone := undoneSinceLastMessage(events); len(undone) > 0 {
		blocks = append(blocks, "[The user undid your changes to: "+strings.Join(undone, ", ")+"]")
	}
	for _, at := range msg.Attachments {
		if !at.IsImage() {
			blocks = append(blocks, fmt.Sprintf("[Attached file %s, saved at %s]", at.Name, at.Path))
		}
	}
	blocks = append(blocks, msg.Text)
	if msg.note != "" {
		blocks = append(blocks, msg.note)
	}
	payload := map[string]any{
		"content":           msg.Text,
		"wire_content":      strings.Join(blocks, "\n\n"),
		"context_hash":      contextHash,
		"instructions_hash": instructionsHash,
	}
	if len(msg.Attachments) > 0 {
		payload["attachments"] = msg.Attachments
	}
	return payload
}

func (a *SessionActor) volatileContext(workspace string) string {
	var pages []string
	if a.mgr.wiki != nil {
		pages, _ = a.mgr.wiki.List()
	}
	line := fmt.Sprintf("[Context: date=%s | workspace=%s | wiki_pages=%s]",
		time.Now().Format("2006-01-02 (Monday)"), workspace, strings.Join(pages, ","))
	if a.mgr.cfg.PluginContext != nil {
		if p := a.mgr.cfg.PluginContext(); p != "" {
			line += "\n" + p
		}
	}
	return line
}

// projectInstructions reads AGENTS.md, or CLAUDE.md where there is none, from the workspace. With parents set it
// also reads the folders above, up to the repository root, outermost first.
func projectInstructions(workspace string, parents bool) string {
	dirs := []string{workspace}
	if parents {
		for dir := workspace; dir != filepath.Dir(dir); dir = filepath.Dir(dir) {
			if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
				for d := workspace; d != dir; {
					d = filepath.Dir(d)
					dirs = append([]string{d}, dirs...)
				}
				break
			}
		}
	}
	var out []string
	budget := maxInstructions
	for _, dir := range dirs {
		for _, name := range []string{"AGENTS.md", "CLAUDE.md"} {
			raw, err := os.ReadFile(filepath.Join(dir, name))
			if err != nil {
				continue
			}
			text := strings.TrimSpace(string(raw))
			if text != "" && budget > 0 {
				short := store.Truncate(text, budget)
				if len(short) < len(text) {
					short += "\n… (shortened; read the file for the rest)"
				}
				budget -= len(short)
				out = append(out, fmt.Sprintf("[Project instructions from %s]\n%s\n[End of project instructions]", filepath.Join(dir, name), short))
			}
			break
		}
	}
	return strings.Join(out, "\n\n")
}

func undoneSinceLastMessage(events []store.Event) []string {
	var paths []string
	for _, ev := range events {
		switch ev.Kind {
		case store.KindUserMessage, store.KindRunResumed:
			paths = nil
		case store.KindFileUndo:
			var p struct {
				Path string `json:"path"`
			}
			if json.Unmarshal(ev.Payload, &p) == nil {
				paths = append(paths, p.Path)
			}
		}
	}
	return paths
}
