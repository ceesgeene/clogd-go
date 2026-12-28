package clogd

import "testing"

func TestHierarchy(t *testing.T) {
	for _, c := range []struct {
		name      string
		literal   bool
		channel   string
		separator string
		want      bool
	}{
		{"orders", false, "orders.payment", ".", true},
		{"orders", false, "orderservice", ".", false},
		{"orders", false, "orders.payment", "", false},
		{"a", true, "a::b", "::", true},
		{"a*", true, "ab", "", false},
		{"a*", false, "ab", "", true},
	} {
		if nameMatches(c.name, c.literal, c.channel, c.separator) != c.want {
			t.Errorf("nameMatches(%q, %v, %q, %q) != %v", c.name, c.literal, c.channel, c.separator, c.want)
		}
	}
}
