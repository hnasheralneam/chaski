package compaction

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"chaski/internal/config"
	"chaski/internal/llm"
	"chaski/internal/store"
)

type Service struct {
	cfg   *config.Config
	store *store.Store
	llm   *llm.Client
}

func New(cfg *config.Config, st *store.Store, client *llm.Client) *Service {
	return &Service{cfg: cfg, store: st, llm: client}
}

func (s *Service) MaybeCompact(ctx context.Context, sess *store.Session) (bool, error) {
	_, modelCfg, err := s.cfg.ResolveModel(sess.ModelAlias)
	if err != nil {
		return false, err
	}
	limit := int(float64(modelCfg.ContextWindow) * s.cfg.Settings().Threshold)
	return s.compact(ctx, sess, limit, false, s.cfg.Settings().KeepRecentTurns)
}

func (s *Service) RepairOverflow(ctx context.Context, sess *store.Session) (bool, error) {
	return s.compact(ctx, sess, 0, true, max(1, s.cfg.Settings().KeepRecentTurns/2))
}

func (s *Service) CompactManual(ctx context.Context, sess *store.Session) (bool, error) {
	return s.compact(ctx, sess, 0, true, max(2, s.cfg.Settings().KeepRecentTurns))
}

func (s *Service) compact(ctx context.Context, sess *store.Session, tokenLimit int, force bool, keepRecent int) (bool, error) {
	events, err := s.store.ListEvents(ctx, sess.ID)
	if err != nil {
		return false, err
	}
	events = store.ActiveEvents(events)
	surface := store.BuildSurface(events)
	stats := Measure(events, surface)
	if !force && stats.TotalTokens < tokenLimit {
		return false, nil
	}

	// Stage 1: Prune oversized older tool results before invoking the LLM.
	pruned, err := PruneToolResults(ctx, s.store, sess.ID, surface, keepRecent, s.cfg.Settings().PruneMinBytes)
	if err != nil {
		return false, err
	}
	if pruned > 0 {
		events, err = s.store.ListEvents(ctx, sess.ID)
		if err != nil {
			return true, err
		}
		events = store.ActiveEvents(events)
		surface = store.BuildSurface(events)
		stats = Measure(events, surface)
		if !force && stats.TotalTokens < tokenLimit {
			return true, nil
		}
	}

	// Stage 2: Select oldest balanced span [startSeq, endSeq] leaving recent turns intact.
	spanIdx := selectBalancedFoldEnd(surface.Entries, keepRecent)
	if spanIdx < 2 {
		return pruned > 0, nil
	}

	_, modelCfg, err := s.cfg.ResolveModel(sess.ModelAlias)
	if err != nil {
		return false, err
	}

	startSeq := surface.Entries[0].EndSeq
	_, err = s.store.AppendEvent(ctx, sess.ID, store.EventInput{
		Kind:    store.KindCompactionStart,
		Source:  "system",
		Payload: map[string]any{"startSeq": startSeq, "endSeq": surface.Entries[spanIdx-1].EndSeq},
	})
	if err != nil {
		return false, err
	}
	defer func() {
		_, _ = s.store.AppendEvent(context.Background(), sess.ID, store.EventInput{
			Kind:    store.KindCompactionEnd,
			Source:  "system",
			Payload: map[string]any{"startSeq": startSeq},
		})
	}()

	resp, err := s.summarize(ctx, sess, modelCfg, surface.Entries[:spanIdx])
	for errors.Is(err, llm.ErrContextOverflow) {
		// The span alone does not fit; fold a shorter one.
		if spanIdx = balancedEnd(surface.Entries, spanIdx/2); spanIdx < 2 {
			break
		}
		resp, err = s.summarize(ctx, sess, modelCfg, surface.Entries[:spanIdx])
	}
	if err != nil {
		return false, err
	}
	endSeq := surface.Entries[spanIdx-1].EndSeq

	checkpoint := fmt.Sprintf("[Compaction checkpoint covering seq %d-%d]\n%s%s", startSeq, endSeq, resp.Content, currentTodos(events))
	_, err = s.store.AppendEvent(ctx, sess.ID, store.EventInput{
		Kind:   store.KindCompactionSum,
		Source: "system",
		Payload: map[string]any{
			"content": checkpoint,
			"surfaceOp": store.SurfaceOp{
				Op:       "replace",
				StartSeq: startSeq,
				EndSeq:   endSeq,
			},
		},
		Telemetry:  resp.Telemetry,
		SearchText: checkpoint,
	})
	if err != nil {
		return false, err
	}
	return true, nil
}

// currentTodos repeats the agent's task list word for word, so a summary cannot lose track of the work.
func currentTodos(events []store.Event) string {
	for i := len(events) - 1; i >= 0; i-- {
		if events[i].Kind != store.KindToolCall {
			continue
		}
		var call struct {
			Name      string `json:"name"`
			Arguments string `json:"arguments"`
		}
		var list struct {
			Todos []struct {
				Content string `json:"content"`
				Status  string `json:"status"`
			} `json:"todos"`
		}
		if json.Unmarshal(events[i].Payload, &call) != nil || call.Name != "todo_write" || json.Unmarshal([]byte(call.Arguments), &list) != nil {
			continue
		}
		var b strings.Builder
		open := false
		for _, t := range list.Todos {
			open = open || t.Status != "completed"
			fmt.Fprintf(&b, "\n- [%s] %s", t.Status, t.Content)
		}
		if !open {
			return ""
		}
		return "\n\nCurrent task list:" + b.String()
	}
	return ""
}

const summaryPrompt = "Summarize the conversation above into a concise, factual checkpoint that will replace it. " +
	"Preserve key decisions, facts about the user, file paths, tool findings, and open tasks. Reply with the checkpoint text only; do not call tools."

// summarize sends the span exactly as the model last saw it, so the whole span is a KV-cache hit.
func (s *Service) summarize(ctx context.Context, sess *store.Session, model config.ModelConfig, span []store.SurfaceEntry) (*llm.ChatResponse, error) {
	msgs := make([]store.WireMessage, 0, len(span)+1)
	for _, e := range span {
		msgs = append(msgs, e.Message)
	}
	resp, err := s.llm.StreamChat(ctx, llm.ChatRequest{
		Model:        model.Model,
		Effort:       sess.Effort,
		TextOnly:     model.TextOnly,
		SystemPrompt: sess.RequestHeader.SystemPrompt,
		ToolsJSON:    sess.RequestHeader.ToolsJSON,
		Messages:     append(msgs, store.WireMessage{Role: "user", Content: summaryPrompt}),
	}, nil)
	if err == nil && strings.TrimSpace(resp.Content) == "" {
		return nil, errors.New("the model returned no summary; history is unchanged")
	}
	return resp, err
}

// selectBalancedFoldEnd returns the largest prefix length <= cutoff where both prefix and suffix are tool-pair balanced.
func selectBalancedFoldEnd(entries []store.SurfaceEntry, keepRecent int) int {
	cutoff := recentTurnCutoff(entries, keepRecent)
	if cutoff <= 0 && len(entries) > 2 {
		cutoff = len(entries) / 2
	}
	return balancedEnd(entries, cutoff)
}

func balancedEnd(entries []store.SurfaceEntry, limit int) int {
	for end := limit; end >= 2; end-- {
		if ToolPairingBalanced(entries[:end]) && ToolPairingBalanced(entries[end:]) {
			return end
		}
	}
	return 0
}
