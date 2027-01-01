package agent

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"chaski/internal/compaction"
	"chaski/internal/store"
)

func shortHash(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:8])
}

// userPayload builds a user message event. What the model needs beyond the text is put in front of it, and only
// when it is new, so earlier messages never change.
func (a *SessionActor) userPayload(sess *store.Session, msg QueuedMessage, events []store.Event, surface *store.Surface) map[string]any {
	var blocks []string
	contextHash := surface.LastContextHash

	block := a.volatileContext(sess)
	if h := shortHash(block); h != contextHash {
		blocks, contextHash = append(blocks, block), h
	}
	files := a.instructions(sess)
	blocks = append(blocks, instructionNews(files, surface)...)
	if undone := pathsSinceLastMessage(events, store.KindFileUndo); len(undone) > 0 {
		blocks = append(blocks, "[The user undid your changes to: "+strings.Join(undone, ", ")+"]")
	}
	if edited := pathsSinceLastMessage(events, store.KindFileEdit); len(edited) > 0 {
		blocks = append(blocks, "[The user edited: "+strings.Join(edited, ", ")+"]")
	}
	for _, at := range msg.Attachments {
		if at.Path == "" {
			continue
		}
		kind := "file"
		if at.IsImage() {
			kind = "image"
		}
		blocks = append(blocks, fmt.Sprintf("[Attached %s %s, saved at %s]", kind, at.Name, at.Path))
	}
	blocks = append(blocks, msg.Text)
	if msg.note != "" {
		blocks = append(blocks, msg.note)
	}
	payload := map[string]any{
		"content":      msg.Text,
		"wire_content": strings.Join(blocks, "\n\n"),
		"context_hash": contextHash,
	}
	if len(files) > 0 || len(surface.Instructions) > 0 {
		payload["instructions"] = versionsOf(files)
	}
	if msg.note != "" {
		payload["note"] = msg.note
	}
	if len(msg.Attachments) > 0 {
		payload["attachments"] = msg.Attachments
	}
	return payload
}

func (a *SessionActor) instructions(sess *store.Session) []instructionFile {
	if sess.ParentID != nil {
		return nil // a subagent works for the agent that started it, not for the user
	}
	return aboutUser(a.mgr.wiki)
}

// aboutSession is the context a compaction puts next to its summary, since it replaces the messages that held it.
func (a *SessionActor) aboutSession(sess *store.Session) func() compaction.Context {
	return func() compaction.Context {
		block, files := a.volatileContext(sess), a.instructions(sess)
		parts := []string{block}
		for _, f := range files {
			parts = append(parts, f.String())
		}
		return compaction.Context{Text: strings.Join(parts, "\n\n"), Hash: shortHash(block), Instructions: versionsOf(files)}
	}
}

func (a *SessionActor) volatileContext(sess *store.Session) string {
	var pages []string
	if a.mgr.wiki != nil {
		pages, _ = a.mgr.wiki.List()
	}
	line := fmt.Sprintf("[Context: date=%s | workspace=%s | wiki_pages=%s]",
		time.Now().Format("2006-01-02 (Monday)"), sess.WorkspacePath, strings.Join(pages, ","))
	if sess.Approval == store.ApprovalPlan {
		line += "\n[Mode: plan (read-only) — Explore with read, search, browser, and question tools. File writes, edits, and command execution are disabled. End your turn with a clear, actionable plan for the user to review before switching to execution mode.]"
	}
	if len(sess.LocalFolders) > 0 {
		line += "\n[Folders open on the user's computer:"
		for _, f := range sess.LocalFolders {
			status := "offline"
			if a.mgr.tools != nil && a.mgr.Computers().FindByClientID(f.ClientID) != nil {
				status = "connected"
			}
			line += fmt.Sprintf("\n- %q: %s (%s)", f.ComputerName, f.Path, status)
		}
		line += "\nPass these full folder paths (or paths inside them) to read, glob, and grep to inspect files on the user's computer.]"
	}
	if a.mgr.tools != nil {
		for _, computer := range a.mgr.Computers().List(rootOf(sess).String()) {
			if computer.Machine != "" {
				line += fmt.Sprintf("\n[Desktop %q available via execute with machine=%q. Use PowerShell on Windows and bash on Linux/macOS. Relative paths start at home. Omit machine for the instance.]", computer.Name, computer.Machine)
			}
		}
	}
	if c := a.mgr.cfg.CredentialContext(); c != "" {
		line += "\n" + c
	}
	if a.mgr.cfg.TeamContext != nil {
		if t := a.mgr.cfg.TeamContext(); t != "" {
			line += "\n" + t
		}
	}
	if a.mgr.cfg.PluginContext != nil && a.mgr.cfg.PluginInfo == nil {
		if p := a.mgr.cfg.PluginContext(); p != "" {
			line += "\n" + p
		}
	}
	return line
}

// pathsSinceLastMessage lists the files that events of a kind name since the agent was last told, each once.
func pathsSinceLastMessage(events []store.Event, kind string) []string {
	var paths []string
	for _, ev := range events {
		switch ev.Kind {
		case store.KindUserMessage, store.KindRunResumed:
			paths = nil
		case kind:
			var p struct {
				Path string `json:"path"`
			}
			if json.Unmarshal(ev.Payload, &p) == nil && !slices.Contains(paths, p.Path) {
				paths = append(paths, p.Path)
			}
		}
	}
	return paths
}
