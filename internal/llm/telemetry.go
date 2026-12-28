package llm

import (
	"encoding/json"
	"time"
)

type localTimings struct {
	PromptPerSecond    float64 `json:"prompt_per_second"`
	PredictedPerSecond float64 `json:"predicted_per_second"`
	CacheN             int     `json:"cache_n"`
}

func finalizeTelemetry(tel *Telemetry, tStart, tHeaders, firstToken, firstReasoning, firstContent, lastToken, tEnd time.Time) {
	totalDur := tEnd.Sub(tStart)
	tel.TotalMs = totalDur.Milliseconds()
	if !tHeaders.IsZero() && !tHeaders.Before(tStart) {
		tel.HeadersMs = tHeaders.Sub(tStart).Milliseconds()
	}
	if !firstReasoning.IsZero() && !firstReasoning.Before(tStart) {
		tel.TTFTReasoningMs = firstReasoning.Sub(tStart).Milliseconds()
	}
	if !firstContent.IsZero() && !firstContent.Before(tStart) {
		tel.TTFTContentMs = firstContent.Sub(tStart).Milliseconds()
	}

	var ttftDur, decodeDur time.Duration
	if firstToken.IsZero() {
		ttftDur = totalDur
		tel.TTFTMs = tel.TotalMs
	} else {
		ttftDur = firstToken.Sub(tStart)
		tel.TTFTMs = ttftDur.Milliseconds()
		if !lastToken.IsZero() && lastToken.After(firstToken) {
			decodeDur = lastToken.Sub(firstToken)
			tel.DecodeMs = decodeDur.Milliseconds()
		}
	}

	var lt localTimings
	if len(tel.RawTimings) > 0 {
		_ = json.Unmarshal(tel.RawTimings, &lt)
	}
	if tel.CachedTokens == 0 && lt.CacheN > 0 {
		tel.CachedTokens = lt.CacheN
	}
	if lt.PromptPerSecond > 0 {
		tel.PrefillTPS = lt.PromptPerSecond
	} else if ttftDur > 0 && tel.PromptTokens > 0 {
		uncached := tel.PromptTokens - tel.CachedTokens
		if uncached < 0 {
			uncached = tel.PromptTokens
		}
		if uncached > 0 {
			tel.PrefillTPS = float64(uncached) / ttftDur.Seconds()
		}
	}
	if lt.PredictedPerSecond > 0 {
		tel.DecodeTPS = lt.PredictedPerSecond
	} else if decodeDur >= 50*time.Millisecond && tel.CompletionTokens > 1 {
		tel.DecodeTPS = float64(tel.CompletionTokens-1) / decodeDur.Seconds()
	}
}
