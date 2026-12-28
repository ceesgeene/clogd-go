package clogd

import "testing"

func TestPortableViolations(t *testing.T) {
	for pattern, bad := range map[string]bool{
		`^a+b?$`: false, `\d{2,3}`: false, `(?i)abc`: false, `[a-z]\.`: false, `\p{L}+`: false,
		`\x{41}+`: false, `(?P<x>a)`: false,
		`(a)\1`: true, `\<a`: true, `a\>`: true, `[a&&b]`: true, `[a--b]`: true, `[a~~b]`: true,
		`(?=a)`: true, `(?<!a)`: true, `(?>a)`: true, `a++`: true, `a{2}+`: true, `(?#c)`: true,
	} {
		if got := portableViolation(pattern) != ""; got != bad {
			t.Errorf("%s: violation %v", pattern, got)
		}
	}
}
