package compaction

import (
	"encoding/json"

	"chaski/internal/config"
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

// Measure computes totalTokens, anchored to the usage the gateway last reported plus an estimate of what was added
// since, and an estimate of the surface alone. header is the size of what every request carries besides the messages.
func Measure(events []store.Event, surface *store.Surface, header int) TokenStats {
	var stats TokenStats
	var anchorSeq int64
	var anchorTokens int

	type pruneRec struct {
		eventSeq  int64
		targetSeq int64
		saved     int
	}
	var prunes []pruneRec
	for _, ev := range store.ActiveEvents(events) {
		switch ev.Kind {
		case store.KindCompactionPrune:
			var p struct {
				TargetSeq  int64 `json:"target_seq"`
				SavedBytes int   `json:"saved_bytes"`
			}
			if json.Unmarshal(ev.Payload, &p) == nil && p.SavedBytes > 0 {
				prunes = append(prunes, pruneRec{eventSeq: ev.Seq, targetSeq: p.TargetSeq, saved: p.SavedBytes})
			}
		case store.KindCompactionSum:
			// Earlier usage measured the history this one replaced, and so does its own.
			anchorSeq, anchorTokens, prunes = 0, 0, nil
		}
		if len(ev.Telemetry) == 0 {
			continue
		}
		var tel llm.Telemetry
		if err := json.Unmarshal(ev.Telemetry, &tel); err != nil || tel.PromptTokens <= 0 {
			continue
		}
		stats.CumulativePrompt += tel.PromptTokens
		stats.CumulativeCached += tel.CachedTokens
		stats.PromptTokens = tel.PromptTokens
		stats.CachedTokens = tel.CachedTokens
		if ev.Kind != store.KindCompactionSum {
			anchorSeq, anchorTokens = ev.Seq, tel.PromptTokens+tel.CompletionTokens
		}
	}
	saved := 0
	for _, p := range prunes {
		// Only prunes made after the anchor and targeting entries before/at the anchor reduce anchorTokens.
		if p.eventSeq > anchorSeq && (p.targetSeq == 0 || p.targetSeq <= anchorSeq) {
			saved += p.saved
		}
	}
	if stats.CumulativePrompt > 0 {
		stats.CacheHitPct = float64(stats.CumulativeCached) * 100.0 / float64(stats.CumulativePrompt)
	}

	added := 0
	for _, e := range surface.Entries {
		n := estimateMessageTokens(e.Message)
		stats.SurfaceTokens += n
		if e.Seq > anchorSeq {
			added += n
		}
	}
	stats.TotalTokens = stats.SurfaceTokens + header
	if anchorTokens > 0 {
		stats.TotalTokens = max(anchorTokens+added-saved/4, stats.SurfaceTokens+header)
	}
	return stats
}

// HeaderTokens estimates the prompt and the tools of a session.
func HeaderTokens(h *config.RequestHeader) int {
	if h == nil {
		return 0
	}
	return (len(h.SystemPrompt) + len(h.ToolsJSON)) / 4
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

func estimateEntries(entries []store.SurfaceEntry) (n int) {
	for _, e := range entries {
		n += estimateMessageTokens(e.Message)
	}
	return n
}
