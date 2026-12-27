package agent

import (
	"context"
	"fmt"
	"strings"
	"time"

	"chaski/internal/llm"
	"chaski/internal/store"
)

const maxTitleBytes = 80

// generateTitle names an untitled session in the background. If the model fails, the first message stands in,
// so the session list never fills with identical "New Session" rows. When waitFor is non-nil and the title would use
// the same endpoint and model as the active turn, it waits until waitFor closes so it does not compete for prefill.
func (a *SessionActor) generateTitle(sess *store.Session, userMsg, assistantMsg string, waitFor <-chan struct{}) {
	if sess.Title != store.DefaultTitle {
		return
	}
	go func() {
		if waitFor != nil && a.titleSharesModel(sess) {
			<-waitFor
		}
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		title := a.askForTitle(ctx, userMsg, assistantMsg)
		if title == "" {
			title = cleanTitle(userMsg)
		}
		if title != "" {
			_ = a.mgr.store.SetGeneratedTitle(context.Background(), sess.ID, title)
		}
	}()
}

func (a *SessionActor) titleSharesModel(sess *store.Session) bool {
	_, active, err := a.mgr.cfg.SessionModel(sess.ModelAlias)
	if err != nil {
		return false
	}
	_, titleModel, err := a.mgr.cfg.ResolveModel("fast")
	if err != nil {
		_, titleModel, err = a.mgr.cfg.ResolveModel("")
		if err != nil {
			return false
		}
	}
	return titleModel.Endpoint == active.Endpoint && titleModel.Model == active.Model
}

func (a *SessionActor) askForTitle(ctx context.Context, userMsg, assistantMsg string) string {
	_, model, err := a.mgr.cfg.ResolveModel("fast")
	if err != nil {
		_, model, err = a.mgr.cfg.ResolveModel("")
		if err != nil {
			return ""
		}
	}
	prompt := "Generate a crisp 3-6 word title (plain text, no quotes) for this conversation.\nUser: " + store.Truncate(userMsg, 300)
	if assistantMsg != "" {
		prompt += "\nAssistant: " + store.Truncate(assistantMsg, 300)
	}
	resp, err := a.mgr.llm.StreamChat(ctx, llm.ChatRequest{
		Endpoint: model.Endpoint,
		Model:    model.Model,
		Messages: []store.WireMessage{{Role: "user", Content: prompt}},
	}, nil)
	if err != nil {
		return ""
	}
	return cleanTitle(resp.Content)
}

// cleanTitle keeps the first non-empty line, without surrounding markup, at a displayable length.
func cleanTitle(s string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(s), "\n")
	line = strings.TrimSpace(strings.Trim(strings.TrimSpace(line), "\"'*#`"))
	if len(line) <= maxTitleBytes {
		return line
	}
	return fmt.Sprintf("%s…", strings.TrimSpace(store.Truncate(line, maxTitleBytes-3)))
}
