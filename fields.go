package clogd

import (
	"encoding/json"
	"regexp"
	"strconv"
	"strings"
)

// The Fields profile: one filter inside a field block {…}: f, !f, f=a|b*, f=500..599, f!=a,
// f=~"re", f!~"re", f<n, each comparison optionally prefixed with "?" (a missing field counts as a
// match).

func init() {
	extensions.fieldFilters = parseFieldBlock
}

type filterOp int

const (
	opPresent filterOp = iota
	opEquals
	opRegex
	opLess
	opLessOrEqual
	opGreater
	opGreaterOrEqual
)

type filterValue struct {
	text     string
	isRange  bool
	min, max float64
}

type fieldFilter struct {
	field    string
	op       filterOp
	values   []filterValue  // opEquals
	re       *regexp.Regexp // opRegex
	limit    float64        // comparisons
	negate   bool
	optional bool
}

// parseFieldBlock parses the filters of one field block; false after a reported error.
func parseFieldBlock(text, block, variable string, ps profileSet, d *diagnostics) ([]condition, bool) {
	filters, ok := parseFilters(text, block, variable, ps, d)
	if !ok {
		return nil, false
	}
	out := make([]condition, len(filters))
	for i, f := range filters {
		out[i] = f
	}
	return out, true
}

func parseFilters(text, block, variable string, ps profileSet, d *diagnostics) ([]*fieldFilter, bool) {
	var filters []*fieldFilter
	for _, part := range split(text, ',') {
		if part == "" {
			continue
		}
		f, ok := parseFilter(part, variable, ps.regex, d)
		if !ok {
			return nil, false
		}
		filters = append(filters, f)
	}
	if len(filters) == 0 {
		d.add(CodeInvalidFieldBlock, variable, block, "Empty field block.")
		return nil, false
	}
	return filters, true
}

func parseFilter(text, variable string, dialect Dialect, d *diagnostics) (*fieldFilter, bool) {
	prefix, field, op, value, ok := splitFilter(text)
	if !ok {
		d.add(CodeInvalidFieldFilter, variable, text, "Malformed field filter.")
		return nil, false
	}
	value = trim(value)

	if op == "" {
		if prefix == '?' {
			d.add(CodeInvalidFieldFilter, variable, text, `"?" needs a comparison.`)
			return nil, false
		}
		return &fieldFilter{field: field, op: opPresent, negate: prefix == '!'}, true
	}
	if prefix == '!' {
		d.add(CodeInvalidFieldFilter, variable, text, `Use != or !~ instead of a leading "!".`)
		return nil, false
	}
	f := &fieldFilter{field: field, optional: prefix == '?'}
	switch op {
	case "=~", "!~":
		re, ok := loadPattern(unquote(value), dialect, variable, d)
		if !ok {
			return nil, false
		}
		f.op, f.re, f.negate = opRegex, re, op == "!~"
		return f, true
	case "<", "<=", ">", ">=":
		limit, ok := plainNumber(value)
		if !ok {
			d.add(CodeInvalidFieldFilter, variable, text, "Compare with a number, such as 500 or 0.25.")
			return nil, false
		}
		f.op = map[string]filterOp{"<": opLess, "<=": opLessOrEqual, ">": opGreater, ">=": opGreaterOrEqual}[op]
		f.limit = limit
		return f, true
	}

	f.op, f.negate = opEquals, op == "!="
	for _, part := range split(value, '|') {
		// A bare "min..max" of two numbers is a numeric range, both ends included; quoted, it is
		// text.
		if a, b, found := strings.Cut(part, ".."); found {
			min, okMin := plainNumber(a)
			max, okMax := plainNumber(b)
			if okMin && okMax {
				if min > max {
					d.add(CodeInvalidFieldFilter, variable, text, "A range is min..max with min at most max.")
					return nil, false
				}
				f.values = append(f.values, filterValue{isRange: true, min: min, max: max})
				continue
			}
		}
		f.values = append(f.values, filterValue{text: unquote(part)})
	}
	return f, true
}

// weight is one filter.
func (f *fieldFilter) weight() int { return 1 }

func (f *fieldFilter) matches(l *lookup) bool {
	return f.matchesValue(l.record.Field(f.field))
}

// matchesValue is the test on one field value. A missing value, an empty one and one that is not
// a string, boolean or number count as missing.
func (f *fieldFilter) matchesValue(raw any, present bool) bool {
	value, ok := "", false
	if present {
		value, ok = fieldText(raw)
	}
	if !ok || value == "" {
		if f.op == opPresent {
			return f.negate
		}
		return f.optional
	}
	hit := false
	switch f.op {
	case opPresent:
		hit = true
	case opLess, opLessOrEqual, opGreater, opGreaterOrEqual:
		n, ok := numeric(value)
		if !ok {
			return false // not a number: never matches
		}
		switch f.op {
		case opLess:
			return n < f.limit
		case opLessOrEqual:
			return n <= f.limit
		case opGreater:
			return n > f.limit
		default:
			return n >= f.limit
		}
	case opRegex:
		hit = f.re.MatchString(value)
	case opEquals:
		for _, v := range f.values {
			if v.isRange {
				n, ok := numeric(value)
				hit = ok && n >= v.min && n <= v.max
			} else {
				hit = v.text == value || (isGlob(v.text) && globMatches(v.text, value))
			}
			if hit {
				break
			}
		}
	}
	return hit != f.negate
}

// plainNumber reads -?\d+(\.\d+)?: the numbers a directive can hold.
func plainNumber(s string) (float64, bool) {
	digits := strings.TrimPrefix(s, "-")
	whole, fraction, hasFraction := strings.Cut(digits, ".")
	if !allDigits(whole) || (hasFraction && !allDigits(fraction)) {
		return 0, false
	}
	n, err := strconv.ParseFloat(s, 64)
	return n, err == nil
}

func allDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

// numericValue is a number written as text, as PHP's is_numeric accepts it: surrounding
// whitespace, a sign, digits with an optional fraction, an optional exponent.
var numericValue = regexp.MustCompile(`^[ \t\n\r\v\f]*[+-]?(\d+(\.\d*)?|\.\d+)([eE][+-]?\d+)?[ \t\n\r\v\f]*$`)

// numeric returns the number a field value holds; false when it holds none.
func numeric(s string) (float64, bool) {
	if !numericValue.MatchString(s) {
		return 0, false
	}
	n, err := strconv.ParseFloat(strings.Trim(s, " \t\n\r\v\f"), 64)
	return n, err == nil
}

// splitFilter reads
// ^\s*([!?]?)\s*([^=!~?<>\s][^=!~<>]*?)\s*(?:(=~|!~|!=|<=|>=|=|<|>)(.*))?$
// as the prefix, the field, the operator ("" = none) and the value.
func splitFilter(text string) (prefix byte, field, op, value string, ok bool) {
	s := trimSpaceLeft(text)
	if s != "" && (s[0] == '!' || s[0] == '?') {
		prefix, s = s[0], trimSpaceLeft(s[1:])
	}
	if s == "" || strings.IndexByte("=!~?<>", s[0]) >= 0 || isSpace(s[0]) {
		return 0, "", "", "", false
	}
	end := strings.IndexAny(s, "=!~<>")
	if end < 0 {
		end = len(s)
	}
	field = strings.TrimRight(s[:end], " \t\n\r\v\f")
	rest := s[end:]
	if rest == "" {
		return prefix, field, "", "", true
	}
	for _, o := range []string{"=~", "!~", "!=", "<=", ">=", "=", "<", ">"} {
		if v, found := strings.CutPrefix(rest, o); found {
			return prefix, field, o, v, true
		}
	}
	return 0, "", "", "", false
}

func trimSpaceLeft(s string) string { return strings.TrimLeft(s, " \t\n\r\v\f") }

// fieldText returns a field value as the text that values, globs and regexes match: numbers as
// digits (2.0 as "2"), booleans as true/false. Other values have no text.
func fieldText(v any) (string, bool) {
	switch x := v.(type) {
	case string:
		return x, true
	case bool:
		return strconv.FormatBool(x), true
	case int:
		return strconv.Itoa(x), true
	case int8:
		return strconv.FormatInt(int64(x), 10), true
	case int16:
		return strconv.FormatInt(int64(x), 10), true
	case int32:
		return strconv.FormatInt(int64(x), 10), true
	case int64:
		return strconv.FormatInt(x, 10), true
	case uint:
		return strconv.FormatUint(uint64(x), 10), true
	case uint8:
		return strconv.FormatUint(uint64(x), 10), true
	case uint16:
		return strconv.FormatUint(uint64(x), 10), true
	case uint32:
		return strconv.FormatUint(uint64(x), 10), true
	case uint64:
		return strconv.FormatUint(x, 10), true
	case float32:
		return strconv.FormatFloat(float64(x), 'f', -1, 32), true
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64), true
	case json.Number:
		if f, err := x.Float64(); err == nil {
			return strconv.FormatFloat(f, 'f', -1, 64), true
		}
		return x.String(), true
	}
	return "", false
}
