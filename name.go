package clogd

import "strings"

// Sink, group, context and level names: ASCII, compared case-insensitively, "-" and "_" alike.

// nameKey is the canonical form: trimmed, lowercase, "-" as "_". "My-Sink" and "my_sink" give
// "my_sink".
func nameKey(name string) string {
	return strings.ToLower(strings.ReplaceAll(trim(name), "-", "_"))
}

// validName tells whether a canonical key is a valid name: a letter, then letters and digits,
// single "_" between them.
func validName(key string) bool {
	if key == "" || key[0] < 'a' || key[0] > 'z' {
		return false
	}
	underscore := false
	for i := 1; i < len(key); i++ {
		switch c := key[i]; {
		case c == '_' && underscore:
			return false
		case c == '_':
			underscore = true
		case c >= 'a' && c <= 'z', c >= '0' && c <= '9':
			underscore = false
		default:
			return false
		}
	}
	return !underscore
}

// envName is the name as part of a variable name: uppercase, "-" as "_".
func envName(name string) string {
	return strings.ToUpper(strings.ReplaceAll(name, "-", "_"))
}
