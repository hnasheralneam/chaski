package agent

import (
	"fmt"
	"slices"
	"strings"

	"chaski/internal/store"
	"chaski/internal/wiki"
)

const (
	// maxAboutUser keeps the page about the user from crowding out the work; it goes into every session.
	maxAboutUser = 4 << 10

	userPage     = "user"
	userPagePath = "wiki/" + userPage + ".md"
)

// instructionFile is the wiki page about the user, as the model was last told it.
type instructionFile struct{ path, version, text string }

func (f instructionFile) String() string {
	return fmt.Sprintf("[What you know about the user, from the wiki page %s, version %s. Follow the preferences that apply to the request, without mentioning them. "+
		"What the user says in this conversation comes first.]\n%s\n[End of the page %s]", userPage, f.version, f.text, userPage)
}

// aboutUser is the wiki page with the user's lasting preferences. Told only its name, models rarely open it.
func aboutUser(w *wiki.Manager) []instructionFile {
	if w == nil {
		return nil
	}
	text, err := w.Read(userPage)
	if text = strings.TrimSpace(text); err != nil || text == "" {
		return nil
	}
	if short := store.Truncate(text, maxAboutUser); len(short) < len(text) {
		text = short + "\n… (shortened; wiki_read shows the rest)"
	}
	return []instructionFile{{userPagePath, shortHash(text), text}}
}

func versionsOf(files []instructionFile) map[string]string {
	out := make(map[string]string, len(files))
	for _, f := range files {
		out[f.path] = f.version
	}
	return out
}

// instructionNews tells the model what changed in the user page since it was last told: the text when it is new or
// changed, a pointer for a version still in the conversation, and when the page is gone.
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
