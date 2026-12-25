package compaction

import (
	"context"
	"fmt"

	"chaski/internal/store"

	"github.com/google/uuid"
)

// prune is one tool result that keeps only its beginning and end.
type prune struct {
	entry       store.SurfaceEntry
	replacement string
	saved       int // bytes, with images at what they cost
}

// planPrunes shortens the tool results over minBytes. The cut says where to read the rest, which stays in the log.
func planPrunes(entries []store.SurfaceEntry, minBytes int, readable bool) (plan []prune, saved int) {
	for _, e := range entries {
		if e.Kind != store.KindToolResult || len(e.Message.Content) <= minBytes && len(e.Message.Images) == 0 {
			continue
		}
		short := cutResult(e, minBytes, readable)
		p := prune{entry: e, replacement: short, saved: len(e.Message.Content) - len(short) + len(e.Message.Images)*imageTokens*4}
		if p.saved < 100 {
			continue // already short
		}
		plan = append(plan, p)
		saved += p.saved
	}
	return plan, saved
}

// cutResult keeps the start and the end of a tool result, which usually say the most.
func cutResult(e store.SurfaceEntry, limit int, readable bool) string {
	where := ""
	if readable {
		where = fmt.Sprintf("; session_read with session_id \"current\", start_seq %d and end_seq %d shows all of it", e.Seq, e.Seq)
	}
	out := store.CutMiddle(e.Message.Content, limit/2, limit/8,
		fmt.Sprintf("[… shortened from %.1f KB%s …]", float64(len(e.Message.Content))/1024, where))
	if n := len(e.Message.Images); n > 0 {
		out += fmt.Sprintf("\n[%d image(s) removed]", n)
	}
	return out
}

func applyPrunes(ctx context.Context, st *store.Store, session uuid.UUID, plan []prune) error {
	for _, p := range plan {
		if _, err := st.AppendEvent(ctx, session, store.EventInput{
			Kind:   store.KindCompactionPrune,
			Source: "system",
			Payload: map[string]any{
				"target_seq":  p.entry.Seq,
				"tool_name":   p.entry.Message.Name,
				"replacement": p.replacement,
				"saved_bytes": p.saved,
			},
		}); err != nil {
			return err
		}
	}
	return nil
}
