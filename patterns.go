package clogd

import (
	"regexp"
	"strings"
)

// The Patterns profile: a regular expression tested against the record's template, or its
// message when the logging library keeps no format string. Not a field filter: no field of the
// record can stand in for the template.

func init() {
	extensions.template = newTemplatePattern
	extensions.patterns = readPatterns
}

// patternEnd holds the characters that end a bare pattern.
const patternEnd = "~/: \t\r\n=;,|[]{}\""

type templatePattern struct {
	re     *regexp.Regexp
	negate bool
}

// newTemplatePattern matches when the template matches regex, or, with negate, when it does not.
// False after E_INVALID_REGEX.
func newTemplatePattern(regex string, negate bool, variable string, ps profileSet, d *diagnostics) (condition, bool) {
	re, ok := loadPattern(regex, ps.regex, variable, d)
	if !ok {
		return nil, false
	}
	return templatePattern{re: re, negate: negate}, true
}

// weight counts as one filter.
func (t templatePattern) weight() int { return 1 }

func (t templatePattern) matches(l *lookup) bool {
	template, ok := l.record.Template()
	if !ok {
		template = l.record.Message()
	}
	return t.re.MatchString(template) != t.negate
}

// readPatterns reads one or more "~P" or "!~P"; false after a reported error.
func readPatterns(text, variable string, d *diagnostics) ([]pattern, bool) {
	var out []pattern
	s := trim(text)
	for s != "" {
		negate := strings.HasPrefix(s, "!~")
		if !negate && !strings.HasPrefix(s, "~") {
			message := "Expected ~pattern or !~pattern."
			if strings.HasPrefix(s, "=") {
				message = `Pattern items have no level; quote a pattern that contains "=".`
			}
			d.add(CodeInvalidItem, variable, text, message)
			return nil, false
		}
		if negate {
			s = trimLeft(s[2:])
		} else {
			s = trimLeft(s[1:])
		}

		var regex string
		if strings.HasPrefix(s, `"`) {
			end := closingQuote(s, 0)
			if end < 0 {
				return nil, false // unclosed: reported as E_UNBALANCED
			}
			regex = unquote(s[:end+1])
			s = trimLeft(s[end+1:])
		} else {
			length := strings.IndexAny(s, patternEnd)
			if length < 0 {
				length = len(s)
			}
			// In "a!~b" the "!" starts the next pattern.
			if length > 0 && s[length-1] == '!' && length < len(s) && s[length] == '~' {
				length--
			}
			regex = s[:length]
			s = trimLeft(s[length:])
		}

		if regex == "" {
			d.add(CodeInvalidItem, variable, text, "Empty pattern.")
			return nil, false
		}
		out = append(out, pattern{negate: negate, regex: regex})
	}
	return out, true
}
