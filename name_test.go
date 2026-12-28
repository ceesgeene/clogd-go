package clogd

import "testing"

func TestNames(t *testing.T) {
	if got := nameKey(" My-Sink "); got != "my_sink" {
		t.Errorf("nameKey = %q", got)
	}
	for name, want := range map[string]bool{"my_sink2": true, "my__sink": false, "_sink": false, "sink_": false, "2sink": false} {
		if validName(name) != want {
			t.Errorf("validName(%q) != %v", name, want)
		}
	}
	if got := envName("my-sink"); got != "MY_SINK" {
		t.Errorf("envName = %q", got)
	}
}
