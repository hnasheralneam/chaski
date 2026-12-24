package api

import (
	"encoding/json"
	"fmt"
	"mime"
	"net/http"
	"regexp"
	"strings"

	"chaski/internal/store"
)

var unsafeFilename = regexp.MustCompile(`[^\p{L}\p{N}._-]+`)

// handleExport downloads a session as Markdown to read, or as JSON with every event when ?format=json.
func (s *Server) handleExport(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	sess, err := s.store.GetSession(r.Context(), id)
	if err != nil {
		writeStoreErr(w, err)
		return
	}
	events, err := s.store.ListEvents(r.Context(), id)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	name := strings.Trim(unsafeFilename.ReplaceAllString(sess.Title, "-"), "-.")
	if name == "" {
		name = "session"
	}
	ext := ".md"
	if r.URL.Query().Get("format") == "json" {
		ext = ".json"
	}
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name + ext}))
	if ext == ".json" {
		writeJSON(w, http.StatusOK, map[string]any{"session": sess, "events": events})
		return
	}
	w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
	_, _ = w.Write([]byte(transcript(sess, store.ActiveEvents(events))))
}

func transcript(sess *store.Session, events []store.Event) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n\n%s, model %s, folder `%s`\n", sess.Title, sess.CreatedAt.Local().Format("2006-01-02 15:04"), sess.ModelAlias, sess.WorkspacePath)
	for _, ev := range events {
		var p struct {
			Name        string             `json:"name"`
			Arguments   string             `json:"arguments"`
			Content     string             `json:"content"`
			Message     string             `json:"message"`
			Partial     string             `json:"partial_content"`
			Attachments []store.Attachment `json:"attachments"`
		}
		_ = json.Unmarshal(ev.Payload, &p)
		switch ev.Kind {
		case store.KindUserMessage:
			fmt.Fprintf(&b, "\n## User\n\n%s\n", p.Content)
			for _, a := range p.Attachments {
				fmt.Fprintf(&b, "\n*Attached: %s*\n", a.Name)
			}
		case store.KindAssistantMessage:
			if p.Content != "" {
				fmt.Fprintf(&b, "\n## Chaski\n\n%s\n", p.Content)
			}
		case store.KindRunInterrupted:
			fmt.Fprintf(&b, "\n%s\n\n*Stopped here.*\n", p.Partial)
		case store.KindRunResumed:
			b.WriteString("\n*Continued.*\n")
		case store.KindToolCall:
			fmt.Fprintf(&b, "\n**%s**\n\n%s\n", p.Name, fence(p.Arguments))
		case store.KindToolResult:
			fmt.Fprintf(&b, "\n%s\n", fence(p.Content))
		case store.KindSystemNotice:
			fmt.Fprintf(&b, "\n*%s*\n", p.Message)
		case store.KindCompactionSum:
			b.WriteString("\n*Earlier messages were summarized for the model here.*\n")
		}
	}
	return b.String()
}

// fence wraps text in a code block that the text itself cannot close.
func fence(text string) string {
	marks := "```"
	for strings.Contains(text, marks) {
		marks += "`"
	}
	return marks + "\n" + strings.TrimRight(text, "\n") + "\n" + marks
}
