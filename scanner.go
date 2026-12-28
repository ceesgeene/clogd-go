package clogd

import "strings"

// The scanner finds separators outside "[ ]", "{ }" and quotes, and strips comment lines.
// Offsets are bytes: every separator in the grammar is ASCII, so slicing at one never splits a
// character.

// whitespace is what PHP's trim() removes; the spec trims the same set.
const whitespace = " \t\n\r\x00\x0b"

func trim(s string) string      { return strings.Trim(s, whitespace) }
func trimLeft(s string) string  { return strings.TrimLeft(s, whitespace) }
func trimRight(s string) string { return strings.TrimRight(s, whitespace) }

// isSpace is whitespace as in a PCRE \s without the Unicode flag.
func isSpace(c byte) bool {
	return c == ' ' || c == '\t' || c == '\n' || c == '\x0b' || c == '\x0c' || c == '\r'
}

// topLevel marks, per byte, what is outside brackets and quotes.
func topLevel(s string) []bool {
	mask := make([]bool, len(s))
	depth, quoted := 0, false
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case quoted && c == '\\' && i+1 < len(s):
			i++ // an escape inside quotes: both bytes stay masked
		case c == '"':
			quoted = !quoted
		case !quoted && (c == '[' || c == '{'):
			depth++
		case !quoted && (c == ']' || c == '}') && depth > 0:
			depth--
		default:
			mask[i] = !quoted && depth == 0
		}
	}
	return mask
}

// split returns the trimmed parts between top-level separators; empty parts stay.
func split(s string, separator byte) []string {
	var parts []string
	start := 0
	for i, top := range topLevel(s) {
		if top && s[i] == separator {
			parts = append(parts, trim(s[start:i]))
			start = i + 1
		}
	}
	return append(parts, trim(s[start:]))
}

// list returns the non-empty trimmed parts.
func list(s string, separator byte) []string {
	var out []string
	for _, p := range split(s, separator) {
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

// first returns the offset of the first top-level c, or -1.
func first(s string, c byte) int {
	for i, top := range topLevel(s) {
		if top && s[i] == c {
			return i
		}
	}
	return -1
}

// last returns the offset of the last top-level c, or -1.
func last(s string, c byte) int {
	mask := topLevel(s)
	for i := len(s) - 1; i >= 0; i-- {
		if mask[i] && s[i] == c {
			return i
		}
	}
	return -1
}

// outside returns the text outside brackets and quotes.
func outside(s string) string {
	var b strings.Builder
	for i, top := range topLevel(s) {
		if top {
			b.WriteByte(s[i])
		}
	}
	return b.String()
}

// blockStart returns the offset of the "[" or "{" that matches a final "]" or "}": the start of
// a target's last block. -1 when there is none.
func blockStart(s string) int {
	if !strings.HasSuffix(s, "]") && !strings.HasSuffix(s, "}") {
		return -1
	}
	var stack []int
	quoted := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case quoted && c == '\\':
			i++ // skip the escaped character
		case c == '"':
			quoted = !quoted
		case !quoted && (c == '[' || c == '{'):
			stack = append(stack, i)
		case !quoted && (c == ']' || c == '}') && len(stack) > 0:
			open := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			if i == len(s)-1 {
				if (s[open] == '[') == (c == ']') {
					return open
				}
				return -1
			}
		}
	}
	return -1
}

// balanced tells whether brackets and quotes balance.
func balanced(s string) bool {
	var stack []byte
	quoted := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case quoted && c == '\\':
			i++
		case c == '"':
			quoted = !quoted
		case quoted:
		case c == '[' || c == '{':
			stack = append(stack, c)
		case c == ']' || c == '}':
			want := byte('{')
			if c == ']' {
				want = '['
			}
			if len(stack) == 0 || stack[len(stack)-1] != want {
				return false
			}
			stack = stack[:len(stack)-1]
		}
	}
	return !quoted && len(stack) == 0
}

// closingQuote returns the offset of the quote that closes the one at open, skipping escapes;
// -1 when it is unclosed.
func closingQuote(s string, open int) int {
	for i := open + 1; i < len(s); i++ {
		if s[i] == '\\' {
			i++
		} else if s[i] == '"' {
			return i
		}
	}
	return -1
}

// unquote strips the quotes and turns \" into " and \\ into \; other backslashes stay. Unquoted
// text comes back trimmed, as it is.
func unquote(s string) string {
	s = trim(s)
	if len(s) < 2 || s[0] != '"' || s[len(s)-1] != '"' {
		return s
	}
	inner := s[1 : len(s)-1]
	var b strings.Builder
	for i := 0; i < len(inner); i++ {
		if inner[i] == '\\' && i+1 < len(inner) && (inner[i+1] == '"' || inner[i+1] == '\\') {
			i++
		}
		b.WriteByte(inner[i])
	}
	return b.String()
}

// stripComments drops lines whose first non-whitespace character is "#".
func stripComments(s string) string {
	if !strings.Contains(s, "#") {
		return s // the usual case: no comment lines to drop
	}
	var lines []string
	start := 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '\r':
			lines = append(lines, s[start:i])
			if i+1 < len(s) && s[i+1] == '\n' {
				i++
			}
			start = i + 1
		case '\n', '\x0b', '\x0c':
			lines = append(lines, s[start:i])
			start = i + 1
		}
	}
	lines = append(lines, s[start:])
	kept := lines[:0]
	for _, l := range lines {
		if !strings.HasPrefix(trimLeft(l), "#") {
			kept = append(kept, l)
		}
	}
	return strings.Join(kept, "\n")
}

// withoutQuoted returns the text with every closed quoted string removed: what "#" and other
// checks look at.
func withoutQuoted(s string) string {
	var b strings.Builder
	rest := s
	for {
		open := strings.IndexByte(rest, '"')
		if open < 0 {
			break
		}
		closing := closingQuote(rest, open)
		if closing < 0 {
			break
		}
		b.WriteString(rest[:open])
		rest = rest[closing+1:]
	}
	b.WriteString(rest)
	return b.String()
}
