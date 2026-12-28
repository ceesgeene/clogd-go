package clogd

import (
	"reflect"
	"testing"
)

func TestSplitOutsideBracketsAndQuotes(t *testing.T) {
	got := split(`a, b{x=1,2}, "c,d", e[s{f=1,2}]`, ',')
	if want := []string{"a", "b{x=1,2}", `"c,d"`, "e[s{f=1,2}]"}; !reflect.DeepEqual(got, want) {
		t.Errorf("split = %q", got)
	}
	if got := split("a,,b", ','); !reflect.DeepEqual(got, []string{"a", "", "b"}) {
		t.Errorf("split keeps empty parts: %q", got)
	}
	if got := list(" a , , b ", ','); !reflect.DeepEqual(got, []string{"a", "b"}) {
		t.Errorf("list = %q", got)
	}
}

func TestTopLevelCharacters(t *testing.T) {
	if got := first(`a{x=1}=b`, '='); got != 6 {
		t.Errorf("first = %d", got)
	}
	if got := last("a=b=c", '='); got != 3 {
		t.Errorf("last = %d", got)
	}
	if got := first(`"a=b"`, '='); got != -1 {
		t.Errorf("first in quotes = %d", got)
	}
	if got := outside(`a"x"{y}b`); got != "ab" {
		t.Errorf("outside = %q", got)
	}
}

func TestBlocksAndBalance(t *testing.T) {
	for s, want := range map[string]int{"a[s]{f=1}": 4, "a[s]": 1, "a[s}": -1, "a": -1} {
		if got := blockStart(s); got != want {
			t.Errorf("blockStart(%q) = %d", s, got)
		}
	}
	for s, want := range map[string]bool{`a[{"]"}]`: true, "a[{]}": false, `a"`: false} {
		if balanced(s) != want {
			t.Errorf("balanced(%q) != %v", s, want)
		}
	}
}

func TestQuotesAndComments(t *testing.T) {
	if got := unquote(` "a\"b\\c\d" `); got != `a"b\c\d` {
		t.Errorf("unquote = %q", got)
	}
	if got := unquote("plain"); got != "plain" {
		t.Errorf("unquote plain = %q", got)
	}
	if got := closingQuote(`"a\"b"c`, 0); got != 5 {
		t.Errorf("closingQuote = %d", got)
	}
	if got := stripComments("a,\n  # note\nb"); got != "a,\nb" {
		t.Errorf("stripComments = %q", got)
	}
	if got := withoutQuoted(`a"#b"c`); got != "ac" {
		t.Errorf("withoutQuoted = %q", got)
	}
	if got := withoutQuoted(`a"#b`); got != `a"#b` {
		t.Errorf("withoutQuoted unclosed = %q", got)
	}
}

func TestTrimAndSpace(t *testing.T) {
	if trim(" \t a b\x00\n") != "a b" || trimLeft(" a ") != "a " || trimRight(" a \x0b") != " a" {
		t.Error("trim")
	}
	for _, c := range []byte(" \t\n\x0b\x0c\r") {
		if !isSpace(c) {
			t.Errorf("%q is space", c)
		}
	}
	if isSpace('\x00') || isSpace('a') {
		t.Error("not space")
	}
}
