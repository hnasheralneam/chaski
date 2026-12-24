package compaction

import (
	"context"
	"fmt"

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
	limit := int(float64(modelCfg.ContextWindow) * s.cfg.Compaction.Threshold)
	return s.compact(ctx, sess, limit, false, s.cfg.Compaction.KeepRecentTurns)
}

func (s *Service) RepairOverflow(ctx context.Context, sess *store.Session) (bool, error) {
	return s.compact(ctx, sess, 0, true, max(1, s.cfg.Compaction.KeepRecentTurns/2))
}

func (s *Service) CompactManual(ctx context.Context, sess *store.Session) (bool, error) {
	return s.compact(ctx, sess, 0, true, max(2, s.cfg.Compaction.KeepRecentTurns))
}

func (s *Service) compact(ctx context.Context, sess *store.Session, tokenLimit int, force bool, keepRecent int) (bool, error) {
	events, err := s.store.ListEvents(ctx, sess.ID)
	if err != nil {
		return false, err
	}
	surface := store.BuildSurface(events)
	stats := Measure(events, surface)
	if !force && stats.TotalTokens < tokenLimit {
		return false, nil
	}

	// Stage 1: Prune oversized older tool results before invoking the LLM.
	pruned, err := PruneToolResults(ctx, s.store, sess.ID, surface, keepRecent, s.cfg.Compaction.PruneMinBytes)
	if err != nil {
		return false, err
	}
	if pruned > 0 {
		events, err = s.store.ListEvents(ctx, sess.ID)
		if err != nil {
			return true, err
		}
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

	foldSlice := surface.Entries[:spanIdx]
	startSeq := foldSlice[0].Seq
	endSeq := foldSlice[len(foldSlice)-1].EndSeq

	_, err = s.store.AppendEvent(ctx, sess.ID, store.EventInput{
		Kind:    store.KindCompactionStart,
		Source:  "system",
		Payload: map[string]any{"startSeq": startSeq, "endSeq": endSeq},
	})
	if err != nil {
		return false, err
	}
	defer func() {
		_, _ = s.store.AppendEvent(context.Background(), sess.ID, store.EventInput{
			Kind:    store.KindCompactionEnd,
			Source:  "system",
			Payload: map[string]any{"startSeq": startSeq, "endSeq": endSeq},
		})
	}()

	_, modelCfg, err := s.cfg.ResolveModel(sess.ModelAlias)
	if err != nil {
		return false, err
	}

	// Reuse the session's frozen request_header to stay aligned with the KV-cache prefix.
	summaryPrompt := "Summarize the preceding conversation span into a concise, factual checkpoint preserving key decisions, file paths, tool findings, and open tasks:\n\n" + formatSpanForSummary(foldSlice)
	resp, err := s.llm.StreamChat(ctx, llm.ChatRequest{
		Model:        modelCfg.Model,
		SystemPrompt: sess.RequestHeader.SystemPrompt,
		ToolsJSON:    sess.RequestHeader.ToolsJSON,
		Messages:     []store.WireMessage{{Role: "user", Content: summaryPrompt}},
	}, nil)
	if err != nil {
		return false, err
	}

	checkpoint := fmt.Sprintf("[Compaction checkpoint covering seq %d-%d]\n%s", startSeq, endSeq, resp.Content)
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

// selectBalancedFoldEnd returns the largest prefix length <= cutoff where both prefix and suffix are tool-pair balanced.
func selectBalancedFoldEnd(entries []store.SurfaceEntry, keepRecent int) int {
	cutoff := recentTurnCutoff(entries, keepRecent)
	if cutoff <= 0 && len(entries) > 2 {
		cutoff = len(entries) / 2
	}
	for end := cutoff; end >= 2; end-- {
		if ToolPairingBalanced(entries[:end]) && ToolPairingBalanced(entries[end:]) {
			return end
		}
	}
	return 0
}
