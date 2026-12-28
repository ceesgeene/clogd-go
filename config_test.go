package clogd

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

func TestErrorsRefuseTheConfigurationByDefault(t *testing.T) {
	_, err := Load(env("LOG_STDERR", "warnig, app=debug"), Options{})
	var refused *ConfigError
	if !errors.As(err, &refused) || refused.Diagnostics[0].Code != CodeUnknownLevel {
		t.Fatalf("got %v", err)
	}
	if !strings.HasPrefix(err.Error(), "the logging configuration has 1 error:") {
		t.Errorf("message: %s", err)
	}
	config := load(t, env("LOG_STDERR", "warnig, app=debug"), Options{OnError: Drop})
	if diagnosticCodes(config) != "E_UNKNOWN_LEVEL" || !allows(config, "stderr", rec("app", LevelDebug)) {
		t.Errorf("drop: %s", diagnosticCodes(config))
	}
}

func TestSinkNamesAreLookedUpByKey(t *testing.T) {
	config := load(t, env("LOG_SINKS", "My-Sink", "LOG_MY_SINK", "error"), Options{})
	if !reflect.DeepEqual(config.Sinks(), []string{"my_sink"}) {
		t.Errorf("sinks: %v", config.Sinks())
	}
	if _, ok := config.Filter("my-sink"); !ok {
		t.Error("no filter for my-sink")
	}
	if v := config.Effective("MY_SINK")[0].Variable; v != "LOG_MY_SINK" {
		t.Errorf("variable: %s", v)
	}
}

func TestOnlyDeclaredOptionsAreRead(t *testing.T) {
	config := load(t, env("LOG_FILE_PATH", "/tmp/a.log", "LOG_FILE_SECRET", "x", "LOG_SINKS", "file"),
		Options{Sinks: []Sink{{Name: "file", Options: []Option{{Name: "path"}}}}})
	if got := config.Options("file"); !reflect.DeepEqual(got, map[string]string{"path": "/tmp/a.log"}) {
		t.Errorf("options: %v", got)
	}
	if v := config.Lint()[0].Variable; v != "LOG_FILE_SECRET" {
		t.Errorf("lint: %s", v)
	}
}

func TestTheEnvironmentBeatsDefaultsAndLaterEntriesWin(t *testing.T) {
	config := load(t, env("LOG_STDERR", "info", "LOG_SINKS", "stderr,file", "LOG_SINKS", "stderr"),
		Options{Defaults: map[string]string{"STDERR": "debug", "FILE": "error"}})
	if !reflect.DeepEqual(config.Sinks(), []string{"stderr"}) || config.Effective("stderr")[0].Directive != "info" {
		t.Errorf("sinks %v, effective %v", config.Sinks(), config.Effective("stderr"))
	}
}

func TestLogLevelIsTheBaseOfEverySinkAndTakesOneName(t *testing.T) {
	config := load(t, env("LOG_LEVEL", "error", "LOG_STDERR", "app=debug"), Options{})
	var got []string
	for _, d := range config.Effective("stderr") {
		got = append(got, d.Directive)
	}
	if !reflect.DeepEqual(got, []string{"error", "app=debug"}) {
		t.Errorf("effective: %v", got)
	}
	if allows(config, "stderr", rec("php", LevelWarning)) {
		t.Error("php warning allowed")
	}
	config = load(t, env("LOG_LEVEL", "error, app=debug"), Options{OnError: Drop})
	if diagnosticCodes(config) != "E_UNKNOWN_LEVEL" {
		t.Errorf("diagnostics: %s", diagnosticCodes(config))
	}
}

func TestReservedAndUnknownSinks(t *testing.T) {
	config := load(t, env("LOG_SINKS", "stderr,mail"), Options{Sinks: []Sink{{Name: "stderr"}}})
	if !reflect.DeepEqual(config.Sinks(), []string{"stderr"}) || diagnosticCodes(config) != "W_UNKNOWN_SINK" {
		t.Errorf("sinks %v, %s", config.Sinks(), diagnosticCodes(config))
	}
	_, err := Load(env("LOG_SINKS", "stderr,include_x"), Options{})
	var refused *ConfigError
	if !errors.As(err, &refused) || refused.Diagnostics[0].Code != CodeReservedSink {
		t.Errorf("got %v", err)
	}
}

func TestContextSelectsItsSinkList(t *testing.T) {
	vars := env("LOG_SINKS", "stderr", "LOG_SINKS_CLI", "file")
	for context, want := range map[string]string{"cli": "file", "web": "stderr"} {
		if got := load(t, vars, Options{Context: context}).Sinks(); !reflect.DeepEqual(got, []string{want}) {
			t.Errorf("%s: %v", context, got)
		}
	}
	config := load(t, append(vars, "LOG_CONTEXT=cli"), Options{Context: "web"})
	if !reflect.DeepEqual(config.Sinks(), []string{"file"}) || config.Context() != "cli" {
		t.Errorf("LOG_CONTEXT: %v", config.Sinks())
	}
}

func TestCompactFormWithCommentsAndSections(t *testing.T) {
	config := load(t, env("LOG", "# defaults\n*: warning;\nstderr: app=debug;\n@noise: off, cron;\nfile: error, @noise"), Options{})
	if !reflect.DeepEqual(config.Sinks(), []string{"stderr", "file"}) {
		t.Errorf("sinks: %v", config.Sinks())
	}
	if !allows(config, "stderr", rec("app", LevelDebug)) || allows(config, "file", rec("cron", LevelEmergency)) {
		t.Error("filters")
	}
	if !reflect.DeepEqual(config.Groups(), []string{"noise"}) {
		t.Errorf("groups: %v", config.Groups())
	}
}

func TestSectionsNeedAKeyAndSeparators(t *testing.T) {
	config := load(t, env("LOG", "error; stderr: info, dblog: error"), Options{OnError: Drop})
	if got := diagnosticCodes(config); got != "E_SECTION_NO_KEY E_MISSING_SEPARATOR" {
		t.Errorf("diagnostics: %s", got)
	}
}

func TestCustomLevels(t *testing.T) {
	levels, err := NewLevels(map[string]int{"verbose": 3})
	if err != nil {
		t.Fatal(err)
	}
	filter := filterOf(t, load(t, env("LOG_STDERR", "verbose"), Options{Levels: levels}), "stderr")
	if !filter.MayAllow(3, "app") || filter.MayAllow(2, "app") {
		t.Error("verbose")
	}
}

func TestACustomPrefix(t *testing.T) {
	config := load(t, env("APP_LOG", "stderr: error", "LOG", "stderr: debug"), Options{Prefix: "APP_LOG_"})
	if config.Effective("stderr")[0].Variable != "APP_LOG" || allows(config, "stderr", rec("x", LevelWarning)) {
		t.Errorf("effective: %v", config.Effective("stderr"))
	}
}

func TestInvalidOptionsAreAPlainError(t *testing.T) {
	for _, opts := range []Options{{Separator: "*"}, {Separator: " / "}} {
		_, err := Load(nil, opts)
		var refused *ConfigError
		if err == nil || errors.As(err, &refused) || !strings.Contains(err.Error(), "channel separator") {
			t.Errorf("%+v: %v", opts, err)
		}
	}
}

// --- Filter ---

func TestLevelOnlyFiltersNeedNoRecordAndReadNoField(t *testing.T) {
	filter := filterOf(t, load(t, env("LOG_STDERR", "warning, app=debug, !php"), Options{}), "stderr")
	if filter.NeedsRecord() {
		t.Error("needs the record")
	}
	record := rec("app", LevelDebug)
	if !filter.Allows(record) || record.lookups.Load() != 0 {
		t.Errorf("lookups: %d", record.lookups.Load())
	}
	if filter.MayAllow(21, "php") || filter.Floor() != int(LevelDebug) {
		t.Errorf("veto or floor %d", filter.Floor())
	}
}

func TestARangeEndsWithTheBandOfItsMax(t *testing.T) {
	filter := filterOf(t, load(t, env("LOG_STDERR", "off, app=info..warning"), Options{}), "stderr")
	if !filter.MayAllow(16, "app") || filter.MayAllow(17, "app") || filter.MayAllow(8, "app") {
		t.Error("range")
	}
}

func TestASinkThatPassesNothingIsOff(t *testing.T) {
	if !filterOf(t, load(t, env("LOG_STDERR", "off"), Options{}), "stderr").IsOff() {
		t.Error("off is not off")
	}
	if filterOf(t, load(t, env("LOG_STDERR", "off, app=error"), Options{}), "stderr").IsOff() {
		t.Error("off, app=error is off")
	}
}

func TestSeveritiesOutsideTheScaleCountAsItsNearestEnd(t *testing.T) {
	filter := filterOf(t, load(t, env("LOG_STDERR", "warning, cron=off, app=error..emergency, debug=trace..trace"), Options{}), "stderr")
	at := func(channel string, level int) *testRecord { return &testRecord{channel: channel, level: level} }
	for _, severity := range []int{25, 99, 1 << 40} {
		if filter.Allows(at("cron", severity)) || filter.MayAllow(severity, "cron") {
			t.Errorf("off, %d", severity)
		}
		if !filter.Allows(at("app", severity)) || !filter.MayAllow(severity, "app") {
			t.Errorf("error..emergency, %d", severity)
		}
	}
	if !filter.Allows(at("debug", 0)) || filter.Allows(at("php", -5)) {
		t.Error("below the scale")
	}
}

// --- Channel hierarchy ---

func TestASeparatorMakesRulesCoverDescendants(t *testing.T) {
	vars := env("LOG_STDERR", "warning, orders=debug, orders::legacy=error, order*=info")
	filter := filterOf(t, load(t, vars, Options{Separator: "::"}), "stderr")
	if !filter.MayAllow(5, "orders::payment") || filter.MayAllow(13, "orders::legacy::import") ||
		!filter.MayAllow(9, "orderservice") || !filter.MayAllow(9, "ordersx::a") {
		t.Error("hierarchy")
	}
	if filterOf(t, load(t, vars, Options{}), "stderr").MayAllow(5, "orders::payment") {
		t.Error("flat")
	}
}

func TestATrailingSeparatorMakesNoDescendant(t *testing.T) {
	filter := filterOf(t, load(t, env("LOG_STDERR", "warning, app=debug"), Options{Separator: "."}), "stderr")
	if !filter.MayAllow(5, "app.db") || filter.MayAllow(5, "app.") {
		t.Error("trailing separator")
	}
}

func TestAVetoDropsDescendantsToo(t *testing.T) {
	filter := filterOf(t, load(t, env("LOG_STDERR", "debug, !app::health"), Options{Separator: "::"}), "stderr")
	if filter.MayAllow(21, "app::health::probe") || !filter.MayAllow(21, "app::healthy") {
		t.Error("veto")
	}
}

func TestTheFilterIsSafeForConcurrentUse(t *testing.T) {
	filter := filterOf(t, load(t, env("LOG_STDERR", "warning, app*=debug, !app.health"), Options{}), "stderr")
	done := make(chan bool)
	for g := 0; g < 8; g++ {
		go func(g int) {
			for i := 0; i < 500; i++ {
				filter.MayAllow(5, fmt.Sprintf("app.%d", (g*500+i)%97))
			}
			done <- true
		}(g)
	}
	for g := 0; g < 8; g++ {
		<-done
	}
}

// --- Sinks and options ---

func TestASinkFamilyLetsTheEnvironmentAddSinksOfOneKind(t *testing.T) {
	config := load(t, env(
		"LOG_SINKS", "stderr,file_errors,file_audit,file_app,syslog",
		"LOG_FILE_ERRORS_PATH", "/var/log/errors.log",
		"LOG_FILE_AUDIT_PATH", "/var/log/audit.log",
		"LOG_FILE_AUDIT_MODE", "0600",
		"LOG_FILE_APP_PATH", "/var/log/app.log",
		"LOG_FILE_APP_ROTATE", "daily",
	), Options{Sinks: []Sink{
		{Name: "stderr"},
		{Name: "file_app", Options: []Option{{Name: "path"}, {Name: "rotate"}}}, // its own entry wins over the family
		{Name: "file_*", Options: []Option{{Name: "path"}}},
		{Name: "file_a*", Options: []Option{{Name: "path"}, {Name: "mode"}}}, // after file_*: never chosen
	}})
	if !reflect.DeepEqual(config.Sinks(), []string{"stderr", "file_errors", "file_audit", "file_app"}) || diagnosticCodes(config) != "W_UNKNOWN_SINK" {
		t.Errorf("sinks %v, %s", config.Sinks(), diagnosticCodes(config))
	}
	if got := config.Options("file_audit"); !reflect.DeepEqual(got, map[string]string{"path": "/var/log/audit.log"}) {
		t.Errorf("file_audit: %v", got)
	}
	if got := config.Options("file_app"); len(got) != 2 {
		t.Errorf("file_app: %v", got)
	}
}

func TestAFamilyNeverMakesAReservedWordASink(t *testing.T) {
	config := load(t, env("LOG_SINKS", "stderr,level,include_x"), Options{OnError: Drop, Sinks: []Sink{{Name: "*"}}})
	if !reflect.DeepEqual(config.Sinks(), []string{"stderr"}) || diagnosticCodes(config) != "E_RESERVED_SINK E_RESERVED_SINK" {
		t.Errorf("sinks %v, %s", config.Sinks(), diagnosticCodes(config))
	}
}

const dsn = "https://key@sentry.example/1"

func secretOptions() Options {
	return Options{
		Sinks: []Sink{
			{Name: "stderr", Options: []Option{{Name: "format"}}},
			{Name: "sentry", Options: []Option{{Name: "dsn", Secret: true}}},
		},
		Defaults: map[string]string{"SENTRY_DSN": dsn},
	}
}

var secretEnv = env("LOG_SINKS", "stderr,sentry", "LOG_STDERR_FORMAT", "json", "LOG_SENTRY", "error")

func TestTheAdapterGetsASecretOptionsValue(t *testing.T) {
	config := load(t, secretEnv, secretOptions())
	if config.Options("sentry")["dsn"] != dsn || config.Options("stderr")["format"] != "json" {
		t.Errorf("options: %v %v", config.Options("sentry"), config.Options("stderr"))
	}
}

func TestExportsKeepASecretAndRedactedExportsMaskIt(t *testing.T) {
	config := load(t, secretEnv, secretOptions())
	if config.ExportEnv().Effective()["LOG_SENTRY_DSN"] != dsn {
		t.Error("effective lost the secret")
	}
	redacted := config.ExportEnv().Redacted()
	for form, e := range map[string]map[string]string{"effective": redacted.Effective(), "expanded": redacted.Expanded(), "compact": redacted.Compact()} {
		if e["LOG_SENTRY_DSN"] != Redacted || e["LOG_STDERR_FORMAT"] != "json" {
			t.Errorf("%s: %v", form, e)
		}
	}
}

func TestStringFormsNeverShowASecretOrTheEnvironment(t *testing.T) {
	opts := secretOptions()
	config := load(t, append(append([]string{}, secretEnv...), "DB_PASSWORD=hunter2"), opts)
	for _, dump := range []string{
		fmt.Sprint(opts), fmt.Sprintf("%#v", opts), fmt.Sprint(config), fmt.Sprintf("%#v", config),
		fmt.Sprint(config.ExportEnv()), fmt.Sprintf("%#v", config.ExportEnv()),
	} {
		if strings.Contains(dump, dsn) || strings.Contains(dump, "hunter2") {
			t.Errorf("leaks: %s", dump)
		}
	}
}

func TestASecretOptionOfAFamilyIsMasked(t *testing.T) {
	opts := Options{
		Sinks:    []Sink{{Name: "sentry_*", Options: []Option{{Name: "dsn", Secret: true}}}},
		Defaults: map[string]string{"SENTRY_US_DSN": dsn},
	}
	if strings.Contains(fmt.Sprint(opts), dsn) {
		t.Error("options leak")
	}
	config := load(t, env("LOG_SINKS", "sentry_eu", "LOG_SENTRY_EU_DSN", dsn), opts)
	if config.Options("sentry_eu")["dsn"] != dsn || strings.Contains(fmt.Sprint(config), dsn) {
		t.Error("family secret")
	}
	if config.ExportEnv().Redacted().Effective()["LOG_SENTRY_EU_DSN"] != Redacted {
		t.Error("not redacted")
	}
}

// --- Export and lint ---

func TestExportForms(t *testing.T) {
	config := load(t, env("LOG", "stderr: info, @audit; @audit: info, user", "LOG_LEVEL", "error", "LOG_STDERR_FORMAT", "json"), Options{})
	export := config.ExportEnv()
	if export.Effective()["LOG_LEVEL"] != "error" {
		t.Errorf("effective: %v", export.Effective())
	}
	expanded := export.Expanded()
	_, hasLog := expanded["LOG"]
	_, hasLevel := expanded["LOG_LEVEL"]
	if expanded["LOG_STDERR"] != "info, @audit" || expanded["LOG_GROUP_AUDIT"] != "info, user" || hasLog || hasLevel {
		t.Errorf("expanded: %v", expanded)
	}
	if got := export.Compact()["LOG"]; got != "stderr: info, @audit; @audit: info, user" {
		t.Errorf("compact: %q", got)
	}
}

func TestCompactKeepsAVariableThatHasADefault(t *testing.T) {
	compact := load(t, env("LOG_STDERR", "info"), Options{Defaults: map[string]string{"STDERR": "error"}}).ExportEnv().Compact()
	if _, ok := compact["LOG"]; compact["LOG_STDERR"] != "info" || ok {
		t.Errorf("compact: %v", compact)
	}
}

func TestLintListsUnreadVariablesOnRequestOnly(t *testing.T) {
	config := load(t, env("LOG_STDERR", "info", "LOG_SLACK_URL", "x", "LOG_FORMAT", "y", "OTHER", "z"), Options{})
	if len(config.Diagnostics()) != 0 {
		t.Errorf("diagnostics: %v", config.Diagnostics())
	}
	var lint []string
	for _, d := range config.Lint("log_slack_*") {
		lint = append(lint, d.String())
	}
	if !reflect.DeepEqual(lint, []string{"W_UNKNOWN_VARIABLE in LOG_FORMAT: Nothing reads this variable. ()"}) {
		t.Errorf("lint: %q", lint)
	}
}

// --- Profiles ---

func TestAMissingProfileDropsARuleButStopsASinkThatWouldLoseAVeto(t *testing.T) {
	core := []Profile{ProfileCore}
	config := load(t, env("LOG_STDERR", "warning, app{uid=1}=debug"), Options{Profiles: core, OnError: Block})
	if diagnosticCodes(config) != "E_UNSUPPORTED" || !reflect.DeepEqual(config.Sinks(), []string{"stderr"}) {
		t.Errorf("rule: %s %v", diagnosticCodes(config), config.Sinks())
	}
	if s := load(t, env("LOG_STDERR", "warning, !app{uid=1}"), Options{Profiles: core, OnError: Block}).Sinks(); len(s) != 0 {
		t.Errorf("veto: %v", s)
	}
	if s := load(t, env("LOG_STDERR", "warning, !~health"), Options{Profiles: core, OnError: Drop}).Sinks(); !reflect.DeepEqual(s, []string{"stderr"}) {
		t.Errorf("drop: %v", s)
	}
	if s := load(t, env("LOG_EXCLUDE", "health"), Options{Profiles: core, OnError: Block}).Sinks(); len(s) != 0 {
		t.Errorf("exclude: %v", s)
	}
}
