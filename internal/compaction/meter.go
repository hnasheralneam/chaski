package compaction

import (
	"encoding/json"

	"chaski/internal/llm"
	"chaski/internal/store"
)

type TokenStats struct {
	TotalTokens      int     `json:"total_tokens"`
	SurfaceTokens    int     `json:"surface_tokens"`
	PromptTokens     int     `json:"prompt_tokens"`
	CachedTokens     int     `json:"cached_tokens"`
	CumulativePrompt int     `json:"cumulative_prompt_tokens"`
	CumulativeCached int     `json:"cumulative_cached_tokens"`
	CacheHitPct      float64 `json:"cache_hit_pct"`
}

// Measure computes replay-aware totalTokens (anchored to latest LiteLLM usage plus signed deltas)
// and heuristic surfaceTokens across the derived surface.
func Measure(events []store.Event, surface *store.Surface) TokenStats {
	var stats TokenStats
	var anchorSeq int64
	var anchorTokens int

	events = store.ActiveEvents(events)
	for _, ev := range events {
		if len(ev.Telemetry) == 0 {
			continue
		}
		var tel llm.Telemetry
		if err := json.Unmarshal(ev.Telemetry, &tel); err != nil {
			continue
		}
		if tel.PromptTokens > 0 {
			stats.CumulativePrompt += tel.PromptTokens
			stats.CumulativeCached += tel.CachedTokens
			stats.PromptTokens = tel.PromptTokens
			stats.CachedTokens = tel.CachedTokens
			if ev.Kind == store.KindCompactionSum {
				// Its usage measures the history it replaced, not what remains.
				anchorSeq, anchorTokens = 0, 0
				continue
			}
			anchorSeq = ev.Seq
			anchorTokens = tel.PromptTokens + tel.CompletionTokens
		}
	}
	if stats.CumulativePrompt > 0 {
		stats.CacheHitPct = float64(stats.CumulativeCached) * 100.0 / float64(stats.CumulativePrompt)
	}

	surfaceTokens := 0
	for _, e := range surface.Entries {
		surfaceTokens += estimateMessageTokens(e.Message)
	}
	stats.SurfaceTokens = surfaceTokens

	if anchorTokens == 0 {
		stats.TotalTokens = surfaceTokens
		return stats
	}

	// Apply signed heuristic deltas for events appended after the last usage anchor.
	delta := 0
	prunedBytes := 0
	for _, ev := range events {
		if ev.Seq <= anchorSeq {
			continue
		}
		switch ev.Kind {
		case store.KindUserMessage, store.KindAssistantMessage, store.KindToolResult:
			delta += len(ev.Payload) / 4
		case store.KindCompactionPrune:
			var p struct {
				SavedBytes int `json:"saved_bytes"`
			}
			if json.Unmarshal(ev.Payload, &p) == nil && p.SavedBytes > 0 {
				prunedBytes += p.SavedBytes
			}
		case store.KindCompactionSum:
			// Fold replaces an older span; re-anchor conservatively to surfaceTokens.
			stats.TotalTokens = surfaceTokens
			return stats
		}
	}

	total := anchorTokens + delta - (prunedBytes / 4)
	if total < surfaceTokens {
		total = surfaceTokens
	}
	stats.TotalTokens = total
	return stats
}

// imageTokens is a typical cost of one image at the size Chaski sends.
const imageTokens = 1500

func estimateMessageTokens(m store.WireMessage) int {
	n := len(m.Content) + len(m.Role) + len(m.Name) + 12
	for _, tc := range m.ToolCalls {
		n += len(tc.Function.Name) + len(tc.Function.Arguments) + 16
	}
	return max(1, n/4+len(m.Images)*imageTokens)
}
