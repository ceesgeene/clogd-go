package clogd

import (
	"reflect"
	"testing"
)

func TestPatternsWithoutFields(t *testing.T) {
	config := load(t, env("LOG_STDERR", `debug, !~"^Health"`), Options{Profiles: []Profile{ProfileCore, ProfilePatterns}})
	if allows(config, "stderr", rec("app", LevelInfo).withTemplate("Health check")) ||
		!allows(config, "stderr", rec("app", LevelInfo).withTemplate("Saved")) {
		t.Error("template veto")
	}
}

func TestTheSuffixIsExportedAsAQuotedPatternItem(t *testing.T) {
	got := load(t, env("LOG_STDERR", `info/a"b`), Options{}).ExportEnv().Expanded()["LOG_STDERR"]
	if got != `info, ~"a\"b"` {
		t.Errorf("expanded: %s", got)
	}
}

func TestNativeRegexesAreLintedNotRefused(t *testing.T) {
	config := load(t, env("LOG_STDERR", `info, !~"[a&&b]", app{path=~"^/[a~~z]"}=debug, !~"plain"`), Options{Regex: Native})
	if len(config.Diagnostics()) != 0 {
		t.Errorf("diagnostics: %v", config.Diagnostics())
	}
	var lint [][2]string
	for _, d := range config.Lint() {
		lint = append(lint, [2]string{string(d.Code), d.Text})
	}
	want := [][2]string{{"W_NONPORTABLE_REGEX", "[a&&b]"}, {"W_NONPORTABLE_REGEX", "^/[a~~z]"}}
	if !reflect.DeepEqual(lint, want) {
		t.Errorf("lint: %v", lint)
	}
}

func TestPortableRefusesWhatNativeLints(t *testing.T) {
	_, err := Load(env("LOG_STDERR", `info, !~"[a&&b]"`), Options{})
	if refused, ok := err.(*ConfigError); !ok || refused.Diagnostics[0].Code != CodeInvalidRegex {
		t.Errorf("got %v", err)
	}
}
