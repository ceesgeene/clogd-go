package clogd

import "testing"

type spanRecord struct {
	*testRecord
	spans SpanList
}

func (r spanRecord) Spans() Spans { return r.spans }

func withSpans(r *testRecord, spans ...Span) spanRecord { return spanRecord{r, spans} }

func TestFieldAndSpanBlocksAreAnded(t *testing.T) {
	config := load(t, env("LOG_STDERR", "warning, app[request{user=5}]{action=save}=debug"), Options{})
	both := withSpans(rec("app", LevelDebug).field("action", "save"), Span{"request", map[string]any{"user": 5}})
	noSpan := rec("app", LevelDebug).field("action", "save")
	otherUser := withSpans(rec("app", LevelDebug).field("action", "save"), Span{"request", map[string]any{"user": "6"}})
	if !allows(config, "stderr", both) || allows(config, "stderr", noSpan) || allows(config, "stderr", otherUser) {
		t.Error("anded")
	}
}

func TestRepeatedSpanNamesKeepTheirOwnFields(t *testing.T) {
	config := load(t, env("LOG_STDERR", "warning, [request{user=5}]=debug"), Options{})
	r := withSpans(rec("app", LevelDebug), Span{"request", map[string]any{"user": "6"}}, Span{"request", map[string]any{"user": "5"}})
	if !allows(config, "stderr", r) {
		t.Error("inner span")
	}
}
