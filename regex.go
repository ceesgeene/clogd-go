package clogd

import (
	"regexp"
	"strings"
)

// Dialect says which regular expressions field filters and patterns accept. It is set in code,
// never by a variable.
type Dialect int

const (
	// Portable is the RE2-compatible subset, what RE2 and PCRE read the same way: a pattern
	// outside it is E_INVALID_REGEX. The zero value.
	Portable Dialect = iota
	// Native is Go's regexp as is, with no subset check: only a pattern it cannot compile is
	// E_INVALID_REGEX. Config.Lint() reports a pattern outside the subset as W_NONPORTABLE_REGEX.
	Native
)

// Besides what RE2 lacks (lookaround, backreferences, atomic groups, possessive quantifiers,
// recursion, conditionals), the portable subset leaves out syntax that engines accept with
// different meanings: the class operators &&, -- and ~~, and the \< and \> escapes. Go's regexp is
// RE2, so it refuses most of these itself; the scan runs first so every implementation refuses
// the same patterns, for the same reason.

// compilePattern compiles an unanchored pattern; flags only inline, such as (?i). In Portable a
// pattern outside the subset is refused; in Native regexp alone decides.
func compilePattern(pattern string, dialect Dialect) (*regexp.Regexp, string) {
	if dialect == Portable {
		if why := portableViolation(pattern); why != "" {
			return nil, why
		}
	}
	re, err := regexp.Compile(pattern)
	if err != nil {
		return nil, "does not compile"
	}
	return re, ""
}

// loadPattern is compilePattern for a configuration: E_INVALID_REGEX when it fails, and in Native
// a lint-only W_NONPORTABLE_REGEX when the pattern is outside the subset.
func loadPattern(pattern string, dialect Dialect, variable string, d *diagnostics) (*regexp.Regexp, bool) {
	re, why := compilePattern(pattern, dialect)
	if re == nil {
		d.add(CodeInvalidRegex, variable, pattern, "The pattern "+why+".")
		return nil, false
	}
	if dialect == Native {
		if why := portableViolation(pattern); why != "" {
			d.addLint(CodeNonportableRegex, variable, pattern,
				"The pattern "+why+"; other implementations may refuse it or read it differently.")
		}
	}
	return re, true
}

// portableViolation says why a pattern is outside the portable subset; "" when it is inside. A
// scan of the text, not a parse: it does not check that the pattern compiles.
func portableViolation(p string) string {
	inClass := false
	for i := 0; i < len(p); i++ {
		c := p[i]
		next := byte(0)
		if i+1 < len(p) {
			next = p[i+1]
		}
		switch {
		case c == '\\':
			if !inClass && (next >= '1' && next <= '9' || next == 'k' || next == 'g') {
				return "uses a backreference, which the RE2 subset does not allow"
			}
			if !inClass && (next == '<' || next == '>') {
				return `uses \< or \>, which engines read differently (word boundary or a literal)`
			}
			if (next == 'p' || next == 'P' || next == 'x') && i+2 < len(p) && p[i+2] == '{' {
				// \p{L}, \x{263A}: their closing brace does not end a quantifier.
				if end := strings.IndexByte(p[i+3:], '}'); end >= 0 {
					i += 3 + end
				} else {
					i = len(p)
				}
				continue
			}
			i++
		case inClass:
			if c == ']' {
				inClass = false
			} else if (c == '&' || c == '-' || c == '~') && next == c {
				return "uses " + string([]byte{c, c}) + " in a class, which engines read differently (a set operator or literal characters)"
			}
		case c == '[':
			inClass = true
			if next == '^' {
				i++
			}
			if i+1 < len(p) && p[i+1] == ']' {
				i++
			}
		case c == '(' && next == '?':
			rest := p[min(i+2, len(p)):min(i+4, len(p))]
			if rest != "" && (strings.IndexByte("=!>(|R&#+0123456789", rest[0]) >= 0 || rest == "<=" || rest == "<!" || rest == "P>") {
				return "uses lookaround, an atomic group, recursion, a conditional or a comment, which the RE2 subset does not allow"
			}
			i++
		case strings.IndexByte("*+?}", c) >= 0 && next == '+':
			return "uses a possessive quantifier, which the RE2 subset does not allow"
		}
	}
	return ""
}
