package clogd

import "testing"

func TestGlobs(t *testing.T) {
	if !isGlob("a*") || !isGlob("a?") || isGlob("a.b") {
		t.Error("isGlob")
	}
	for _, c := range []struct {
		glob, value string
		want        bool
	}{
		{"my_*", "my_module", true}, {"*", "", true}, {"a?c", "abc", true}, {"a?c", "aéc", true},
		{"a?c", "abbc", false}, {"*.payment", "orders.payment", true}, {"App*", "app", false},
		{"a*b*c", "axxbyyc", true}, {"a*b*c", "axxbyy", false}, {"exact", "exact", true},
	} {
		if globMatches(c.glob, c.value) != c.want {
			t.Errorf("globMatches(%q, %q) != %v", c.glob, c.value, c.want)
		}
	}
}
