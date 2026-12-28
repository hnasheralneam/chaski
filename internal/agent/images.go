package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"chaski/internal/store"
	"chaski/internal/tools"
)

var (
	graphicFence  = regexp.MustCompile("(?ms)^ {0,3}```(?:html?|svg)[^\n]*\n(.*?)^ {0,3}```")
	anyFence      = regexp.MustCompile("(?ms)^ {0,3}(?:```.*?^ {0,3}```|~~~.*?^ {0,3}~~~)")
	inlineCode    = regexp.MustCompile("`[^`\n]*`")
	markdownImage = regexp.MustCompile(`!\[[^\]]*\]\(\s*(?:<([^>\n]+)>|([^\s)]+))(?:\s+["'][^"'\n]*["'])?\s*\)`)
	// The paths that graphicImages.ts puts into a graphic, apart from labels.
	graphicImage = regexp.MustCompile("(?i)(alt=|title=|aria-label=)?(?:" +
		`"([^"'` + "`" + `<>\n]{1,500}?\.(?:png|jpe?g|gif|webp|svg))"|` +
		`'([^"'` + "`" + `<>\n]{1,500}?\.(?:png|jpe?g|gif|webp|svg))'|` +
		"`" + `([^"'` + "`" + `<>\n]{1,500}?\.(?:png|jpe?g|gif|webp|svg))` + "`|" +
		`\burl\(\s*([^"'()<>\s]{1,500}?\.(?:png|jpe?g|gif|webp|svg))\s*\))`)
	remote = regexp.MustCompile(`(?i)^(?:[a-z][a-z0-9+.-]*:|//|/api/|#)`)
)

// shownImages lists the local image paths that an answer shows, each once.
func shownImages(answer string) []string {
	var paths []string
	seen := map[string]bool{}
	add := func(path string) {
		path = strings.TrimPrefix(path, "file://")
		if path == "" || strings.Contains(path, "${") || seen[path] || remote.MatchString(path) {
			return
		}
		seen[path] = true
		paths = append(paths, path)
	}
	for _, block := range graphicFence.FindAllStringSubmatch(answer, -1) {
		for _, m := range graphicImage.FindAllStringSubmatch(block[1], -1) {
			if m[1] == "" {
				add(m[2] + m[3] + m[4] + m[5])
			}
		}
	}
	prose := inlineCode.ReplaceAllString(anyFence.ReplaceAllString(answer, ""), "")
	for _, m := range markdownImage.FindAllStringSubmatch(prose, -1) {
		path := m[1] + m[2]
		if plain, err := url.PathUnescape(path); err == nil {
			path = plain
		}
		add(path)
	}
	return paths
}

// brokenImages explains which images of an answer the user cannot see, one per line. It is empty when all are fine.
func (a *SessionActor) brokenImages(workspace, answer string) string {
	var lines []string
	var edited map[string]bool
	editedLoaded := false
	isEdited := func(path string) bool {
		if !editedLoaded {
			editedLoaded = true
			edited = make(map[string]bool)
			if events, err := a.mgr.store.ListEvents(context.Background(), a.sessionID); err == nil {
				for _, ev := range store.ActiveEvents(events) {
					var p struct {
						Change *tools.FileChange `json:"change"`
					}
					if ev.Kind == store.KindToolResult && json.Unmarshal(ev.Payload, &p) == nil && p.Change != nil {
						edited[p.Change.Path] = true
					}
				}
			}
		}
		return edited[path]
	}
	for _, name := range shownImages(answer) {
		path := name
		if rest, ok := strings.CutPrefix(path, "~/"); ok {
			if home, err := os.UserHomeDir(); err == nil {
				path = filepath.Join(home, rest)
			}
		}
		if !filepath.IsAbs(path) {
			path = filepath.Join(workspace, path)
		}
		path = filepath.Clean(path)
		info, err := os.Stat(path)
		switch {
		case !tools.Within(workspace, path):
			if err != nil || !isEdited(path) {
				lines = append(lines, fmt.Sprintf("- %s: outside the session's folder. Copy it into %s first.", name, workspace))
			}
		case err == nil && info.Mode().IsRegular():
		default:
			match, similar := tools.NearImage(workspace, path)
			if match != "" {
				continue // The file endpoint shows this one instead.
			}
			line := fmt.Sprintf("- %s: there is no such file.", name)
			if len(similar) > 0 {
				for i := range similar {
					similar[i], _ = filepath.Rel(workspace, similar[i])
				}
				line += " Files with that name: " + strings.Join(similar[:min(len(similar), 5)], ", ")
			}
			lines = append(lines, line)
		}
	}
	return strings.Join(lines, "\n")
}

// askForImages tells the model which images of its finished answer do not show, so that it can correct them.
func (a *SessionActor) askForImages(broken string) bool {
	return a.record(store.EventInput{
		Kind: store.KindRunResumed, Source: "system",
		Payload: map[string]any{"image_check": true, "wire_content": "[Automatic check: the user cannot see these images from your last message:\n" + broken +
			"\nFind the right files, then show only the corrected images or graphic with one short sentence. Do not repeat the rest. If an image does not exist, say so.]"},
	})
}
