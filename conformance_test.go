package clogd

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	clogdspec "github.com/clogd/clogd-spec"
)

// The shared conformance vectors, from the clogd-spec module; CLOGD_VECTORS points the runner at
// a directory of vector files instead, such as a spec checkout's conformance/vectors.

type vectorFile struct {
	name string
	json []byte
}

func vectorFiles(t *testing.T) []vectorFile {
	if dir := os.Getenv("CLOGD_VECTORS"); dir != "" {
		paths, err := filepath.Glob(filepath.Join(dir, "*.json"))
		if err != nil || len(paths) == 0 {
			t.Fatalf("CLOGD_VECTORS=%s holds no vector files", dir)
		}
		sort.Strings(paths)
		var files []vectorFile
		for _, p := range paths {
			data, err := os.ReadFile(p)
			if err != nil {
				t.Fatal(err)
			}
			files = append(files, vectorFile{filepath.Base(p), data})
		}
		return files
	}
	var files []vectorFile
	for _, f := range clogdspec.Vectors() {
		files = append(files, vectorFile{f.Name, f.JSON})
	}
	return files
}

type vector struct {
	Name        string            `json:"name"`
	Profile     string            `json:"profile"`
	Implements  []string          `json:"implements"`
	Env         map[string]string `json:"env"`
	Context     string            `json:"context"`
	OnError     string            `json:"on_error"`
	Regex       string            `json:"regex"`
	Separator   string            `json:"separator"`
	Sinks       *[]string         `json:"sinks"`
	Sink        string            `json:"sink"`
	Effective   *string           `json:"effective"`
	Diagnostics *[]string         `json:"diagnostics"`
	Cases       []vectorCase      `json:"cases"`
}

type vectorCase struct {
	Channel  string         `json:"channel"`
	Level    string         `json:"level"`
	Message  string         `json:"message"`
	Template *string        `json:"template"`
	Fields   map[string]any `json:"fields"`
	Spans    []struct {
		Name   string         `json:"name"`
		Fields map[string]any `json:"fields"`
	} `json:"spans"`
	Expect bool `json:"expect"`
}

// vectorRecord is a record from a vector case. Fields named "message" or "template" are ordinary
// fields.
type vectorRecord struct {
	channel  string
	level    int
	message  string
	template *string
	fields   map[string]any
	spans    SpanList
}

func (r *vectorRecord) Channel() string { return r.channel }
func (r *vectorRecord) Level() int      { return r.level }
func (r *vectorRecord) Message() string { return r.message }
func (r *vectorRecord) Template() (string, bool) {
	if r.template == nil {
		return "", false
	}
	return *r.template, true
}
func (r *vectorRecord) Field(path string) (any, bool) { return Dig(r.fields, path) }
func (r *vectorRecord) Spans() Spans                  { return r.spans }

var allProfiles = []Profile{ProfileCore, ProfileFields, ProfilePatterns, ProfileSpans}

// profiles returns the profiles to load a vector with; false when this build cannot run it.
func (v *vector) profiles() ([]Profile, bool) {
	names := append([]string{v.Profile}, v.Implements...)
	for _, name := range names {
		if name == "" {
			name = "core"
		}
		if !Profile(name).Compiled() {
			return nil, false
		}
	}
	if v.Implements != nil {
		out := make([]Profile, len(v.Implements))
		for i, name := range v.Implements {
			out[i] = Profile(name)
		}
		return out, true
	}
	var out []Profile
	for _, p := range allProfiles {
		if p.Compiled() {
			out = append(out, p)
		}
	}
	return out, true
}

func (v *vector) mode() OnError {
	switch v.OnError {
	case "block":
		return Block
	case "drop":
		return Drop
	}
	return Throw
}

func (v *vector) load(env map[string]string, profiles []Profile, mode OnError) (*Config, []Diagnostic) {
	opts := Options{Context: v.Context, Separator: v.Separator, Profiles: profiles, OnError: mode}
	if v.Regex == "native" {
		opts.Regex = Native
	}
	pairs := []string{}
	for k, value := range env {
		pairs = append(pairs, k+"="+value)
	}
	config, err := Load(pairs, opts)
	if err != nil {
		refused, ok := err.(*ConfigError)
		if !ok {
			panic(err)
		}
		return nil, refused.Diagnostics
	}
	return config, config.Diagnostics()
}

func codes(diagnostics []Diagnostic) []string {
	out := []string{}
	for _, d := range diagnostics {
		out = append(out, string(d.Code))
	}
	return out
}

// checkCases compares every case's outcome with its expect.
func (v *vector) checkCases(config *Config, label string, failures *[]string) {
	levels := &Levels{}
	for i, c := range v.Cases {
		severity, ok := levels.Severity(c.Level)
		if !ok {
			*failures = append(*failures, fmt.Sprintf("%scase %d: unknown level %s", label, i, c.Level))
			continue
		}
		record := &vectorRecord{channel: c.Channel, level: severity, message: c.Message, template: c.Template, fields: c.Fields}
		for _, s := range c.Spans {
			record.spans = append(record.spans, Span{Name: s.Name, Fields: s.Fields})
		}
		filter, ok := config.Filter(v.Sink)
		allowed := ok && !filter.IsOff() && filter.Allows(record)
		if allowed != c.Expect {
			*failures = append(*failures, fmt.Sprintf("%scase %d: expected %v, got %v: %+v", label, i, c.Expect, allowed, c))
		}
	}
}

// check compares the diagnostics, active sinks, effective directives and cases.
func (v *vector) check(profiles []Profile, failures *[]string) {
	config, diagnostics := v.load(v.Env, profiles, v.mode())
	if v.Diagnostics != nil && !reflect.DeepEqual(codes(diagnostics), append([]string{}, *v.Diagnostics...)) {
		*failures = append(*failures, fmt.Sprintf("diagnostics: expected %v, got %v", *v.Diagnostics, codes(diagnostics)))
	}
	if config == nil {
		if v.Sinks != nil || v.Effective != nil || v.Cases != nil {
			*failures = append(*failures, "refused, but the vector has sinks, effective or cases")
		}
		return
	}
	if v.Sinks != nil && !reflect.DeepEqual(config.Sinks(), append([]string(nil), *v.Sinks...)) {
		if len(*v.Sinks) != 0 || len(config.Sinks()) != 0 {
			*failures = append(*failures, fmt.Sprintf("active sinks: expected %v, got %v", *v.Sinks, config.Sinks()))
		}
	}
	if v.Effective != nil {
		var got []string
		for _, d := range config.Effective(v.Sink) {
			got = append(got, d.Directive)
		}
		if strings.Join(got, ", ") != *v.Effective {
			*failures = append(*failures, fmt.Sprintf("effective directives: expected %q, got %q", *v.Effective, strings.Join(got, ", ")))
		}
	}
	v.checkCases(config, "", failures)
}

// checkRoundTrip loads each export form again: the same configuration, with the same
// diagnostics. Expanded and compact are written from what was parsed, so a LOG section without a
// usable key and an invalid LOG_LEVEL leave no diagnostic behind there.
func (v *vector) checkRoundTrip(profiles []Profile, failures *[]string) {
	mode := v.mode()
	config, diagnostics := v.load(v.Env, profiles, mode)
	// A refused configuration is exported from the same variables loaded with Drop.
	source := config
	if source == nil {
		if source, _ = v.load(v.Env, profiles, Drop); source == nil {
			*failures = append(*failures, "round trip: not even loaded with Drop")
			return
		}
	}
	export := source.ExportEnv()
	for _, form := range []string{"effective", "expanded", "compact"} {
		env := map[string]map[string]string{
			"effective": export.Effective(), "expanded": export.Expanded(), "compact": export.Compact(),
		}[form]
		var kept []Diagnostic
		for _, d := range diagnostics {
			if form == "effective" || (!strings.HasPrefix(string(d.Code), "E_SECTION_") && !strings.HasSuffix(d.Variable, "LEVEL")) {
				kept = append(kept, d)
			}
		}
		again, againDiagnostics := v.load(env, profiles, mode)
		if !reflect.DeepEqual(codes(kept), codes(againDiagnostics)) {
			*failures = append(*failures, fmt.Sprintf("%s: diagnostics: expected %v, got %v from %v", form, codes(kept), codes(againDiagnostics), env))
		}
		refused := false
		for _, d := range kept {
			refused = refused || (mode == Throw && d.IsError())
		}
		if refused != (again == nil) {
			*failures = append(*failures, fmt.Sprintf("%s: refused: expected %v, got %v", form, refused, again == nil))
		}
		if config != nil && again != nil {
			if !reflect.DeepEqual(config.Sinks(), again.Sinks()) {
				*failures = append(*failures, fmt.Sprintf("%s: active sinks: expected %v, got %v", form, config.Sinks(), again.Sinks()))
			}
			v.checkCases(again, form+": ", failures)
		}
	}
}

func TestConformance(t *testing.T) {
	run, skipped := 0, 0
	for _, file := range vectorFiles(t) {
		var vectors []vector
		if err := json.Unmarshal(file.json, &vectors); err != nil {
			t.Fatalf("%s: %v", file.name, err)
		}
		for _, v := range vectors {
			profiles, ok := v.profiles()
			if !ok {
				skipped++
				continue
			}
			run++
			var failures []string
			v.check(profiles, &failures)
			v.checkRoundTrip(profiles, &failures)
			for _, f := range failures {
				t.Errorf("%s: %s: %s", file.name, v.Name, f)
			}
		}
	}
	t.Logf("%d vectors run, %d skipped", run, skipped)
}
