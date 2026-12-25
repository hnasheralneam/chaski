package store

import (
	"bytes"
	"strings"
	"unicode/utf8"
)

// maxSearchText keeps generated tsvectors under Postgres's 1 MB limit.
const maxSearchText = 200_000

// cleanText makes s storable as Postgres TEXT, which rejects NUL bytes and invalid UTF-8.
func cleanText(s string) string {
	return strings.ReplaceAll(strings.ToValidUTF8(s, "\uFFFD"), "\x00", "\uFFFD")
}

// cleanJSON makes raw storable as JSONB, which rejects invalid UTF-8 and the \u0000 escape.
func cleanJSON(raw []byte) []byte {
	raw = bytes.ToValidUTF8(raw, []byte("\uFFFD"))
	if !bytes.Contains(raw, []byte(`\u0000`)) {
		return raw
	}
	out := make([]byte, 0, len(raw))
	for i := 0; i < len(raw); i++ {
		if raw[i] != '\\' || i+1 >= len(raw) {
			out = append(out, raw[i])
			continue
		}
		if bytes.HasPrefix(raw[i:], []byte(`\u0000`)) {
			out = append(out, `\ufffd`...)
			i += 5
			continue
		}
		// Copy the escape pair whole so an escaped backslash never starts a new escape.
		out = append(out, raw[i], raw[i+1])
		i++
	}
	return out
}

// Truncate shortens s to at most n bytes without splitting a character.
func Truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}

// CutMiddle shortens s to about its first head and last tail bytes, with note in place of what was between them.
func CutMiddle(s string, head, tail int, note string) string {
	if len(s) <= head+tail+len(note)+2 {
		return s
	}
	from := len(s) - tail
	for from < len(s) && !utf8.RuneStart(s[from]) {
		from++
	}
	return Truncate(s, head) + "\n" + note + "\n" + s[from:]
}
