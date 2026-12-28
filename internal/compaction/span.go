package compaction

import "chaski/internal/store"

// answeredEnd returns how many of the oldest entries a checkpoint can replace: everything the model has answered.
// Messages it has not answered stay, and so do tool results it has not read yet, with their calls, unless all is set.
func answeredEnd(entries []store.SurfaceEntry, all bool) int {
	unread := len(entries)
	if !all {
		unread = unreadStep(entries)
	}
	for end := unread; end > 0; end-- {
		last := entries[end-1]
		// What comes before an unread step was answered by it, whoever wrote it.
		answered := last.Message.Role != "user" || end == unread && unread < len(entries) && last.Kind != store.KindCompactionSum
		if answered && ToolPairingBalanced(entries[:end]) && ToolPairingBalanced(entries[end:]) {
			return end
		}
	}
	return 0
}

// unreadStep returns the index of the last model message if the log ends with the results of its calls, and otherwise
// the number of entries.
func unreadStep(entries []store.SurfaceEntry) int {
	i := len(entries)
	for i > 0 && entries[i-1].Message.Role == "tool" {
		i--
	}
	if i == len(entries) || i == 0 {
		return len(entries)
	}
	return i - 1
}

// balancedPrefix returns a slice of length len(entries)+1 where prefix[i] is true iff entries[:i] has balanced tool pairing.
func balancedPrefix(entries []store.SurfaceEntry) []bool {
	ok := make([]bool, len(entries)+1)
	ok[0] = true
	pending := make(map[string]int)
	for i, e := range entries {
		switch e.Message.Role {
		case "assistant":
			for _, tc := range e.Message.ToolCalls {
				pending[tc.ID]++
			}
		case "tool":
			if pending[e.Message.ToolCallID] <= 0 {
				return ok
			}
			pending[e.Message.ToolCallID]--
			if pending[e.Message.ToolCallID] == 0 {
				delete(pending, e.Message.ToolCallID)
			}
		}
		ok[i+1] = len(pending) == 0
	}
	return ok
}

// balancedEnd returns the largest prefix of at most limit entries that splits no call from its result, or 0.
func balancedEnd(entries []store.SurfaceEntry, limit int) int {
	limit = min(limit, len(entries))
	prefix := balancedPrefix(entries[:limit])
	for end := limit; end >= 1; end-- {
		if prefix[end] && ToolPairingBalanced(entries[end:]) {
			return end
		}
	}
	return 0
}

// nextBalanced returns the smallest balanced split in [start, limit), or 0 if none exists.
func nextBalanced(entries []store.SurfaceEntry, start, limit int) int {
	limit = min(limit, len(entries))
	if start >= limit {
		return 0
	}
	prefix := balancedPrefix(entries[:limit])
	for end := max(1, start); end < limit; end++ {
		if prefix[end] && ToolPairingBalanced(entries[end:]) {
			return end
		}
	}
	return 0
}

// ToolPairingBalanced verifies every tool_call in entries has its matching tool_result in the same slice.
func ToolPairingBalanced(entries []store.SurfaceEntry) bool {
	pending := make(map[string]int)
	for _, e := range entries {
		switch e.Message.Role {
		case "assistant":
			for _, tc := range e.Message.ToolCalls {
				pending[tc.ID]++
			}
		case "tool":
			if pending[e.Message.ToolCallID] <= 0 {
				return false
			}
			pending[e.Message.ToolCallID]--
			if pending[e.Message.ToolCallID] == 0 {
				delete(pending, e.Message.ToolCallID)
			}
		}
	}
	return len(pending) == 0
}
