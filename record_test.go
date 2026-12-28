package clogd

import (
	"strings"
	"sync/atomic"
	"testing"
)

// testRecord is a record with string fields; it counts field lookups so tests can see the fast
// path.
type testRecord struct {
	channel  string
	level    int
	template *string
	fields   map[string]any
	lookups  atomic.Int32
}

func rec(channel string, level Level) *testRecord {
	return &testRecord{channel: channel, level: int(level), fields: map[string]any{}}
}

func (r *testRecord) field(name string, value any) *testRecord {
	r.fields[name] = value
	return r
}

func (r *testRecord) withTemplate(template string) *testRecord {
	r.template = &template
	return r
}

func (r *testRecord) Channel() string { return r.channel }
func (r *testRecord) Level() int      { return r.level }
func (r *testRecord) Message() string { return "" }
func (r *testRecord) Template() (string, bool) {
	if r.template == nil {
		return "", false
	}
	return *r.template, true
}
func (r *testRecord) Field(path string) (any, bool) {
	r.lookups.Add(1)
	return Dig(r.fields, path)
}

// env turns NAME=value pairs into an environment.
func env(pairs ...string) []string {
	out := make([]string, 0, len(pairs)/2)
	for i := 0; i+1 < len(pairs); i += 2 {
		out = append(out, pairs[i]+"="+pairs[i+1])
	}
	return out
}

func load(t *testing.T, environment []string, opts Options) *Config {
	t.Helper()
	config, err := Load(environment, opts)
	if err != nil {
		t.Fatalf("refused: %v", err)
	}
	return config
}

func filterOf(t *testing.T, config *Config, sink string) *Filter {
	t.Helper()
	f, ok := config.Filter(sink)
	if !ok {
		t.Fatalf("no filter for %s", sink)
	}
	return f
}

func allows(config *Config, sink string, r Record) bool {
	f, ok := config.Filter(sink)
	return ok && f.Allows(r)
}

func diagnosticCodes(config *Config) string {
	var out []string
	for _, d := range config.Diagnostics() {
		out = append(out, string(d.Code))
	}
	return strings.Join(out, " ")
}

func TestDig(t *testing.T) {
	fields := map[string]any{"a.b": 1, "http": map[string]any{"status": 500}, "x": nil}
	if v, ok := Dig(fields, "a.b"); !ok || v != 1 {
		t.Errorf("whole key: %v, %v", v, ok)
	}
	if v, ok := Dig(fields, "http.status"); !ok || v != 500 {
		t.Errorf("dotted path: %v, %v", v, ok)
	}
	for _, path := range []string{"x", "http.code", "nope.status"} {
		if _, ok := Dig(fields, path); ok {
			t.Errorf("%s is present", path)
		}
	}
}
