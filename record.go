package clogd

import "strings"

// Record is one log record, as an adapter presents it to a filter.
type Record interface {
	// Channel returns the channel as the logger gives it; "" for a record without one.
	Channel() string
	// Level returns the severity on the OpenTelemetry scale, 1-24. Filters count a severity above
	// 24 as 24 and one below 1 as 1.
	Level() int
	// Message returns the final message, after placeholders are filled in.
	Message() string
	// Template returns the message before placeholders are filled in, when the logging library
	// keeps it; false when it keeps none, and patterns then match Message().
	Template() (string, bool)
	// Field returns one of the record's own fields, for field filters such as {user.id=5}; false
	// when it is missing. A field is data the record carries, never its message or channel.
	// Dotted paths reach nested values. Strings, booleans and numbers can match; other values
	// count as missing.
	Field(path string) (any, bool)
}

// Dig looks a dotted path up in nested maps: the whole key first, then each segment.
func Dig(fields map[string]any, path string) (any, bool) {
	if v, ok := fields[path]; ok {
		return v, v != nil
	}
	head, rest, found := strings.Cut(path, ".")
	if !found {
		return nil, false
	}
	inner, ok := fields[head].(map[string]any)
	if !ok {
		return nil, false
	}
	return Dig(inner, rest)
}
