package clogd

import "testing"

func TestAConditionRuleOrVetoNeedsTheRecord(t *testing.T) {
	if !filterOf(t, load(t, env("LOG_STDERR", "warning, app{uid=1}=debug"), Options{}), "stderr").NeedsRecord() {
		t.Error("condition rule")
	}
	filter := filterOf(t, load(t, env("LOG_STDERR", "warning, !app{uid=1}"), Options{}), "stderr")
	if !filter.NeedsRecord() {
		t.Error("condition veto")
	}
	if filter.Allows(rec("app", LevelError).field("uid", "1")) || !filter.Allows(rec("app", LevelError).field("uid", "2")) {
		t.Error("veto")
	}
}

func TestMayAllowJoinsTheRangesOfConditionRules(t *testing.T) {
	filter := filterOf(t, load(t, env("LOG_STDERR", "error, app{uid=1}=debug"), Options{}), "stderr")
	if !filter.MayAllow(5, "app") || filter.MayAllow(5, "php") {
		t.Error("may allow")
	}
	if !filter.Allows(rec("app", LevelDebug).field("uid", "1")) || filter.Allows(rec("app", LevelDebug).field("uid", "2")) {
		t.Error("allows")
	}
}

func TestFieldValuesOfGoTypes(t *testing.T) {
	filter := filterOf(t, load(t, env("LOG_STDERR", "off, app{status>=500, ok=false, user.id=7}=debug"), Options{}), "stderr")
	r := rec("app", LevelDebug).field("status", 503).field("ok", false).field("user", map[string]any{"id": int64(7)})
	if !filter.Allows(r) {
		t.Error("typed fields")
	}
	if filter.Allows(rec("app", LevelDebug).field("status", []int{503}).field("ok", false).field("user", map[string]any{"id": 7})) {
		t.Error("a slice is a value")
	}
}

func TestSpansNeedFields(t *testing.T) {
	_, err := Load(nil, Options{Profiles: []Profile{ProfileCore, ProfileSpans}})
	if err == nil || err.Error() != "clogd: the Spans profile needs the Fields profile" {
		t.Errorf("got %v", err)
	}
}

func TestFieldText(t *testing.T) {
	for _, c := range []struct {
		value any
		want  string
		ok    bool
	}{
		{"a", "a", true}, {true, "true", true}, {42, "42", true}, {int64(-7), "-7", true},
		{uint8(3), "3", true}, {2.0, "2", true}, {0.5, "0.5", true}, {[]int{1}, "", false}, {nil, "", false},
	} {
		if got, ok := fieldText(c.value); got != c.want || ok != c.ok {
			t.Errorf("fieldText(%v) = %q, %v", c.value, got, ok)
		}
	}
}
