package clogd

import "testing"

func TestLevels(t *testing.T) {
	l, err := NewLevels(map[string]int{"verbose": 7})
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]int{"Warn": 13, "FATAL": 21, "verbose": 7, "all": 1, "none": 25} {
		if got, ok := l.Severity(name); !ok || got != want {
			t.Errorf("Severity(%q) = %d, %v", name, got, ok)
		}
	}
	if _, ok := l.Severity("loud"); ok {
		t.Error("an unknown name has a severity")
	}
	if got := l.Name(14); got != "warning" {
		t.Errorf("Name(14) = %q", got)
	}
	if got := ceiling(13); got != 17 {
		t.Errorf("ceiling(13) = %d", got)
	}
	for _, bad := range []map[string]int{{"info": 9}, {"2x": 5}, {"loud": 30}} {
		if _, err := NewLevels(bad); err == nil {
			t.Errorf("NewLevels(%v) accepted", bad)
		}
	}
	var zero Levels
	if got, ok := zero.Severity("debug"); !ok || got != 5 {
		t.Errorf("the zero Levels gives %d, %v", got, ok)
	}
}
