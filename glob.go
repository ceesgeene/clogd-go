package clogd

import "strings"

// The spec's glob: "*" any run, "?" one character; anchored, case-sensitive, Unicode code points,
// no special meaning for "/", "." or "[".

func isGlob(s string) bool { return strings.ContainsAny(s, "*?") }

func globMatches(glob, value string) bool {
	p, v := []rune(glob), []rune(value)
	pi, vi, star, mark := 0, 0, -1, 0
	for vi < len(v) {
		switch {
		case pi < len(p) && p[pi] == '*':
			star, mark = pi, vi
			pi++
		case pi < len(p) && (p[pi] == '?' || p[pi] == v[vi]):
			pi++
			vi++
		case star >= 0:
			pi = star + 1
			mark++
			vi = mark
		default:
			return false
		}
	}
	for pi < len(p) && p[pi] == '*' {
		pi++
	}
	return pi == len(p)
}
