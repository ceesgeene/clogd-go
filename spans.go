package clogd

import "strings"

// The Spans profile: a span block [name], [name{…}] or [{…}] tests the spans around a record,
// innermost first; one matching span is enough.

func init() {
	extensions.span = parseSpanBlock
}

// Spans are the spans around a record, innermost first (depth 0). Fields are looked up one at a
// time, so an adapter answers from where they already are.
type Spans interface {
	// Names returns the span names, innermost first; names may repeat.
	Names() []string
	// Field returns a field of the span at depth; false when it is missing.
	Field(depth int, path string) (any, bool)
}

// HasSpans is what a Record implements to give its spans. Without it, span blocks never match.
type HasSpans interface {
	Spans() Spans
}

// Span is one span of a SpanList.
type Span struct {
	Name   string
	Fields map[string]any // nested maps are reached by dotted paths, such as http.status
}

// SpanList holds spans as values, innermost first, for adapters whose spans are not kept
// elsewhere and for tests.
type SpanList []Span

// Names returns the span names, innermost first.
func (s SpanList) Names() []string {
	names := make([]string, len(s))
	for i, span := range s {
		names[i] = span.Name
	}
	return names
}

// Field returns a field of the span at depth: the whole key first, then a dotted path through
// nested maps.
func (s SpanList) Field(depth int, path string) (any, bool) {
	if depth < 0 || depth >= len(s) {
		return nil, false
	}
	return Dig(s[depth].Fields, path)
}

type spanFilter struct {
	name  string // glob allowed; "*" = any span
	inner []*fieldFilter
}

// parseSpanBlock reads [name], [name{…}] or [{…}] (any span). The name may be a glob or quoted.
func parseSpanBlock(text, variable string, ps profileSet, d *diagnostics) (condition, bool) {
	block := "[" + text + "]"
	head := text
	var inner []*fieldFilter
	if open := blockStart(text); open >= 0 && text[open] == '{' {
		head = text[:open]
		var ok bool
		if inner, ok = parseFilters(text[open+1:len(text)-1], block, variable, ps, d); !ok {
			return nil, false
		}
	}
	head = trim(head)
	if head == "" && inner == nil {
		d.add(CodeInvalidFieldBlock, variable, block, "Empty span block.")
		return nil, false
	}
	name := head
	if name == "" {
		name = "*"
	}
	quoted := strings.HasPrefix(name, `"`)
	if !quoted && strings.ContainsAny(name, `=~|[]{}"`) {
		message := "A span block holds a span name, then optional {field=value}; record fields follow the block: name[span]{field=value}."
		if strings.Contains(name, "|") {
			message = "One span per block; repeat the rule for alternatives."
		}
		d.add(CodeInvalidFieldBlock, variable, block, message)
		return nil, false
	}
	if !quoted && name != "*" && !isSpanName(name) {
		d.add(CodeInvalidFieldBlock, variable, block, "Not a span name.")
		return nil, false
	}
	if quoted {
		name = unquote(name)
	}
	return &spanFilter{name: name, inner: inner}, true
}

// isSpanName tests ^[A-Za-z0-9_*?][A-Za-z0-9_.:/*?-]*$.
func isSpanName(name string) bool {
	firstChar := func(c byte) bool {
		return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' || c == '*' || c == '?'
	}
	if name == "" || !firstChar(name[0]) {
		return false
	}
	for i := 1; i < len(name); i++ {
		if c := name[i]; !firstChar(c) && c != '.' && c != ':' && c != '/' && c != '-' {
			return false
		}
	}
	return true
}

// weight is one, plus one per filter inside the block.
func (s *spanFilter) weight() int { return 1 + len(s.inner) }

func (s *spanFilter) matches(l *lookup) bool {
	has, ok := l.record.(HasSpans)
	if !ok {
		return false
	}
	spans := has.Spans()
	if spans == nil {
		return false
	}
	for depth, span := range spans.Names() {
		if span != s.name && !(isGlob(s.name) && globMatches(s.name, span)) {
			continue
		}
		matched := true
		for _, f := range s.inner {
			if !f.matchesValue(spans.Field(depth, f.field)) {
				matched = false
				break
			}
		}
		if matched {
			return true
		}
	}
	return false
}
