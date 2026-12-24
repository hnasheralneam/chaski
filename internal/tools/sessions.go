package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"chaski/internal/store"

	"github.com/google/uuid"
)

type sessionSearchArgs struct {
	Query     string `json:"query"`
	SessionID string `json:"session_id"`
	Since     string `json:"since"`
	Limit     int    `json:"limit"`
}

func (r *Registry) runSessionSearch(ctx context.Context, ec ExecContext, a sessionSearchArgs) (Output, error) {
	opts := store.SearchOptions{Limit: a.Limit, ExcludeSession: &ec.SessionID}
	if a.SessionID != "" {
		id, err := uuid.Parse(a.SessionID)
		if err != nil {
			return Output{}, err
		}
		opts.SessionID, opts.ExcludeSession = &id, nil
	}
	if a.Since != "" {
		t, err := time.Parse(time.RFC3339, a.Since)
		if err != nil {
			return Output{}, err
		}
		opts.Since = &t
	}
	hits, err := r.store.SearchSessions(ctx, a.Query, opts)
	if err != nil {
		return Output{}, err
	}
	if len(hits) == 0 {
		return Output{Text: "(no matches in other sessions)"}, nil
	}
	plain := strings.NewReplacer("<b>", "", "</b>", "", "\n", " ")
	var b strings.Builder
	for _, h := range hits {
		fmt.Fprintf(&b, "%s | session_id=%s seq=%d | %s | %q\n  %s\n",
			h.CreatedAt.Local().Format("2006-01-02 15:04"), h.SessionID, h.Seq, h.Kind, h.Title, plain.Replace(h.Snippet))
	}
	return Output{Text: b.String()}, nil
}

type sessionReadArgs struct {
	SessionID string `json:"session_id"`
	StartSeq  int64  `json:"start_seq"`
	EndSeq    int64  `json:"end_seq"`
}

// runSessionRead renders events as a transcript; raw JSON would spend most of its tokens on bookkeeping.
func (r *Registry) runSessionRead(ctx context.Context, _ ExecContext, a sessionReadArgs) (Output, error) {
	id, err := uuid.Parse(a.SessionID)
	if err != nil {
		return Output{}, err
	}
	events, err := r.store.ReadEventsRange(ctx, id, a.StartSeq, a.EndSeq)
	if err != nil {
		return Output{}, err
	}
	var b strings.Builder
	for _, ev := range events {
		var p struct {
			Name           string `json:"name"`
			Arguments      string `json:"arguments"`
			Content        string `json:"content"`
			PartialContent string `json:"partial_content"`
			Message        string `json:"message"`
			Status         string `json:"status"`
			Detail         string `json:"detail"`
		}
		_ = json.Unmarshal(ev.Payload, &p)
		text := strings.TrimSpace(strings.Join([]string{p.Arguments, p.Content, p.PartialContent, p.Message, p.Status, p.Detail}, " "))
		if text == "" {
			continue
		}
		fmt.Fprintf(&b, "#%d %s %s %s\n", ev.Seq, ev.CreatedAt.Local().Format("15:04:05"), strings.TrimSpace(ev.Kind+" "+p.Name), text)
	}
	if b.Len() == 0 {
		return Output{Text: "(no events in that range)"}, nil
	}
	return Output{Text: b.String()}, nil
}
