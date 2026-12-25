package agent

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"chaski/internal/store"
)

const maxInstructions = 24 << 10

// instructionFile is one AGENTS.md or CLAUDE.md that applies to a workspace.
type instructionFile struct{ path, version, text string }

func (f instructionFile) String() string {
	return fmt.Sprintf("[Project instructions from %s, version %s]\n%s\n[End of project instructions]", f.path, f.version, f.text)
}

// projectInstructions reads AGENTS.md, or CLAUDE.md where there is none, from the workspace. With parents set it
// also reads the folders above, up to the repository root, outermost first.
func projectInstructions(workspace string, parents bool) []instructionFile {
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
	var out []instructionFile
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
				out = append(out, instructionFile{filepath.Join(dir, name), shortHash(short), short})
			}
			break
		}
	}
	return out
}

func versionsOf(files []instructionFile) map[string]string {
	out := make(map[string]string, len(files))
	for _, f := range files {
		out[f.path] = f.version
	}
	return out
}

// instructionNews tells the model what changed in the project instructions since it was last told: the text of new and
// changed files, a pointer for one that is back at a version still in the conversation, and which files are gone.
func instructionNews(files []instructionFile, surface *store.Surface) []string {
	var news []string
	for _, f := range files {
		before, known := surface.Instructions[f.path]
		switch {
		case before == f.version:
		case surface.Given[store.InstructionKey(f.path, f.version)]:
			news = append(news, fmt.Sprintf("[%s is back at version %s, given above. Follow that version and no other.]", f.path, f.version))
		case known:
			news = append(news, fmt.Sprintf("[%s changed. This version replaces the earlier ones.]\n%s", f.path, f))
		default:
			news = append(news, f.String())
		}
	}
	now := versionsOf(files)
	var gone []string
	for path := range surface.Instructions {
		if _, ok := now[path]; !ok {
			gone = append(gone, path)
		}
	}
	slices.Sort(gone)
	for _, path := range gone {
		news = append(news, fmt.Sprintf("[%s no longer exists. Its instructions no longer apply.]", path))
	}
	return news
}
